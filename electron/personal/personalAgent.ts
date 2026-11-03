/**
 * The personal agent: the user's main conversation and everything that runs
 * in the background on its behalf.
 *
 *   1. Results come back: a routine, a dispatched job or a routed message
 *      that finishes posts a short conclusion into the main conversation,
 *      linked to the run's own thread.
 *   2. Dispatch: the main conversation hands a big job to a work thread
 *      (`alma personal dispatch`) and keeps only its conclusion.
 *   3. Routing: an external message (new mail, `alma personal inbound`) is
 *      triaged for the main conversation: ignore it, tell the user (and
 *      whether to interrupt them), or hand it to a new or existing thread.
 *   4. Governance: background runs follow the user's rules (allow / ask /
 *      never per kind of action), stop at a daily budget, and every run is
 *      listed in one place (`/api/personal/runs`).
 *
 * The decisions are in policy.ts; this file keeps state and talks to the
 * server through the narrow PersonalHost interface. State that is not a
 * setting (runs, approvals, spend, routes) lives in a JSON file next to the
 * cron store, so it is shared by nothing else and survives restarts.
 */

import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { randomUUID } from 'crypto';
import {
    type ActionCategory,
    type InboundMessage,
    type PersonalSettings,
    type TriageCandidate,
    type TriageDecision,
    CATEGORY_LABELS,
    backgroundRulesText,
    buildTriagePrompt,
    classifyToolCall,
    clip,
    conclusionOf,
    decide,
    describeToolCall,
    fallbackTriage,
    inboundKey,
    isBackgroundSource,
    localDay,
    mainThreadContextText,
    normalizePersonalSettings,
    overBudget,
    parseTriage,
    stringField,
} from './policy';

export type RunKind = 'routine' | 'dispatch' | 'inbound';
export type RunStatus = 'running' | 'waiting' | 'done' | 'failed' | 'skipped';

export interface BackgroundRun {
    id: string;
    kind: RunKind;
    title: string;
    status: RunStatus;
    /** The thread the work happens in (absent for an ignored message or a skipped routine). */
    threadId?: string;
    /** Turn source used to start / resume the run. */
    source: string;
    startedAt: string;
    completedAt?: string;
    summary?: string;
    error?: string;
    costUsd: number;
    jobId?: string;
    cronRunId?: string;
    /** Inbound only: where it came from and what triage decided. */
    inbound?: { source: string; from?: string; subject?: string; action: string; interrupt: boolean; reason: string };
    /** An approval resumed this run: its next completion is ours to report. */
    resumed?: boolean;
    /** The report message in the main conversation, once posted. */
    reportMessageId?: string;
    /** Dispatch only: the progress card in the main conversation, updated in place. */
    progressMessageId?: string;
    /** Tool calls the run has made so far. */
    steps?: number;
    /** The latest thing it did, and the latest milestone it reported (`alma personal progress`). */
    lastStep?: string;
    milestone?: string;
    milestoneAt?: string;
}

export type ApprovalStatus = 'pending' | 'approved' | 'denied' | 'expired';

export interface Approval {
    id: string;
    runId?: string;
    threadId: string;
    category: ActionCategory;
    action: string;
    status: ApprovalStatus;
    createdAt: string;
    decidedAt?: string;
    messageId?: string;
}

interface Grant {
    threadId: string;
    category: ActionCategory;
    expiresAt: number;
}

interface PendingNotice {
    text: string;
    meta: PersonalNoticeMeta;
    push?: { title: string; body: string };
    /** Called with the posted message id. */
    onPosted?: string; // 'run:<id>' | 'approval:<id>'
}

interface State {
    settings?: Partial<PersonalSettings>;
    runs: BackgroundRun[];
    approvals: Approval[];
    spend: Record<string, number>;
    routes: Record<string, string>;
    grants: Grant[];
    queue: PendingNotice[];
}

/** Stored on a report / approval message so clients can draw it as a card. */
export interface PersonalNoticeMeta {
    type: 'report' | 'approval' | 'inbound' | 'progress';
    runId?: string;
    kind?: RunKind;
    status?: string;
    threadId?: string;
    title?: string;
    approvalId?: string;
    category?: ActionCategory;
}

/** Thread metadata fields the personal agent reads. */
export interface ThreadMeta {
    title?: string;
    isCron?: boolean;
    personalRun?: unknown;
    [key: string]: unknown;
}

/** The fields of a generation_completed / generation_error broadcast used here. */
export interface ThreadEventData {
    threadId: string;
    source?: string;
    model?: string;
    providerId?: string;
    usage?: Record<string, number | undefined>;
    assistantMessageId?: string;
    error?: unknown;
    message?: unknown;
}

