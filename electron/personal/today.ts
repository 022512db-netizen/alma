/**
 * GET /api/personal/today: one day's (or a few days') output of everything
 * that ran on the user's behalf — routines, dispatched jobs, routed
 * messages, herdr follow-ups — one row per run, not per message, so a phone
 * reads "what happened today" in one request instead of scrolling the main
 * conversation back for hundreds of screens.
 *
 *   - attention: what waits for the user (a pending approval, a failed or
 *     waiting run, a followed herdr chat that needs input);
 *   - items: what came of the runs that had something to say;
 *   - quiet: the runs that ended with nothing to report (HEARTBEAT_OK,
 *     "(no output)", skipped), folded away by the clients.
 *
 * Mirrored by server-go/internal/personal/today.go (the server in front).
 */

import { isQuietRunReply } from '../services/heartbeatReply';
import { CATEGORY_LABELS, clip } from './policy';
import type { Approval, BackgroundRun } from './personalAgent';

export interface TodayRange {
    from: Date;
    to: Date;
    now: Date;
}

export interface TodayFile {
    path: string;
    title?: string;
    description?: string;
}

export interface TodayRow {
    id: string;
    kind: string;
    title: string;
    status: string;
    summary: string;
    at: string;
    startedAt?: string;
    messageId?: string;
    threadId?: string;
    runThreadId?: string;
    runId?: string;
    jobId?: string;
    approvalId?: string;
    herdrPaneId?: string;
    herdrWorkspaceId?: string;
    files?: TodayFile[];
}

export interface TodayResult {
    attention: TodayRow[];
    items: TodayRow[];
    quiet: TodayRow[];
    running: number;
}

/** A message of the main conversation, as the rows need it. */
export interface TodayMessage {
    id: string;
    role: string;
    at: string;
    text: boolean;
    files: unknown[];
}

export const isLive = (rg: TodayRange) => rg.now >= rg.from && rg.now < rg.to;

/** ?date=YYYY-MM-DD&days=N&tz=<minutes east of UTC>: days whole days ending with date. */
export function parseTodayRange(date: string | undefined, days: number, tz: number | undefined, now = new Date()): TodayRange | null {
    const n = Math.min(31, Math.max(1, Math.floor(days) || 1));
    // Work in the client's wall clock: shift by its offset, read UTC fields.
    const offset = tz ?? -now.getTimezoneOffset();
    const shift = offset * 60_000;
    let y: number, m: number, d: number;
    if (date) {
        const p = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date);
        if (!p) return null;
        [y, m, d] = [Number(p[1]), Number(p[2]) - 1, Number(p[3])];
    } else {
        const local = new Date(now.getTime() + shift);
        [y, m, d] = [local.getUTCFullYear(), local.getUTCMonth(), local.getUTCDate()];
    }
    const from = new Date(Date.UTC(y, m, d - n + 1) - shift);
    const to = new Date(Date.UTC(y, m, d + 1) - shift);
    return { from, to, now };
}

const MD_LINK = /!?\[([^\]]*)\]\([^)]*\)/g;
const MD_LEAD = /^(?:#{1,6}\s+|>\s*|[-*+•]\s+|\d+[.)]\s+|\[[ xX]\]\s+)+/;
const MD_EMPHASIS = /\*\*|__|`/g;
const MD_RULE = /^(?:-{3,}|\*{3,}|_{3,}|```.*)$/;
const MD_TABLE_SPLIT = /^\|?[\s:|-]+\|?$/;

/**
 * A row's summary: the first line with words in it, its markdown taken off
 * (headings, quotes, bullets, emphasis, link targets), clipped at the end —
 * never in the middle.
 */
export function firstLine(text: string | undefined | null, max = 200, skip = ''): string {
    for (const line of (text ?? '').replace(/\r/g, '').split('\n')) {
        let l = line.trim();
        if (!l || MD_RULE.test(l) || MD_TABLE_SPLIT.test(l)) continue;
        l = l.replace(MD_LEAD, '').replace(MD_LINK, '$1').replace(MD_EMPHASIS, '');
        l = l.replace(/\s+/g, ' ').trim().replace(/^\|+|\|+$/g, '').trim();
        // A report that opens with its routine's name as a heading says something after it.
        if (l && !(skip && l.toLowerCase() === skip.toLowerCase())) return clip(l, max);
    }
    return '';
}

function inRange(iso: string | undefined, rg: TodayRange): boolean {
    const t = iso ? Date.parse(iso) : NaN;
    return Number.isFinite(t) && t >= rg.from.getTime() && t < rg.to.getTime();
}

const newest = (a: TodayRow, b: TodayRow) => (Date.parse(b.at) || 0) - (Date.parse(a.at) || 0);

