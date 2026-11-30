// Work a chat's agent goes on with by itself while it looks idle: a goal not
// yet reached, or a loop still scheduled. The sleep sweep (index.ts) leaves
// such a chat awake, since quitting the agent would end the loop or goal:
// Claude Code's session crons and wakeups die with the process, and neither
// Claude Code's nor Codex's goal moves while its agent is asleep.
//
// - Claude Code: `/goal` writes a `goal_status` attachment on every check
//   (`met`/`failed` end it; `/goal clear` writes one with `met: true`). `/loop`
//   is a ScheduleWakeup the agent calls again each round, or a CronCreate job
//   no CronDelete has cancelled (recurring jobs expire after 7 days). Claude
//   Code also notes what the session has armed in a `session_cron_carry`
//   attachment (its crons, its next wakeup), which wins over the calls before
//   it: an interrupt (Esc) cancels the pending wakeup with no call at all.
// - Codex: `/goal` keeps the thread's goal in `<CODEX_HOME>/goals_1.sqlite`
//   (thread_goals.status 'active' while it runs); its rollout's
//   `thread_goal_updated` events say the same where that database can't be read.

import Database from 'better-sqlite3';
import fs from 'fs';
import path from 'path';
import { StringDecoder } from 'string_decoder';

/** Why a chat stays awake, or null when nothing of its own is coming. */
export type OngoingWork = 'goal' | 'loop' | null;

/** Claude Code expires a recurring cron job after this long (recurringMaxAgeMs). */
export const CRON_RECURRING_MAX_MS = 7 * 24 * 60 * 60 * 1000;
/**
 * A goal neither reached nor cleared and not checked for this long was left
 * behind (the person stopped the agent and went on elsewhere): it no longer
 * keeps the chat awake, as Claude Code's recurring jobs end after as long.
 */
export const GOAL_STALE_MS = CRON_RECURRING_MAX_MS;
/** A one-time cron job fires once and is gone; it counts as coming this long at most. */
export const CRON_ONE_SHOT_MS = 6 * 60 * 60 * 1000;
/** ScheduleWakeup's delay is clamped to this. */
const WAKEUP_MAX_MS = 60 * 60 * 1000;
/** A wakeup this late has not come (the agent was busy, or it was cancelled). */
const WAKEUP_SLACK_MS = 10 * 60 * 1000;

interface ClaudeState {
    /** The goal's condition while one is set and not reached. */
    goal: string | null;
    /** When the goal was last set or checked. */
    goalAt: number;
    /** When the last scheduled wakeup is due. */
    wakeupDue: number | null;
    wakeupCall: string | null;
    /** Cron jobs created and not cancelled: id → when, and whether it repeats. */
    crons: Map<string, { at: number; recurring: boolean }>;
    /** Calls waiting on their result: tool_use id → what it was. */
    pending: Map<string, { name: string; at: number; jobId?: string }>;
}

interface CodexState {
    status: string | null;
    at: number;
}

interface Scan<S> {
    offset: number;
    rest: string;
    /** Keeps a character cut between two reads whole. */
    decoder: StringDecoder;
    state: S;
}

const CHUNK = 4 * 1024 * 1024;

function textOf(content: unknown): string {
    if (typeof content === 'string') return content;
    if (Array.isArray(content))
        return content.map(c => (c && typeof c === 'object' && typeof (c as { text?: unknown }).text === 'string' ? (c as { text: string }).text : '')).join('\n');
    return '';
}

function timeOf(line: { timestamp?: unknown }): number {
    const t = typeof line.timestamp === 'string' ? Date.parse(line.timestamp) : NaN;
    return Number.isFinite(t) ? t : Date.now();
}

/** A time as Claude Code writes one: ms since the epoch or an ISO string. */
function msOf(v: unknown): number | null {
    const t = typeof v === 'number' ? v : typeof v === 'string' ? (/^\d+$/.test(v) ? Number(v) : Date.parse(v)) : NaN;
    return Number.isFinite(t) && t > 0 ? t : null;
}