export interface PersonalHost {
    threadExists(threadId: string): boolean;
    threadMetadata(threadId: string): ThreadMeta | null;
    threadModel(threadId: string): string | null;
    defaultModel(): string | null;
    isGenerating(threadId: string): boolean;
    /** Append an assistant notice; null when the thread is mid-turn (try later). */
    postNotice(threadId: string, text: string, meta: PersonalNoticeMeta): string | null;
    updateNoticeMeta(messageId: string, meta: PersonalNoticeMeta): void;
    /** Rewrite a notice's text and meta (a progress card); false when it is gone. */
    updateNotice(messageId: string, text: string, meta: PersonalNoticeMeta): boolean;
    createThread(title: string, model: string, metadata: Record<string, unknown>): string;
    /** Start a turn (or fold into the running one). */
    startTurn(threadId: string, model: string, text: string, source: string, metadata?: Record<string, unknown>): Promise<void>;
    messageText(messageId: string): string | null;
    pushPhone(threadId: string, title: string, body: string): void;
    costOf(model: string, usage: Record<string, number | undefined>): number;
    smallText(system: string, prompt: string): Promise<string | null>;
    recentThreads(): TriageCandidate[];
    broadcast(type: string, data: unknown): void;
}

/** Next to the cron store; `devDataDir` is the dev-only ALMA_USER_DATA_DIR override. */
export function personalStateDir(devDataDir?: string | null): string {
    return devDataDir ? path.join(devDataDir, 'personal') : path.join(os.homedir(), '.config', 'alma', 'personal');
}

const MAX_RUNS = 500;
const SELF_APPROVAL_RE = /\balma\s+personal\s+(approve|deny|settings|main)\b|\/api\/personal\/(approvals|settings|main)\b/;
const GRANT_TTL_MS = 30 * 60_000;
const APPROVAL_TTL_MS = 24 * 3600_000;
const INBOUND_PER_HOUR = 30;
const PROGRESS_EVERY_MS = 15_000;

export class PersonalAgent {
    private state: State = { runs: [], approvals: [], spend: {}, routes: {}, grants: [], queue: [] };
    private flushTimer: ReturnType<typeof setTimeout> | null = null;
    private inboundTimes: number[] = [];
    private host: PersonalHost | null = null;
    private readonly file: string;
    private progressTimers = new Map<string, ReturnType<typeof setTimeout>>();
    private progressAt = new Map<string, number>();
    private notificationInfo: { status: string; apps: { bundleId: string; app: string; count: number; lastAt: string }[] } = { status: 'off', apps: [] };

    constructor(dir: string) {
        this.file = path.join(dir, 'state.json');
        this.load();
    }

    attach(host: PersonalHost): void {
        this.host = host;
        // Runs that were mid-flight when the app quit will never report.
        let changed = false;
        for (const r of this.state.runs) {
            if (r.status === 'running' && Date.now() - Date.parse(r.startedAt) > 6 * 3600_000) {
                r.status = 'failed';
                r.error = 'Interrupted (Alma quit while it ran)';
                r.completedAt = new Date().toISOString();
                changed = true;
            }
        }
        if (changed) this.save();
        if (this.state.queue.length) this.scheduleFlush();
    }

    // ── settings & summary ─────────────────────────────────────────────

    settings(): PersonalSettings {
        return normalizePersonalSettings(this.state.settings);
    }

    mainThreadId(): string | null {
        const id = this.settings().threadId;
        return id && this.host?.threadExists(id) ? id : null;
    }

    setMainThread(threadId: string): void {
        const host = this.need();
        if (!host.threadExists(threadId)) throw new PersonalError(404, 'Thread not found');
        this.state.settings = { ...this.settings(), threadId };
        this.save();
        this.changed();
    }

    updateSettings(patch: Partial<PersonalSettings>): PersonalSettings {
        const cur = this.settings();
        const next = normalizePersonalSettings({
            ...cur,
            ...patch,
            threadId: cur.threadId,
            permissions: { ...cur.permissions, ...(patch.permissions ?? {}) },
            routing: { ...cur.routing, ...(patch.routing ?? {}) },
        });
        this.state.settings = next;
        this.save();
        this.changed();
        return next;
    }

    spentToday(): number {
        return this.state.spend[localDay()] ?? 0;
    }

    overview() {
        const s = this.settings();
        return {
            threadId: this.mainThreadId(),
            settings: s,
            today: { spentUsd: round(this.spentToday()), budgetUsd: s.dailyBudgetUsd, over: overBudget(this.spentToday(), s.dailyBudgetUsd) },
            running: this.state.runs.filter(r => r.status === 'running').length,
            pendingApprovals: this.pendingApprovals().length,
            /** Mac notification routing: off | ok | needs_access | unsupported | error. */
            notifications: this.notificationInfo,
        };
    }

    setNotificationInfo(info: { status: string; apps: { bundleId: string; app: string; count: number; lastAt: string }[] }): void {
        this.notificationInfo = info;
        this.changed();
    }

    listRuns(limit = 50, kind?: RunKind): BackgroundRun[] {
        return this.state.runs
            .filter(r => !kind || r.kind === kind)
            .slice(-Math.max(1, Math.min(limit, MAX_RUNS)))
            .reverse();
    }

    getRun(id: string): BackgroundRun | null {
        return this.state.runs.find(r => r.id === id || r.id.startsWith(id)) ?? null;
    }

    pendingApprovals(): Approval[] {
        this.expireApprovals();
        return this.state.approvals.filter(a => a.status === 'pending');
    }

    // ── what a turn is told ────────────────────────────────────────────

