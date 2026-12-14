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

export interface SubagentLiveMeta {
    startedAt: string;
    lastActivityAt: string;
}

interface LiveRun {
    controller: AbortController;
    mode: SubagentRunMode;
    startedAt: string;
    lastActivityAt: string;
    pending: string[];
    delivered: { at: number; text: string }[];
}

const lives = new Map<string, LiveRun>();
/** Recent activity timestamps for runs driven outside Node's `lives` map (e.g. Go-driven runs). */
const recentActivity = new Map<string, string>();
const MAX_RECENT_ACTIVITY = 256;

/** Registers a run; its signal aborts on the parent's abort or a stop. */
export function beginSubagentRun(taskId: string, parent?: AbortSignal): { signal: AbortSignal; end: () => void } {
    const controller = new AbortController();
    const now = new Date().toISOString();
    const live: LiveRun = { controller, mode: 'node', startedAt: now, lastActivityAt: now, pending: [], delivered: [] };
    lives.set(taskId, live);
    const signal = parent ? AbortSignal.any([parent, controller.signal]) : controller.signal;
    return {
        signal,
        end: () => {
            if (lives.get(taskId) === live) lives.delete(taskId);
            recentActivity.delete(taskId);
        },
    };
}

/** Records live activity (stream delta, bash output, tool progress) for a subagent. */
export function touchSubagentActivity(taskId: string, at?: string): void {
    if (!taskId) return;
    const ts = at || new Date().toISOString();
    const live = lives.get(taskId);
    if (live) {
        if (!live.lastActivityAt || ts > live.lastActivityAt) live.lastActivityAt = ts;
        return;
    }
    const prev = recentActivity.get(taskId);
    if (!prev || ts > prev) {
        if (recentActivity.size >= MAX_RECENT_ACTIVITY && !recentActivity.has(taskId)) {
            const oldest = recentActivity.keys().next().value;
            if (oldest !== undefined) recentActivity.delete(oldest);
        }
        recentActivity.set(taskId, ts);
    }
}

export function clearSubagentActivity(taskId: string): void {
    recentActivity.delete(taskId);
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

async function goControl(
    body: { op: 'send' | 'stop' | 'list'; runId?: string; text?: string }
): Promise<{ held?: boolean; ids?: string[]; activity?: Record<string, SubagentLiveMeta> } | null> {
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
        return (await res.json()) as { held?: boolean; ids?: string[]; activity?: Record<string, SubagentLiveMeta> };
    } catch {
        return null;
    }
}

/** The ids and live timing metadata of runs going now, in Node and in Go. */
export async function liveSubagentMeta(): Promise<{ live: Set<string>; activity: Map<string, SubagentLiveMeta> }> {
    const live = new Set<string>(lives.keys());
    const activity = new Map<string, SubagentLiveMeta>();
    for (const [id, run] of lives) {
        activity.set(id, { startedAt: run.startedAt, lastActivityAt: run.lastActivityAt });
    }
    const go = await goControl({ op: 'list' });
    for (const id of go?.ids ?? []) live.add(id);
    if (go?.activity) {
        for (const [id, meta] of Object.entries(go.activity)) {
            const cur = activity.get(id);
            const fallbackTs = recentActivity.get(id);
            const last =
                [cur?.lastActivityAt, meta.lastActivityAt, fallbackTs]
                    .filter((x): x is string => typeof x === 'string' && x.length > 0)
                    .sort()
                    .pop() ?? meta.lastActivityAt;
            activity.set(id, {
                startedAt: cur?.startedAt || meta.startedAt,
                lastActivityAt: last,
            });
        }
    }
    for (const [id, ts] of recentActivity) {
        if (!activity.has(id)) {
            activity.set(id, { startedAt: '', lastActivityAt: ts });
        } else {
            const cur = activity.get(id)!;
            if (ts > cur.lastActivityAt) cur.lastActivityAt = ts;
        }
    }
    return { live, activity };
}

/** The ids of the runs going now, in Node and in Go. */
export async function liveSubagentIds(): Promise<Set<string>> {
    return (await liveSubagentMeta()).live;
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
    recentActivity.clear();
    goServer = null;
}

