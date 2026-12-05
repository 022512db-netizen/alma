/**
 * Raft agent status (raft-agent-status.v1): the dot beside the agent and its
 * activity log. Raft does not infer it; the runtime reports each change to
 * the agent API's activity ingest, the path `raft agent bridge` forwards to
 * (the SDK does not wrap it yet). Alma reports thinking while a turn runs,
 * working while a tool runs, online when idle, error on a failed turn and
 * offline when the bridge stops (Discord: SleepyJoe).
 */

import crypto from 'crypto';

export type RaftAgentStatus = 'online' | 'thinking' | 'working' | 'error' | 'offline';

export interface RaftStatusReport {
    status: RaftAgentStatus;
    /** One line, shown beside the dot for working and error. */
    detail?: string;
    /** Logged to the agent's activity log (UserPromptSubmit shows as Message Received; PreToolUse, Stop, …). */
    hookEventName?: string;
    toolName?: string;
}

export const RAFT_ACTIVITY_PATH = '/internal/agent-api/activity';

/** One raft-activity.v1 event: a unique id and a time, or Raft rejects it. */
export function raftStatusEvent(r: RaftStatusReport, now: Date = new Date()): Record<string, unknown> {
    const detail = r.detail?.replace(/\s+/g, ' ').trim();
    return {
        schema: 'raft-activity.v1',
        eventId: `alma_${crypto.randomUUID()}`,
        status: r.status,
        occurredAt: now.toISOString(),
        ...(r.hookEventName ? { hookEventName: r.hookEventName } : {}),
        ...(r.toolName ? { toolName: r.toolName.slice(0, 120) } : {}),
        ...(detail ? { detail: detail.length > 200 ? detail.slice(0, 199) + '…' : detail } : {}),
    };
}

/** The tool of a streamed part (`tool-Bash` → Bash), or null for text and reasoning. */
export function raftToolName(part: unknown): string | null {
    const p = part as { type?: unknown; toolName?: unknown; toolInvocation?: { toolName?: unknown } } | null;
    if (!p || typeof p.type !== 'string') return null;
    if (p.type === 'tool-invocation') {
        const n = p.toolInvocation?.toolName ?? p.toolName;
        return typeof n === 'string' && n ? n : 'tool';
    }
    if (p.type === 'dynamic-tool') return typeof p.toolName === 'string' && p.toolName ? p.toolName : 'tool';
    return p.type.startsWith('tool-') ? p.type.slice(5) : null;
}

type FetchLike = (url: string, init: { method: string; headers: Record<string, string>; body: string }) => Promise<{ ok: boolean; status: number }>;

/**
 * Sends reports in order, one request at a time: reports made while one is
 * in flight go out together in the next batch. A status equal to the last
 * one sent is dropped unless it carries a hook event for the log.
 */
export class RaftStatusReporter {
    private queue: Record<string, unknown>[] = [];
    private flushing: Promise<void> | null = null;
    private last = '';
    private failures = 0;

    constructor(
        private serverUrl: string,
        private credential: string,
        private fetchImpl: FetchLike = fetch as unknown as FetchLike,
        private log: (...args: unknown[]) => void = () => {}
    ) {}

    report(r: RaftStatusReport): void {
        const key = `${r.status}|${r.detail ?? ''}`;
        if (key === this.last && !r.hookEventName) return;
        this.last = key;
        this.queue.push(raftStatusEvent(r));
        if (this.queue.length > 50) this.queue.splice(0, this.queue.length - 50);
        if (!this.flushing) this.flushing = this.flush().finally(() => (this.flushing = null));
    }

    /** Waits for what was reported so far to be sent (or given up). */
    async idle(): Promise<void> {
        while (this.flushing) await this.flushing;
    }

    private async flush(): Promise<void> {
        while (this.queue.length) {
            const events = this.queue.splice(0);
            try {
                const res = await this.fetchImpl(`${this.serverUrl.replace(/\/+$/, '')}${RAFT_ACTIVITY_PATH}`, {
                    method: 'POST',
                    headers: { authorization: `Bearer ${this.credential}`, 'content-type': 'application/json', accept: 'application/json', 'x-raft-client': 'sdk' },
                    body: JSON.stringify({ schema: 'raft-agent-activity-ingest.v1', adapterInstance: 'alma', events }),
                });
                if (!res.ok && this.failures++ < 3) this.log('status report failed: HTTP', res.status);
                if (res.ok) this.failures = 0;
            } catch (err) {
                if (this.failures++ < 3) this.log('status report failed:', err instanceof Error ? err.message : err);
            }
        }
    }
}