    /** Extra prompt text for a turn: the main conversation's role, or a background run's rules. */
    contextFor(threadId: string, source: string | undefined): string | null {
        if (!this.host) return null;
        const s = this.settings();
        if (s.threadId && threadId === s.threadId && !isBackgroundSource(source)) {
            const pending = this.pendingApprovals().map(a => ({ id: a.id, action: a.action, runTitle: this.runTitle(a.runId) }));
            return mainThreadContextText(s, pending);
        }
        if (this.isBackgroundTurn(threadId, source)) return backgroundRulesText(s);
        return null;
    }

    /** Nobody is watching this turn: a background source, or a resume inside a background run's thread. */
    isBackgroundTurn(threadId: string | undefined, source: string | undefined): boolean {
        if (isBackgroundSource(source)) return true;
        if (!threadId || source !== 'background-resume') return false;
        return this.isBackgroundThread(threadId);
    }

    isBackgroundThread(threadId: string): boolean {
        const m = this.host?.threadMetadata(threadId);
        return !!(m?.isCron || m?.personalRun);
    }

    /**
     * Phone pushes for background threads are replaced by the report in the
     * main conversation (one ping, in the place the user reads).
     */
    ownsNotification(threadId: string): boolean {
        const s = this.settings();
        return !!(s.threadId && s.reportResults && threadId !== s.threadId && this.isBackgroundThread(threadId) && this.mainThreadId());
    }

    // ── the gate every tool call passes ────────────────────────────────

    /**
     * Returns a message for the model when the call must not run, else null.
     * Only background turns are gated: a person at the keyboard decides for
     * themselves.
     */
    async gate(toolName: string, input: unknown, ctx: { threadId?: string; source?: string }): Promise<string | null> {
        if (!this.host || !ctx.threadId || !this.isBackgroundTurn(ctx.threadId, ctx.source)) return null;
        this.noteStep(ctx.threadId, toolName, input);
        const s = this.settings();
        if (overBudget(this.spentToday(), s.dailyBudgetUsd)) {
            return `[Blocked: daily budget] Background runs have used today's $${s.dailyBudgetUsd?.toFixed(2)} budget. Stop now and end your reply with a short summary of where you got to.`;
        }
        // A run may not approve its own requests or loosen the rules it runs under.
        if (toolName === 'Bash' && SELF_APPROVAL_RE.test(stringField(input, 'command') ?? '')) {
            return "[Blocked] Background runs cannot approve requests or change the personal agent's rules; only the user can.";
        }
        const categories = classifyToolCall(toolName, input);
        if (!categories.length) return null;
        const { mode, category } = decide(categories, s.permissions);
        if (mode === 'allow' || !category) return null;
        const label = CATEGORY_LABELS[category];
        if (mode === 'never') {
            return `[Blocked by the user's rules] Background runs may not ${label}. Do not look for another way to do it; finish and say what you would have done.`;
        }
        if (this.consumeGrant(ctx.threadId, category)) return null;
        const approval = this.requestApproval(ctx.threadId, category, describeToolCall(toolName, input));
        return `[Held for the user's approval] This step would ${label}. Request ${approval.id} was sent to the user. Stop here: end your reply with one line saying what you were about to do. If they approve, this run resumes and you may do it then.`;
    }

    private consumeGrant(threadId: string, category: ActionCategory): boolean {
        const now = Date.now();
        this.state.grants = this.state.grants.filter(g => g.expiresAt > now);
        const i = this.state.grants.findIndex(g => g.threadId === threadId && g.category === category);
        if (i < 0) return false;
        this.state.grants.splice(i, 1);
        this.save();
        return true;
    }

    private requestApproval(threadId: string, category: ActionCategory, action: string): Approval {
        const run = this.runForThread(threadId);
        const existing = this.pendingApprovals().find(a => a.threadId === threadId && a.category === category && a.action === action);
        if (existing) return existing;
        const approval: Approval = {
            id: shortId(),
            runId: run?.id,
            threadId,
            category,
            action,
            status: 'pending',
            createdAt: new Date().toISOString(),
        };
        this.state.approvals.push(approval);
        if (run && run.status === 'running') run.status = 'waiting';
        this.save();
        if (run) this.updateProgress(run, true);
        const title = run?.title ?? this.host?.threadMetadata(threadId)?.title ?? 'A background run';
        const text = [
            `**Needs your OK:** ${title} wants to ${CATEGORY_LABELS[category]}.`,
            '',
            // Labeled: phones before the auto-detect fix crash on a bare fence.
            '```text',
            clip(action, 600),
            '```',
            '',
            `Approve or decline here, or just tell me. (request ${approval.id}) @[Open the run](alma://thread/${threadId})`,
        ].join('\n');
        this.notify(
            text,
            { type: 'approval', approvalId: approval.id, runId: run?.id, threadId, category, status: 'pending', title },
            { title: 'Needs your OK', body: `${title} wants to ${CATEGORY_LABELS[category]}` },
            `approval:${approval.id}`
        );
        this.changed();
        return approval;
    }