/** Compact human duration (matches server-go formatSubagentDuration). */
export function formatSubagentDuration(ms: number): string {
    if (!Number.isFinite(ms) || ms < 0) ms = 0;
    const secs = Math.floor(ms / 1000);
    if (secs < 60) return `${secs}s`;
    const mins = Math.floor(secs / 60);
    if (mins < 60) return `${mins}m${String(secs % 60).padStart(2, '0')}s`;
    const hours = Math.floor(mins / 60);
    return `${hours}h${String(mins % 60).padStart(2, '0')}m`;
}

/**
 * Build one `/api/subagents` row with startedAt, lastActivityAt, elapsedMs and
 * elapsed (matches server-go/internal/server/g188_subagents.go subagentRow).
 */
export function buildSubagentListRow(
    t: {
        id: string;
        description?: string;
        subagentType?: string;
        agentProfileName?: string;
        status: string;
        runInBackground?: boolean;
        parentThreadId?: string;
        createdAt?: string;
        startedAt?: string;
        updatedAt?: string;
        lastActivityAt?: string;
        result?: { success: boolean; error?: string; completedAt?: string };
    },
    live: ReadonlySet<string>,
    activity: ReadonlyMap<string, SubagentLiveMeta>,
    nowMs = Date.now()
) {
    const state = subagentState(t, live);
    const liveMeta = activity.get(t.id);
    const startedAt = liveMeta?.startedAt || t.startedAt || t.createdAt;
    const latestISO = (...cands: Array<string | undefined>): string | undefined => {
        let best: string | undefined;
        let bestMs = -Infinity;
        let firstNonEmpty: string | undefined;
        for (const c of cands) {
            if (!c) continue;
            if (!firstNonEmpty) firstNonEmpty = c;
            const ms = Date.parse(c);
            if (Number.isFinite(ms) && ms > bestMs) {
                bestMs = ms;
                best = c;
            }
        }
        return best ?? firstNonEmpty;
    };
    const lastActivityAt =
        state === 'running'
            ? latestISO(liveMeta?.lastActivityAt, t.lastActivityAt, t.updatedAt, startedAt)
            : latestISO(t.lastActivityAt, t.result?.completedAt, t.updatedAt, startedAt);
    let elapsedMs: number | undefined;
    let elapsed: string | undefined;
    const startMs = startedAt ? Date.parse(startedAt) : NaN;
    if (Number.isFinite(startMs)) {
        let endMs = NaN;
        if (state === 'running') {
            endMs = nowMs;
        } else {
            for (const cand of [t.result?.completedAt, t.updatedAt, lastActivityAt]) {
                if (!cand) continue;
                const parsed = Date.parse(cand);
                if (Number.isFinite(parsed)) {
                    endMs = parsed;
                    break;
                }
            }
        }
        if (Number.isFinite(endMs)) {
            elapsedMs = Math.max(0, Math.trunc(endMs - startMs));
            elapsed = formatSubagentDuration(elapsedMs);
        }
    }
    return {
        id: t.id,
        description: t.description,
        subagentType: t.subagentType,
        agentName: t.agentProfileName,
        state,
        runInBackground: !!t.runInBackground,
        parentThreadId: t.parentThreadId,
        createdAt: t.createdAt,
        ...(startedAt ? { startedAt } : {}),
        updatedAt: t.updatedAt,
        ...(lastActivityAt ? { lastActivityAt } : {}),
        ...(elapsedMs !== undefined ? { elapsedMs, elapsed } : {}),
        error: t.result && !t.result.success ? t.result.error : undefined,
    };
}

/**
 * Enrich a stuck Task tool part's errorText with the spawned subagent's taskId
 * and TaskOutput instructions (matches server-go FormatStuckTaskErrorText).
 */
export function formatStuckTaskErrorText(baseErrorText: string, task: { id: string; status: string }, stillRunning: boolean): string {
    if (stillRunning) {
        return `${baseErrorText}. Subagent is still running in the background (taskId: "${task.id}"). Call TaskOutput(task_id: "${task.id}", block: true) to wait for its result; the conversation will also resume automatically when it finishes.`;
    }
    if (task.status === 'completed' || task.status === 'failed') {
        return `${baseErrorText}. Subagent (taskId: "${task.id}") has already ${task.status}; call TaskOutput(task_id: "${task.id}", block: false) to read its result.`;
    }
    return `${baseErrorText}. Subagent (taskId: "${task.id}") was interrupted; call TaskOutput(task_id: "${task.id}", block: false) to inspect it or Task(resume: "${task.id}") to continue it.`;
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
