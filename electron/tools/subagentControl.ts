/**
 * A running subagent can be told something, stopped, and listed with its
 * real state (Discord: SongRenShuo). Until now a Task run could only be
 * waited on: a change of plan could not reach it, a wrongly sent one could
 * not be stopped, and a resume sent to a running one started a second run
 * over it.
 *
 * - send: the text goes into the subagent's conversation before its next
 *   step, as a user message, without cutting the step it is on; it stays
 *   where it arrived at every step after.
 * - stop: aborts the run; its record ends as a stopped run, which resume
 *   continues.
 *
 * Node's own loop (agentExecutor's streamText) is held here; a loop Go
 * drives is held in Go (server-go/internal/turns/subagent_control.go) and
 * reached on /__alma_go/subagent/control. A Claude Code / ACP coder runs in
 * its CLI and takes no messages mid-run: stop and resume it instead.
 *
 * Reached by `alma subagent <list|send|stop>` through /api/subagents.
 */

import type { ModelMessage } from 'ai';

/** Go's subagentSteerPrefix (subagent_control.go): keep them the same. */
export const SUBAGENT_STEER_PREFIX =
    'A new message for you, sent while you were working on this task (from the agent that started you, or the user). Take it into account from here on; it does not end the task:\n\n';

export type SubagentRunMode = 'node' | 'go' | 'acp';

interface LiveRun {
    controller: AbortController;
    mode: SubagentRunMode;
    pending: string[];
    delivered: { at: number; text: string }[];
}

const lives = new Map<string, LiveRun>();

/** Registers a run; its signal aborts on the parent's abort or a stop. */
export function beginSubagentRun(taskId: string, parent?: AbortSignal): { signal: AbortSignal; end: () => void } {
    const controller = new AbortController();
    const live: LiveRun = { controller, mode: 'node', pending: [], delivered: [] };
    lives.set(taskId, live);
    const signal = parent ? AbortSignal.any([parent, controller.signal]) : controller.signal;
    return {
        signal,
        end: () => {
            if (lives.get(taskId) === live) lives.delete(taskId);
        },
    };
}

export function setSubagentRunMode(taskId: string, mode: SubagentRunMode): void {
    const live = lives.get(taskId);
    if (live) live.mode = mode;
}

/** Whether Node holds a run with this id now. */
export function isSubagentRunLive(taskId: string): boolean {
    return lives.has(taskId);
}

/**
 * The step's messages with what was sent so far, each where it arrived. The
 * step's messages are the prompt and every step's response, so a count
 * taken at one step points between the same two messages at the next.
 */
export function applySubagentSteers(taskId: string, messages: ModelMessage[]): ModelMessage[] {
    const live = lives.get(taskId);
    if (!live) return messages;
    for (const text of live.pending) live.delivered.push({ at: messages.length, text });
    live.pending = [];
    if (live.delivered.length === 0) return messages;
    const out: ModelMessage[] = [];
    let j = 0;
    for (let i = 0; i <= messages.length; i++) {
        while (j < live.delivered.length && Math.min(live.delivered[j].at, messages.length) === i) {
            out.push({ role: 'user', content: SUBAGENT_STEER_PREFIX + live.delivered[j].text });
            j++;
        }
        if (i < messages.length) out.push(messages[i]);
    }
    return out;
}

// ---- Go's runs ---------------------------------------------------------------

let goServer: { base: string; secret: string } | null = null;

export function useGoSubagentControl(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

async function goControl(body: { op: 'send' | 'stop' | 'list'; runId?: string; text?: string }): Promise<{ held?: boolean; ids?: string[] } | null> {
    const server = goServer;
    if (!server) return null;
    try {
        const res = await fetch(server.base + '/__alma_go/subagent/control', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
            body: JSON.stringify(body),
            signal: AbortSignal.timeout(5000),
        });
        if (!res.ok) return null;
        return (await res.json()) as { held?: boolean; ids?: string[] };
    } catch {
        return null;
    }
}

/** The ids of the runs going now, in Node and in Go. */
export async function liveSubagentIds(): Promise<Set<string>> {
    const ids = new Set(lives.keys());
    for (const id of (await goControl({ op: 'list' }))?.ids ?? []) ids.add(id);
    return ids;
}

export async function isSubagentLive(taskId: string): Promise<boolean> {
    return lives.has(taskId) || (await liveSubagentIds()).has(taskId);
}

export type SubagentControlResult = { ok: true; where: 'node' | 'go' } | { ok: false; reason: 'not_running' | 'acp' };

/** Sends text to a running subagent, read before its next step. */
export async function sendToSubagent(taskId: string, text: string): Promise<SubagentControlResult> {
    const live = lives.get(taskId);
    if (live && live.mode === 'acp') return { ok: false, reason: 'acp' };
    if (live && live.mode === 'node') {
        live.pending.push(text);
        return { ok: true, where: 'node' };
    }
    // Node's executeAgent handed its loop to Go (mode 'go'), or Go drives the
    // whole run (task_run.go): Go holds it.
    if ((await goControl({ op: 'send', runId: taskId, text }))?.held) return { ok: true, where: 'go' };
    return { ok: false, reason: 'not_running' };
}

/** Stops a running subagent. */
export async function stopSubagent(taskId: string): Promise<SubagentControlResult> {
    const live = lives.get(taskId);
    if (live) {
        live.controller.abort(new DOMException('Stopped by request (alma subagent stop)', 'AbortError'));
        return { ok: true, where: 'node' };
    }
    if ((await goControl({ op: 'stop', runId: taskId }))?.held) return { ok: true, where: 'go' };
    return { ok: false, reason: 'not_running' };
}

/** Test seam. */
export function resetSubagentControlForTest(): void {
    lives.clear();
    goServer = null;
}

// ---- the list ------------------------------------------------------------------

export type SubagentState = 'running' | 'terminated' | 'failed' | 'completed';

export const RESTART_MARKER = 'Process terminated on app restart';

/**
 * A task record's real state: a record that says it is running but has no
 * run behind it (cut off by a restart or a crash) is terminated, not
 * running, and so is one the restart stamped.
 */
export function subagentState(
    t: { id: string; status: string; result?: { success: boolean; error?: string } },
    live: ReadonlySet<string>
): SubagentState {
    if (live.has(t.id)) return 'running';
    if (t.status === 'running' || t.status === 'resumed' || t.status === 'created') return 'terminated';
    if (t.result?.error === RESTART_MARKER) return 'terminated';
    if (t.result && !t.result.success) return 'failed';
    return 'completed';
}