    async decideApproval(id: string, approve: boolean): Promise<Approval> {
        const host = this.need();
        this.expireApprovals();
        const approval = this.state.approvals.find(a => a.id === id || a.id.startsWith(id));
        if (!approval) throw new PersonalError(404, 'No such request');
        if (approval.status !== 'pending') throw new PersonalError(409, `Already ${approval.status}`);
        approval.status = approve ? 'approved' : 'denied';
        approval.decidedAt = new Date().toISOString();
        const run = approval.runId ? this.getRun(approval.runId) : this.runForThread(approval.threadId);
        if (approval.messageId) {
            host.updateNoticeMeta(approval.messageId, {
                type: 'approval',
                approvalId: approval.id,
                runId: run?.id,
                threadId: approval.threadId,
                category: approval.category,
                status: approval.status,
                title: run?.title,
            });
        }
        if (approve) {
            this.state.grants.push({ threadId: approval.threadId, category: approval.category, expiresAt: Date.now() + GRANT_TTL_MS });
            if (run) {
                run.status = 'running';
                run.resumed = true;
                this.updateProgress(run, true);
            }
            this.save();
            const model = host.threadModel(approval.threadId) ?? host.defaultModel();
            if (model) {
                const text = `[The user approved request ${approval.id}] You may now ${CATEGORY_LABELS[approval.category]}: ${approval.action}\nDo exactly that, then finish with your conclusion.`;
                await this.whenIdle(approval.threadId);
                await host.startTurn(approval.threadId, model, text, run?.source ?? 'dispatch', { personalApprovalId: approval.id });
            }
        } else {
            if (run && run.status === 'waiting' && !this.pendingApprovals().some(a => a.runId === run.id)) {
                this.finishRun(run, 'done', `Declined: ${clip(approval.action, 160)}`, undefined, false);
            }
            this.save();
        }
        this.changed();
        return approval;
    }

    private expireApprovals(): void {
        const now = Date.now();
        let changed = false;
        for (const a of this.state.approvals) {
            if (a.status === 'pending' && now - Date.parse(a.createdAt) > APPROVAL_TTL_MS) {
                a.status = 'expired';
                changed = true;
            }
        }
        if (this.state.approvals.length > 300) {
            this.state.approvals = this.state.approvals.slice(-300);
            changed = true;
        }
        if (changed) this.save();
    }

    // ── routines (cron) ────────────────────────────────────────────────

    /** Called before a routine fires. A string means skip, with that reason. */
    beforeRoutine(_job: { id: string; name: string }): string | null {
        const s = this.settings();
        if (!overBudget(this.spentToday(), s.dailyBudgetUsd)) return null;
        // The cron service records the skip, which reaches onRoutineEnd.
        this.budgetNoticeOnce();
        return `Daily background budget ($${s.dailyBudgetUsd?.toFixed(2)}) reached`;
    }

    onRoutineStart(job: { id: string; name: string }, cronRunId: string, threadId: string | undefined): void {
        const existing = this.state.runs.find(r => r.cronRunId === cronRunId);
        if (existing) {
            // A retry runs in a new thread.
            if (threadId) existing.threadId = threadId;
            this.save();
            return;
        }
        this.newRun({ kind: 'routine', title: job.name, source: 'cron', jobId: job.id, cronRunId, threadId });
    }

    onRoutineEnd(
        job: { id: string; name: string; payload?: { threadId?: string } },
        cronRunId: string,
        result: string | null,
        error: string | null,
        threadId?: string
    ): void {
        let run = this.state.runs.find(r => r.cronRunId === cronRunId);
        if (!run) run = this.newRun({ kind: 'routine', title: job.name, source: 'cron', jobId: job.id, cronRunId, threadId });
        if (threadId) run.threadId = threadId;
        if (error?.startsWith('[Skipped]')) {
            this.finishRun(run, 'skipped', error.replace(/^\[Skipped\]\s*/, ''), undefined, false);
            return;
        }
        const nothing = (result ?? '').trim() === '(no output)' || !!error?.startsWith('[Delivery Skipped]');
        // A routine that already speaks in the main conversation needs no report of itself.
        const main = this.settings().threadId;
        const inMain = !!main && ((!!run.threadId && run.threadId === main) || job.payload?.threadId === main);
        if (this.state.approvals.some(a => a.runId === run!.id && a.status === 'pending')) {
            run.status = 'waiting';
            this.save();
            this.changed();
            return;
        }
        const failed = !!error && !/^\[Delivery (Success|Skipped)\]/.test(error);
        this.finishRun(
            run,
            failed ? 'failed' : 'done',
            failed ? undefined : nothing ? 'Nothing to report' : conclusionOf(result),
            failed ? error! : undefined,
            !nothing && !inMain
        );
    }

    /** The cron service's view of this agent. */
    cronObserver() {
        return {
            beforeRun: (job: { id: string; name: string }) => this.beforeRoutine(job),
            onRunStart: (job: { id: string; name: string }, runId: string, threadId: string) => this.onRoutineStart(job, runId, threadId),
            onRunEnd: (
                job: { id: string; name: string; payload?: { threadId?: string } },
                runId: string,
                result: string | null,
                error: string | null,
                threadId?: string
            ) => this.onRoutineEnd(job, runId, result, error, threadId),
        };
    }

    // ── dispatch ───────────────────────────────────────────────────────