/** Runs and approvals sorted into the window's rows. */
export function buildToday(runs: BackgroundRun[], approvals: Approval[], rg: TodayRange): TodayResult {
    const res: TodayResult = { attention: [], items: [], quiet: [], running: 0 };
    const live = isLive(rg);
    const titles = new Map(runs.map(r => [r.id, r.title]));
    const waitingOn = new Set<string>();
    if (live) {
        for (const ap of approvals) {
            if (ap.status !== 'pending') continue;
            if (ap.runId) waitingOn.add(ap.runId);
            res.attention.push(
                strip({
                    id: `approval:${ap.id}`,
                    kind: 'approval',
                    title: (ap.runId && titles.get(ap.runId)) || CATEGORY_LABELS[ap.category] || String(ap.category),
                    status: 'pending',
                    summary: firstLine(ap.summary || ap.action),
                    at: ap.createdAt,
                    approvalId: ap.id,
                    messageId: ap.messageId,
                    runId: ap.runId,
                    runThreadId: ap.threadId,
                })
            );
        }
    }
    for (const r of runs) {
        if (r.status === 'running') {
            if (live) res.running++;
            continue;
        }
        const at = r.completedAt || r.startedAt;
        if (!inRange(at, rg)) continue;
        const row: TodayRow = strip({
            id: r.id,
            kind: r.kind,
            title: r.title,
            status: r.status,
            summary: '',
            at,
            startedAt: r.startedAt,
            messageId: r.reportMessageId,
            runThreadId: r.threadId,
            jobId: r.jobId,
            herdrPaneId: r.herdr?.paneId,
            herdrWorkspaceId: r.herdr?.workspaceId,
        });
        if (r.status === 'failed') {
            row.summary = firstLine(r.error || r.summary, 200, r.title);
            res.attention.push(row);
        } else if (r.status === 'waiting') {
            if (waitingOn.has(r.id)) continue; // its approval is the row
            row.summary = firstLine(r.milestone || r.lastStep, 200, r.title);
            res.attention.push(row);
        } else if (r.status === 'skipped' || r.stopped || isQuietRunReply(r.summary) || r.inbound?.action === 'ignore') {
            row.summary = firstLine(r.summary, 200, r.title);
            res.quiet.push(row);
        } else {
            row.summary = firstLine(r.summary, 200, r.title);
            res.items.push(row);
        }
    }
    res.attention.sort(newest);
    res.items.sort(newest);
    res.quiet.sort(newest);
    return res;
}

/** The followed herdr chats that wait for the user's input, as attention rows. */
export function blockedHerdrRows(chats: { paneId: string; status: string; [k: string]: unknown }[]): TodayRow[] {
    const s = (v: unknown) => (typeof v === 'string' ? v : '');
    return chats
        .filter(c => c.status === 'blocked')
        .map(c =>
            strip({
                id: `herdr:${c.paneId}`,
                kind: 'herdr',
                title: s(c.workspace) ? `herdr · ${s(c.workspace)}` : 'herdr',
                status: 'blocked',
                summary: firstLine(s(c.title) || s(c.task)),
                at: s(c.activeAt) || s(c.startedAt),
                herdrPaneId: c.paneId,
                herdrWorkspaceId: s(c.workspaceId),
            })
        );
}

/**
 * Point the rows at the main conversation: a routine that spoke there itself
 * gets the message it said, and every row gets the files that came with its
 * message (its endResources and those of the file-only assistant messages
 * right after it).
 */
export function enrichToday(msgs: TodayMessage[], mainId: string, res: TodayResult): void {
    if (!mainId || !msgs.length) return;
    const index = new Map(msgs.map((m, i) => [m.id, i]));
    for (const row of [...res.attention, ...res.items, ...res.quiet]) {
        let id = row.messageId;
        if (!id && row.runThreadId === mainId && row.kind === 'routine') {
            id = spokeIn(msgs, row.startedAt, row.at);
            if (id) row.messageId = id;
        }
        const i = id ? index.get(id) : undefined;
        if (i === undefined) continue;
        row.threadId = mainId;
        const files: unknown[] = [...msgs[i].files];
        for (let j = i + 1; j < msgs.length && msgs[j].role === 'assistant' && !msgs[j].text && msgs[j].files.length; j++) files.push(...msgs[j].files);
        const out = todayFiles(files);
        if (out.length) row.files = out;
    }
}

function spokeIn(msgs: TodayMessage[], start: string | undefined, end: string): string | undefined {
    const s = start ? Date.parse(start) : NaN;
    const e = Date.parse(end);
    if (!Number.isFinite(s) || !Number.isFinite(e)) return undefined;
    const lo = new Date(s - 1000).toISOString();
    const hi = new Date(e + 15_000).toISOString();
    let id: string | undefined;
    for (const m of msgs) if (m.role === 'assistant' && m.text && m.at >= lo && m.at <= hi) id = m.id;
    return id;
}

function todayFiles(files: unknown[]): TodayFile[] {
    const out: TodayFile[] = [];
    const seen = new Set<string>();
    for (const f of files) {
        const o = (f && typeof f === 'object' ? f : {}) as Record<string, unknown>;
        const p = typeof o.path === 'string' ? o.path : '';
        if (!p || seen.has(p)) continue;
        seen.add(p);
        out.push(strip({ path: p, title: o.title as string | undefined, description: o.description as string | undefined }));
        if (out.length === 6) break;
    }
    return out;
}

/** A row read from chat_messages (message and metadata as stored, parsed or not). */
export function todayMessageOf(row: { id: string; message: unknown; metadata: unknown; createdAt: string }): TodayMessage {
    const parse = (v: unknown): Record<string, any> | null => {
        if (typeof v === 'string') {
            try {
                v = JSON.parse(v);
            } catch {
                return null;
            }
        }
        return v && typeof v === 'object' ? (v as Record<string, any>) : null;
    };
    const msg = parse(row.message);
    const meta = parse(row.metadata);
    const parts: any[] = Array.isArray(msg?.parts) ? msg!.parts : [];
    return {
        id: row.id,
        role: typeof msg?.role === 'string' ? msg.role : '',
        at: row.createdAt,
        text: parts.some(p => p?.type === 'text' && typeof p.text === 'string' && p.text.trim()),
        files: Array.isArray(meta?.endResources) ? meta!.endResources : [],
    };
}

/** Drops the undefined and empty-string fields (Go's setStr). */
function strip<T extends object>(o: T): T {
    for (const k of Object.keys(o) as (keyof T)[]) if (o[k] === undefined || o[k] === '') delete o[k];
    return o;
}