/** Folds one Claude Code transcript line into the state. */
export function foldClaudeLine(s: ClaudeState, raw: string): void {
    if (!raw.includes('goal_status') && !raw.includes('ScheduleWakeup') && !raw.includes('Cron') && !raw.includes('session_cron_carry') && !(s.pending.size && raw.includes('tool_result'))) return;
    let line: {
        type?: string;
        timestamp?: unknown;
        attachment?: {
            type?: string;
            met?: unknown;
            failed?: unknown;
            condition?: unknown;
            tasks?: unknown;
            wakeup?: { scheduledFor?: unknown } | null;
        };
        message?: { content?: unknown };
    };
    try {
        line = JSON.parse(raw);
    } catch {
        return;
    }
    if (line.type === 'attachment' && line.attachment?.type === 'goal_status') {
        const a = line.attachment;
        s.goal = a.met === true || a.failed === true || typeof a.condition !== 'string' || !a.condition ? null : a.condition;
        s.goalAt = timeOf(line);
        return;
    }
    if (line.type === 'attachment' && line.attachment?.type === 'session_cron_carry') {
        const a = line.attachment;
        const at = timeOf(line);
        s.crons = new Map();
        for (const t of Array.isArray(a.tasks) ? (a.tasks as { id?: unknown; createdAt?: unknown; recurring?: unknown }[]) : []) {
            if (!t || typeof t.id !== 'string') continue;
            s.crons.set(t.id, { at: msOf(t.createdAt) ?? at, recurring: t.recurring === true });
        }
        s.wakeupDue = msOf(a.wakeup?.scheduledFor);
        s.wakeupCall = null;
        return;
    }
    const content = line.message?.content;
    if (!Array.isArray(content)) return;
    const at = timeOf(line);
    for (const b of content as { type?: string; id?: string; name?: string; input?: Record<string, unknown>; tool_use_id?: string; is_error?: unknown; content?: unknown }[]) {
        if (!b || typeof b !== 'object') continue;
        if (b.type === 'tool_use' && typeof b.id === 'string') {
            if (b.name === 'ScheduleWakeup') {
                if (b.input?.stop === true) {
                    s.wakeupDue = null;
                    s.wakeupCall = null;
                } else {
                    const delay = Number(b.input?.delaySeconds);
                    s.wakeupDue = at + Math.min(Math.max(Number.isFinite(delay) ? delay : 0, 60) * 1000, WAKEUP_MAX_MS);
                    s.wakeupCall = b.id;
                }
                s.pending.set(b.id, { name: 'ScheduleWakeup', at });
            } else if (b.name === 'CronCreate') {
                s.pending.set(b.id, { name: 'CronCreate', at });
            } else if (b.name === 'CronDelete' && typeof b.input?.id === 'string') {
                s.pending.set(b.id, { name: 'CronDelete', at, jobId: b.input.id });
            }
        } else if (b.type === 'tool_result' && typeof b.tool_use_id === 'string') {
            const call = s.pending.get(b.tool_use_id);
            if (!call) continue;
            s.pending.delete(b.tool_use_id);
            const failed = b.is_error === true;
            if (call.name === 'ScheduleWakeup') {
                if (failed && s.wakeupCall === b.tool_use_id) {
                    s.wakeupDue = null;
                    s.wakeupCall = null;
                }
            } else if (call.name === 'CronCreate') {
                const m = failed ? null : /Scheduled (recurring job|one-shot task) ([^\s(]+)/.exec(textOf(b.content));
                if (m) s.crons.set(m[2].replace(/\.$/, ''), { at: call.at, recurring: m[1] === 'recurring job' });
            } else if (call.name === 'CronDelete' && !failed && call.jobId) {
                s.crons.delete(call.jobId);
            }
        }
    }
}

/** What a Claude Code transcript still has coming, as of `now`. */
export function claudeOngoing(s: ClaudeState, now: number): OngoingWork {
    if (s.goal && now - s.goalAt < GOAL_STALE_MS) return 'goal';
    if (s.wakeupDue !== null && now < s.wakeupDue + WAKEUP_SLACK_MS) return 'loop';
    for (const job of s.crons.values()) if (now - job.at < (job.recurring ? CRON_RECURRING_MAX_MS : CRON_ONE_SHOT_MS)) return 'loop';
    return null;
}

/** Folds one Codex rollout line into the state (thread_goal_updated). */
export function foldCodexLine(s: CodexState, raw: string): void {
    if (!raw.includes('thread_goal')) return;
    try {
        const line = JSON.parse(raw) as { type?: string; timestamp?: unknown; payload?: { type?: string; goal?: { status?: unknown } | null } };
        if (line.payload?.type !== 'thread_goal_updated') return;
        const status = line.payload.goal?.status;
        s.status = typeof status === 'string' ? status : null;
        s.at = timeOf(line as { timestamp?: unknown });
    } catch {
        /* not a whole line */
    }
}

/** A Codex thread's goal in `<home>/goals_1.sqlite` (its status, when it last changed); undefined when that database can't be read. */
export function codexGoalStatus(home: string, threadId: string): { status: string; at: number } | null | undefined {
    const file = path.join(home, 'goals_1.sqlite');
    if (!fs.existsSync(file)) return undefined;
    let db: Database.Database | null = null;
    try {
        db = new Database(file, { readonly: true, fileMustExist: true });
        const row = db.prepare('SELECT status, updated_at_ms FROM thread_goals WHERE thread_id = ?').get(threadId) as
            | { status?: unknown; updated_at_ms?: unknown }
            | undefined;
        return typeof row?.status === 'string' ? { status: row.status, at: Number(row.updated_at_ms) || 0 } : null;
    } catch {
        return undefined;
    } finally {
        db?.close();
    }
}

/** The Codex home a rollout lies in (`<home>/sessions/YYYY/MM/DD/rollout-….jsonl`). */
export function codexHomeOf(rollout: string): string | null {
    const parts = path.resolve(rollout).split(path.sep);
    const i = parts.lastIndexOf('sessions');
    return i > 0 && parts.length - i === 5 ? parts.slice(0, i).join(path.sep) || path.sep : null;
}

/**
 * Reads transcripts for loops and goals, each from where it was left: a
 * session file only grows, so a sweep reads only what was added.
 */
export class OngoingScan {
    private readonly claude = new Map<string, Scan<ClaudeState>>();
    private readonly codex = new Map<string, Scan<CodexState>>();

    /** A chat's ongoing work: `agent` is the pane's, `file` its transcript, `sessionId` the agent's id. */
    of(agent: string, file: string, sessionId: string, now = Date.now()): OngoingWork {
        if (agent === 'claude') {
            const scan = this.read(this.claude, file, () => ({ goal: null, goalAt: 0, wakeupDue: null, wakeupCall: null, crons: new Map(), pending: new Map() }), foldClaudeLine);
            return scan ? claudeOngoing(scan.state, now) : null;
        }
        if (agent === 'codex') {
            const home = codexHomeOf(file);
            // Codex counts the goal's time while it works, so a running goal's row moves.
            const active = (g: { status: string | null; at: number } | null | undefined) => g?.status === 'active' && now - g.at < GOAL_STALE_MS;
            const row = home ? codexGoalStatus(home, sessionId) : undefined;
            if (row !== undefined) return active(row) ? 'goal' : null;
            const scan = this.read(this.codex, file, () => ({ status: null, at: 0 }), foldCodexLine);
            return active(scan?.state) ? 'goal' : null;
        }
        return null;
    }

    private read<S>(cache: Map<string, Scan<S>>, file: string, fresh: () => S, fold: (s: S, line: string) => void): Scan<S> | null {
        let fd: number;
        try {
            fd = fs.openSync(file, 'r');
        } catch {
            return null;
        }
        try {
            const size = fs.fstatSync(fd).size;
            let scan = cache.get(file);
            // A file that shrank was written anew: read it from the start.
            if (!scan || size < scan.offset) {
                scan = { offset: 0, rest: '', decoder: new StringDecoder('utf8'), state: fresh() };
                cache.set(file, scan);
            }
            const buf = Buffer.alloc(Math.min(CHUNK, Math.max(size - scan.offset, 0)));
            while (scan.offset < size) {
                const n = fs.readSync(fd, buf, 0, Math.min(buf.length, size - scan.offset), scan.offset);
                if (n <= 0) break;
                scan.offset += n;
                const lines = (scan.rest + scan.decoder.write(buf.subarray(0, n))).split('\n');
                scan.rest = lines.pop() ?? '';
                for (const line of lines) if (line) fold(scan.state, line);
            }
            return scan;
        } catch {
            return cache.get(file) ?? null;
        } finally {
            fs.closeSync(fd);
        }
    }
}