    /**
     * A message the user sends to the main conversation while it is busy
     * never waits on, or bends, the turn in progress: it becomes its own
     * background run, whose progress and conclusion come back here.
     * Null when this is not the main conversation or no run can start.
     */
    async dispatchWhileBusy(threadId: string, text: string, context: string): Promise<BackgroundRun | null> {
        const main = this.mainThreadId();
        const ask = text.trim();
        if (!main || threadId !== main || !ask) return null;
        const task = [
            ask,
            '',
            "[The user sent this in the main conversation while you were busy with something else there, so it runs here on its own. Treat it as the user's request and answer it fully; your conclusion is posted back to them.]",
            ...(context ? ['', 'The main conversation so far (latest last), for context only:', context] : []),
        ].join('\n');
        try {
            return await this.dispatch({ title: clip(conclusionOf(ask, 60) || ask, 60), task, sourceThreadId: threadId });
        } catch (err) {
            console.warn('[Personal] busy dispatch failed:', err instanceof Error ? err.message : err);
            return null;
        }
    }

    async dispatch(input: { title?: string; task: string; model?: string; sourceThreadId?: string }): Promise<BackgroundRun> {
        const host = this.need();
        const task = (input.task ?? '').trim();
        if (!task) throw new PersonalError(400, 'task is required');
        const s = this.settings();
        if (overBudget(this.spentToday(), s.dailyBudgetUsd)) {
            throw new PersonalError(402, `Daily background budget ($${s.dailyBudgetUsd?.toFixed(2)}) reached; raise it or wait until tomorrow`);
        }
        const title = clip((input.title ?? '').trim() || conclusionOf(task, 60) || 'Work', 80);
        const model = input.model || (s.threadId ? host.threadModel(s.threadId) : null) || host.defaultModel();
        if (!model) throw new PersonalError(400, 'No model configured');
        const run = this.newRun({ kind: 'dispatch', title, source: 'dispatch' });
        const threadId = host.createThread(title, model, {
            personalRun: { runId: run.id, kind: 'dispatch', parentThreadId: input.sourceThreadId ?? s.threadId ?? null },
        });
        run.threadId = threadId;
        this.save();
        const text = [
            task,
            '',
            "[Dispatched from the user's main conversation. Work on your own until it is done; nobody is watching this thread.",
            'At each real milestone (found the options, finished a draft, hit a blocker) run `alma personal progress "<one short line>"` so the main conversation can follow along. Not for every step.]',
        ].join('\n');
        if (this.settings().reportResults && this.mainThreadId()) {
            this.notify(this.progressText(run), this.progressMeta(run), undefined, `progress:${run.id}`);
        }
        host.startTurn(threadId, model, text, 'dispatch', { personalRunId: run.id }).catch(err => {
            this.finishRun(run, 'failed', undefined, err instanceof Error ? err.message : String(err), true);
        });
        this.changed();
        return run;
    }

    // ── progress ───────────────────────────────────────────────────────

    /** A milestone the run reported itself (`alma personal progress`). */
    reportProgress(threadId: string, text: string): BackgroundRun {
        const run = this.runForThread(threadId);
        if (!run || (run.status !== 'running' && run.status !== 'waiting')) throw new PersonalError(404, 'This thread is not a running background run');
        const line = clip(text.replace(/\s+/g, ' ').trim(), 200);
        if (!line) throw new PersonalError(400, 'text is required');
        run.milestone = line;
        run.milestoneAt = new Date().toISOString();
        this.save();
        this.updateProgress(run, true);
        this.changed();
        return run;
    }

    private noteStep(threadId: string, toolName: string, input: unknown): void {
        const run = this.runForThread(threadId);
        if (!run || run.status !== 'running') return;
        run.steps = (run.steps ?? 0) + 1;
        run.lastStep = clip(describeToolCall(toolName, input).replace(/\s+/g, ' '), 120);
        this.updateProgress(run, false);
    }

    /** Rewrite the progress card now (a milestone) or at most every 15 s (steps). */
    private updateProgress(run: BackgroundRun, now: boolean): void {
        if (run.kind !== 'dispatch') return;
        const due = (this.progressAt.get(run.id) ?? 0) + PROGRESS_EVERY_MS;
        if (!now && Date.now() < due) {
            if (!this.progressTimers.has(run.id)) {
                const t = setTimeout(() => {
                    this.progressTimers.delete(run.id);
                    this.updateProgress(run, true);
                }, due - Date.now());
                t.unref?.();
                this.progressTimers.set(run.id, t);
            }
            return;
        }
        const pending = this.progressTimers.get(run.id);
        if (pending) clearTimeout(pending);
        this.progressTimers.delete(run.id);
        this.progressAt.set(run.id, Date.now());
        this.save();
        if (!run.progressMessageId || !this.host) return;
        if (!this.host.updateNotice(run.progressMessageId, this.progressText(run), this.progressMeta(run))) run.progressMessageId = undefined;
    }

    private progressMeta(run: BackgroundRun): PersonalNoticeMeta {
        return { type: 'progress', runId: run.id, kind: run.kind, status: run.status, threadId: run.threadId, title: run.title };
    }

    /** The card's text. Short on purpose: it sits in the main conversation's context. */
    private progressText(run: BackgroundRun): string {
        const link = run.threadId ? ` @[Open the run](alma://thread/${run.threadId})` : '';
        const steps = run.steps ? `${run.steps} step${run.steps === 1 ? '' : 's'}` : '';
        switch (run.status) {
            case 'done':
                return `**Dispatched:** ${run.title} — done${steps ? ` after ${steps}` : ''}.${link}`;
            case 'failed':
                return `**Dispatched:** ${run.title} — stopped${steps ? ` after ${steps}` : ''}.${link}`;
            case 'waiting':
                return `**Dispatched:** ${run.title} — waiting for your OK.${run.milestone ? `\nLatest: ${run.milestone}` : ''}${link}`;
            default: {
                const latest = run.milestone ?? run.lastStep;
                return `**Dispatched:** ${run.title} — working${steps ? ` (${steps})` : ''}…${latest ? `\nLatest: ${latest}` : ''}${link}`;
            }
        }
    }

    // ── routing ────────────────────────────────────────────────────────

    async inbound(m: InboundMessage): Promise<{ run: BackgroundRun; decision: TriageDecision }> {
        const host = this.need();
        const text = (m.text ?? '').trim();
        if (!text && !m.subject) throw new PersonalError(400, 'text is required');
        const msg: InboundMessage = { ...m, source: (m.source || 'external').slice(0, 40), text };
        const s = this.settings();
        // "Chrome", not "Notification from Chrome": the app is who it is from.
        const sender = msg.source === 'notification' && msg.from ? msg.from : `${capitalize(msg.source)}${msg.from ? ` from ${msg.from}` : ''}`;
        const title = clip(msg.subject?.trim() || sender, 80);
        const run = this.newRun({ kind: 'inbound', title, source: 'routed' });

        // A flood (a mailing-list storm, a script in a loop) must not become a bill.
        const now = Date.now();
        this.inboundTimes = this.inboundTimes.filter(t => now - t < 3600_000);
        this.inboundTimes.push(now);
        const flooded = this.inboundTimes.length > INBOUND_PER_HOUR;
        const broke = overBudget(this.spentToday(), s.dailyBudgetUsd);

        const key = inboundKey(msg);
        const knownThread = this.state.routes[key] && host.threadExists(this.state.routes[key]) ? this.state.routes[key] : undefined;
        const candidates = host.recentThreads().filter(c => c.id !== s.threadId);
        if (knownThread && !candidates.some(c => c.id === knownThread)) {
            candidates.unshift({ id: knownThread, title: host.threadMetadata(knownThread)?.title ?? 'Earlier conversation' });
        }

        let decision: TriageDecision;
        if (flooded || broke) {
            decision = { ...fallbackTriage(msg), interrupt: false };
            decision.reason = flooded ? 'too many messages this hour' : 'daily budget reached';
            if (decision.action !== 'ignore') decision.action = 'notify';
        } else {
            const { system, prompt } = buildTriagePrompt(msg, candidates, s.routing.autoHandle);
            decision = parseTriage(await host.smallText(system, prompt), candidates, s.routing.autoHandle) ?? fallbackTriage(msg);
        }
        // The same conversation keeps going in the same thread.
        if (decision.action === 'new_thread' && knownThread) {
            decision.action = 'existing_thread';
            decision.threadId = knownThread;
        }
        run.inbound = {
            source: msg.source,
            from: msg.from,
            subject: msg.subject,
            action: decision.action,
            interrupt: decision.interrupt,
            reason: decision.reason,
        };
        const summary = decision.summary || clip(msg.subject || conclusionOf(text, 160), 200);

        if (decision.action === 'ignore') {
            this.finishRun(run, 'done', `Ignored: ${decision.reason || summary}`, undefined, false);
            // Most Mac notifications are chatter; listing every one would bury the runs that matter.
            if (msg.source === 'notification') {
                this.state.runs = this.state.runs.filter(r => r !== run);
                this.save();
                this.changed();
            }
            return { run, decision };
        }

        let workThread: string | undefined;
        if (decision.action === 'new_thread' || decision.action === 'existing_thread') {
            const model = (decision.threadId && host.threadModel(decision.threadId)) || (s.threadId && host.threadModel(s.threadId)) || host.defaultModel();
            if (model) {
                workThread =
                    decision.threadId ??
                    host.createThread(decision.title || title, model, { personalRun: { runId: run.id, kind: 'inbound', parentThreadId: s.threadId } });
                this.state.routes[key] = workThread;
                run.threadId = workThread;
                const body = [
                    `[Incoming ${msg.source}${msg.from ? ` from ${msg.from}` : ''}${msg.subject ? ` — ${msg.subject}` : ''}]`,
                    msg.url ? `Link: ${msg.url}` : '',
                    '',
                    clip(text, 12000),
                    '',
                    '[Routed here by the main conversation. Work out what it needs and do the parts you can; anything that sends a reply as the user needs their OK.]',
                ]
                    .filter((l, i, a) => l !== '' || (i > 0 && a[i - 1] !== ''))
                    .join('\n');
                this.save();
                await this.whenIdle(workThread, 2000);
                host.startTurn(workThread, model, body, 'routed', { personalRunId: run.id }).catch(err => {
                    this.finishRun(run, 'failed', undefined, err instanceof Error ? err.message : String(err), decision.interrupt);
                });
            } else {
                decision.action = 'notify';
            }
        }

        // The main conversation hears about it now only if it is worth it.
        if (decision.action === 'notify' || decision.interrupt) {
            const link = workThread ? ` @[${decision.action === 'existing_thread' ? 'Continues here' : 'Handling it here'}](alma://thread/${workThread})` : '';
            this.notify(
                `**${sender}:** ${summary}${link}`,
                { type: 'inbound', runId: run.id, kind: 'inbound', status: workThread ? 'running' : 'done', threadId: workThread, title },
                decision.interrupt ? { title: sender, body: summary } : undefined,
                `run:${run.id}`
            );
        }
        if (!workThread) this.finishRun(run, 'done', summary, undefined, false);
        this.changed();
        return { run, decision };
    }

    /** One app's new Mac notifications, from the watcher (Settings → Route Mac notifications). */
    async onNotifications(batch: { bundleId: string; app: string; subject?: string; text: string }): Promise<void> {
        const s = this.settings();
        if (!s.routing.notifications || !this.mainThreadId()) return;
        if (!batch.text.trim() && !batch.subject) return;
        await this.inbound({ source: 'notification', from: batch.app, subject: batch.subject, text: batch.text || batch.subject || '' });
    }

    // ── turn events ────────────────────────────────────────────────────

    /** Fed every thread broadcast (cheap: only two event types matter). */
    onThreadEvent(type: string, data: ThreadEventData | null | undefined): void {
        if (!this.host || !data?.threadId) return;
        if (type === 'generation_completed') this.onCompleted(data);
        else if (type === 'generation_error') this.onError(data);
    }

    private onCompleted(data: ThreadEventData): void {
        const host = this.host!;
        const threadId = data.threadId;
        const bg = this.isBackgroundTurn(threadId, data.source) || this.isBackgroundThread(threadId);
        if (!bg) return;
        let cost = 0;
        if (data.usage && data.model) {
            const model = data.providerId ? `${data.providerId}:${data.model}` : data.model;
            try {
                cost = host.costOf(model, data.usage);
            } catch {
                cost = 0;
            }
        }
        if (cost > 0) {
            const day = localDay();
            this.state.spend[day] = (this.state.spend[day] ?? 0) + cost;
            // Keep a month of days.
            const days = Object.keys(this.state.spend).sort();
            for (const d of days.slice(0, Math.max(0, days.length - 40))) delete this.state.spend[d];
        }
        const run = this.runForThread(threadId);
        if (run) run.costUsd = round(run.costUsd + cost);
        this.save();
        if (!run) return;
        // Routines finish through the cron service (onRoutineEnd) unless an approval resumed them.
        if (run.kind === 'routine' && !run.resumed) return;
        if (run.status !== 'running' && run.status !== 'waiting') return;
        if (this.state.approvals.some(a => a.runId === run.id && a.status === 'pending')) {
            run.status = 'waiting';
            this.save();
            this.changed();
            return;
        }
        const text = data.assistantMessageId ? host.messageText(data.assistantMessageId) : null;
        const loud = run.kind !== 'inbound' || !!run.inbound?.interrupt;
        this.finishRun(run, 'done', conclusionOf(text) || 'Finished', undefined, loud);
    }

    private onError(data: ThreadEventData): void {
        const run = this.runForThread(data.threadId);
        if (!run || run.status !== 'running' || (run.kind === 'routine' && !run.resumed)) return;
        const message = typeof data.error === 'string' ? data.error : typeof data.message === 'string' ? data.message : 'Generation failed';
        this.finishRun(run, 'failed', undefined, clip(message, 300), run.kind !== 'inbound' || !!run.inbound?.interrupt);
    }

    // ── internals ──────────────────────────────────────────────────────

    private newRun(r: Partial<BackgroundRun> & { kind: RunKind; title: string; source: string }): BackgroundRun {
        const run: BackgroundRun = { id: shortId(), status: 'running', startedAt: new Date().toISOString(), costUsd: 0, ...r };
        this.state.runs.push(run);
        if (this.state.runs.length > MAX_RUNS) this.state.runs = this.state.runs.slice(-MAX_RUNS);
        this.save();
        this.changed();
        return run;
    }

    private runForThread(threadId: string): BackgroundRun | undefined {
        for (let i = this.state.runs.length - 1; i >= 0; i--) if (this.state.runs[i].threadId === threadId) return this.state.runs[i];
        return undefined;
    }

    private runTitle(runId?: string): string {
        return (runId && this.getRun(runId)?.title) || 'A background run';
    }

    private finishRun(run: BackgroundRun, status: RunStatus, summary: string | undefined, error: string | undefined, report: boolean): void {
        run.status = status;
        run.completedAt = new Date().toISOString();
        run.summary = summary;
        run.error = error;
        run.resumed = false;
        this.save();
        this.updateProgress(run, true);
        this.changed();
        if (!report || !this.settings().reportResults || !this.mainThreadId()) return;
        const label = run.kind === 'routine' ? 'Routine' : run.kind === 'dispatch' ? 'Done' : 'Handled';
        const link = run.threadId ? ` @[Open the run](alma://thread/${run.threadId})` : '';
        const text =
            status === 'failed'
                ? `**${run.title}** didn't finish: ${clip(error ?? 'unknown error', 300)}${link}`
                : `**${run.title}** — ${summary || 'finished'}${link}`;
        this.notify(
            text,
            { type: 'report', runId: run.id, kind: run.kind, status, threadId: run.threadId, title: run.title },
            {
                title: status === 'failed' ? `${run.title} didn't finish` : `${label}: ${run.title}`,
                body: clip(status === 'failed' ? (error ?? '') : summary || 'Finished', 140),
            },
            `run:${run.id}`
        );
    }

    private budgetDayNoticed: string | null = null;
    private budgetNoticeOnce(): void {
        const day = localDay();
        if (this.budgetDayNoticed === day) return;
        this.budgetDayNoticed = day;
        const s = this.settings();
        this.notify(
            `**Background budget reached** — today's $${s.dailyBudgetUsd?.toFixed(2)} is used up, so routines and dispatched work are paused until tomorrow. Raise the limit in Rules if they should keep going.`,
            { type: 'report', status: 'skipped', title: 'Budget' },
            { title: 'Background budget reached', body: 'Routines are paused until tomorrow' }
        );
    }

    /** Post into the main conversation now, or as soon as its current turn ends. */
    private notify(text: string, meta: PersonalNoticeMeta, push?: { title: string; body: string }, onPosted?: string): void {
        if (!this.mainThreadId()) return;
        this.state.queue.push({ text, meta, push, onPosted });
        this.save();
        this.flush();
    }

    private flush(): void {
        const host = this.host;
        const main = this.mainThreadId();
        if (!host || !main) return;
        while (this.state.queue.length) {
            const n = this.state.queue[0];
            const id = host.postNotice(main, n.text, n.meta);
            if (!id) break;
            this.state.queue.shift();
            if (n.onPosted?.startsWith('run:')) {
                const run = this.getRun(n.onPosted.slice(4));
                if (run) run.reportMessageId = id;
            } else if (n.onPosted?.startsWith('progress:')) {
                const run = this.getRun(n.onPosted.slice(9));
                if (run) {
                    run.progressMessageId = id;
                    // It may have moved on while the card waited for the main thread to go idle.
                    if (run.steps || run.milestone || run.status !== 'running') host.updateNotice(id, this.progressText(run), this.progressMeta(run));
                }
            } else if (n.onPosted?.startsWith('approval:')) {
                const a = this.state.approvals.find(x => x.id === n.onPosted!.slice(9));
                if (a) a.messageId = id;
            }
            if (n.push) host.pushPhone(main, n.push.title, n.push.body);
        }
        this.save();
        if (this.state.queue.length) this.scheduleFlush();
    }

    private scheduleFlush(): void {
        if (this.flushTimer) return;
        this.flushTimer = setTimeout(() => {
            this.flushTimer = null;
            this.flush();
        }, 4000);
    }

    private async whenIdle(threadId: string, maxMs = 5 * 60_000): Promise<void> {
        const host = this.need();
        const until = Date.now() + maxMs;
        while (host.isGenerating(threadId) && Date.now() < until) await new Promise(r => setTimeout(r, 1500));
    }

    private changed(): void {
        this.host?.broadcast('personal_state_changed', {});
    }

    private need(): PersonalHost {
        if (!this.host) throw new PersonalError(503, 'Personal agent is not ready');
        return this.host;
    }

    private load(): void {
        try {
            const raw = JSON.parse(fs.readFileSync(this.file, 'utf-8'));
            this.state = {
                settings: raw.settings && typeof raw.settings === 'object' ? raw.settings : undefined,
                runs: Array.isArray(raw.runs) ? raw.runs : [],
                approvals: Array.isArray(raw.approvals) ? raw.approvals : [],
                spend: raw.spend && typeof raw.spend === 'object' ? raw.spend : {},
                routes: raw.routes && typeof raw.routes === 'object' ? raw.routes : {},
                grants: Array.isArray(raw.grants) ? raw.grants : [],
                queue: Array.isArray(raw.queue) ? raw.queue : [],
            };
        } catch {
            // First run, or an unreadable file: start empty.
        }
    }

    private save(): void {
        try {
            fs.mkdirSync(path.dirname(this.file), { recursive: true });
            const tmp = `${this.file}.tmp`;
            fs.writeFileSync(tmp, JSON.stringify(this.state));
            fs.renameSync(tmp, this.file);
        } catch (err) {
            console.error('[Personal] Failed to save state:', err);
        }
    }
}

export class PersonalError extends Error {
    constructor(
        readonly status: number,
        message: string
    ) {
        super(message);
    }
}

function shortId(): string {
    return randomUUID().replace(/-/g, '').slice(0, 10);
}

function round(n: number): number {
    return Math.round(n * 10000) / 10000;
}

const SOURCE_NAMES: Record<string, string> = {
    sms: 'SMS',
    imessage: 'iMessage',
    whatsapp: 'WhatsApp',
    email: 'Email',
    telegram: 'Telegram',
    notification: 'Notification',
};

function capitalize(s: string): string {
    const known = SOURCE_NAMES[s.toLowerCase()];
    if (known) return known;
    return s ? s[0].toUpperCase() + s.slice(1) : s;
}

let current: PersonalAgent | null = null;

/** The server's instance (null until the server starts; tests never set it). */
export function getPersonalAgent(): PersonalAgent | null {
    return current;
}

export function setPersonalAgent(agent: PersonalAgent | null): void {
    current = agent;
}
