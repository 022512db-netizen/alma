import { BrowserWindow, ipcMain } from './headless/electron-shim';
import { channelMappingService } from './channels/channel-mapping';
import { beginUserWait, userWaitState } from './user-wait';
import { databaseService } from './database-sqlite';

export type ToolApprovalSource = 'bash' | 'acp' | 'ptc';
export type ToolApprovalDecisionReason = 'approved' | 'rejected' | 'timeout' | 'no-window' | 'aborted';
export type ToolApprovalAction = 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';

export interface ToolApprovalRequestInput {
    source: ToolApprovalSource;
    title: string;
    message: string;
    confirmLabel?: string;
    cancelLabel?: string;
    type?: 'info' | 'warning' | 'danger';
    timeoutMs?: number;
    threadId?: string;
    metadata?: Record<string, unknown>;
    /** Unblocks the pending approval (auto-deny) when the caller's generation is stopped. */
    abortSignal?: AbortSignal;
}

export interface ToolApprovalDialogRequest {
    requestId: string;
    source: ToolApprovalSource;
    title: string;
    message: string;
    confirmLabel?: string;
    cancelLabel?: string;
    type?: 'info' | 'warning' | 'danger';
    threadId?: string;
    metadata?: Record<string, unknown>;
}

export interface ToolApprovalDialogResponse {
    action: ToolApprovalAction;
    reason?: string;
}

export interface ToolApprovalDecision {
    requestId: string;
    approved: boolean;
    reason: ToolApprovalDecisionReason;
    action: ToolApprovalAction;
    denyReason?: string;
}

interface ActiveRequest {
    request: ToolApprovalDialogRequest;
    resolve: (decision: ToolApprovalDecision) => void;
    timeoutHandle: ReturnType<typeof setTimeout> | null;
    allowPolicyKeys: string[];
    abortCleanup: (() => void) | null;
}

const MAX_APPROVAL_TIMEOUT_MS = 120_000;
// Approvals must NEVER be unbounded: a request the renderer lost (window reload,
// dialog never rendered) used to park its tool call — and, with the old global
// serialization, EVERY later approval — forever. See the run_script hang family:
// timeout_ms only guards the sandbox, so an un-answered approval made the whole
// conversation sit "running" for hours. Unanswered requests auto-deny after this.
// It is a day, not minutes: a long task waits for its user (the turn's
// clocks stop while a card waits, user-wait.ts) instead of failing because
// they stepped away; a lost card comes back with the handoff pull-sync, and
// Stop ends the wait at once.
const DEFAULT_APPROVAL_TIMEOUT_MS = 24 * 60 * 60_000;

// All pending approvals, delivered to windows immediately and concurrently.
// (The old design serialized through a single active request; one dropped
// response silently wedged the entire approval pipeline until app restart.)
const activeRequests = new Map<string, ActiveRequest>();
const alwaysAllowPolicyKeys = new Set<string>();
export type ToolApprovalEvent = { type: 'show'; request: ToolApprovalDialogRequest } | { type: 'resolved'; decision: ToolApprovalDecision };
const approvalListeners = new Set<(event: ToolApprovalEvent) => void>();

/** Only trusted in-process transports (desktop IPC and authenticated E2E). */
export function getPendingToolApprovals(): ToolApprovalDialogRequest[] {
    return Array.from(activeRequests.values(), active => structuredClone(active.request));
}

export function respondToToolApproval(requestId: string, response: boolean | ToolApprovalDialogResponse): boolean {
    return respondToRequest(requestId, normalizeDialogResponse(response));
}

export function subscribeToolApprovals(listener: (event: ToolApprovalEvent) => void): () => void {
    approvalListeners.add(listener);
    return () => {
        approvalListeners.delete(listener);
    };
}

function notifyApprovalListeners(event: ToolApprovalEvent): void {
    for (const listener of approvalListeners) {
        try {
            listener(structuredClone(event));
        } catch (error) {
            console.warn('[ToolApproval] Transport listener failed:', error);
        }
    }
}
let approvalHandlerRegistered = false;

// go-bridge(tool-approvals): with ALMA_GO_TOOL_APPROVAL_URL the Go server
// holds the pending approvals, their timeouts and the grants; every request
// is asked there over a held-open POST, and the abortSignal ends it.
let goServer: { base: string; secret: string } | null = null;

export function useGoServer(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

/**
 * Where the pending approvals live when Go holds them (its public port, which
 * serves /api/handoff/tool-approvals and its WebSocket); null while they are
 * this process's. A tunnel's handoff requests go there: this process's list
 * is empty then (Discord: Aethryn, remote window never showed the card).
 */
export function goToolApprovalBase(): string | null {
    return goServer?.base ?? null;
}

/**
 * Whether an approval card of threadId waits for an answer now: one Node
 * asked for (user-wait.ts), or one Go holds for a turn it runs (its bash
 * gate, run_script). The Go turn bridge's idle timer waits on with it.
 */
export async function threadWaitsOnUser(threadId: string): Promise<boolean> {
    if (userWaitState(threadId).waiting) return true;
    if (!goServer) return false;
    const res = await fetch(goServer.base + '/__alma_go/tool-approvals-node', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': goServer.secret },
        body: JSON.stringify({ op: 'waiting', threadId }),
        signal: AbortSignal.timeout(10_000),
    });
    if (!res.ok) throw new Error(`Go bridge tool-approvals: HTTP ${res.status}`);
    const out = (await res.json()) as { value?: unknown };
    return out.value === true;
}

async function requestFromGo(input: ToolApprovalRequestInput): Promise<ToolApprovalDecision> {
    const server = goServer!;
    const { abortSignal, ...rest } = input;
    // An already-fired signal is passed along, not sent: Go still runs the
    // skips and the grants first, as below.
    const aborted = abortSignal?.aborted === true;
    try {
        const res = await fetch(server.base + '/__alma_go/tool-approvals-node', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
            body: JSON.stringify({ op: 'request', input: rest, ...(aborted ? { aborted: true } : {}) }),
            signal: aborted ? undefined : abortSignal,
        });
        if (!res.ok) throw new Error(`Go bridge tool-approvals: HTTP ${res.status}`);
        // The answer follows the spaces written while the card waits.
        const out = JSON.parse(await res.text()) as { value?: ToolApprovalDecision; error?: unknown };
        if (out.error !== undefined) throw new Error(String(out.error));
        return out.value as ToolApprovalDecision;
    } catch (error) {
        if (abortSignal?.aborted) return { requestId: createRequestId(), approved: false, reason: 'aborted', action: 'deny' };
        console.warn('[ToolApproval] Go dispatcher failed:', error);
        return { requestId: createRequestId(), approved: false, reason: 'no-window', action: 'deny' };
    }
}

/**
 * approvalWithoutAsking, wherever the dispatcher lives: in Go mode the grants
 * and skips are Go's, so it asks Go (op peek) and never raises a card. A Go
 * that cannot be reached decides nothing (null): requestToolApproval then
 * asks, and answers as it does.
 */
export async function decideWithoutAsking(input: ToolApprovalRequestInput): Promise<ToolApprovalDecision | null> {
    if (!goServer) return approvalWithoutAsking(input);
    const rest: ToolApprovalRequestInput = { ...input };
    delete rest.abortSignal;
    try {
        const res = await fetch(goServer.base + '/__alma_go/tool-approvals-node', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': goServer.secret },
            body: JSON.stringify({ op: 'peek', input: rest }),
        });
        if (!res.ok) throw new Error(`Go bridge tool-approvals: HTTP ${res.status}`);
        const out = JSON.parse(await res.text()) as { value?: ToolApprovalDecision | null; error?: unknown };
        if (out.error !== undefined) throw new Error(String(out.error));
        return out.value ?? null;
    } catch (error) {
        console.warn('[ToolApproval] Go dispatcher failed:', error);
        return null;
    }
}

function normalizeTimeoutMs(timeoutMs?: number): number {
    if (typeof timeoutMs !== 'number' || !Number.isFinite(timeoutMs) || timeoutMs <= 0) {
        return DEFAULT_APPROVAL_TIMEOUT_MS;
    }
    return Math.min(timeoutMs, MAX_APPROVAL_TIMEOUT_MS);
}

function createRequestId(): string {
    return `tool-approval-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}

function sanitizeReasonText(reason: unknown): string | undefined {
    if (typeof reason !== 'string') {
        return undefined;
    }
    const trimmed = reason.trim();
    if (!trimmed) {
        return undefined;
    }
    return trimmed.slice(0, 800);
}

function normalizeDialogResponse(rawResponse: boolean | ToolApprovalDialogResponse | null | undefined): ToolApprovalDialogResponse {
    if (typeof rawResponse === 'boolean') {
        return {
            action: rawResponse ? 'allow_once' : 'deny',
        };
    }

    if (rawResponse && typeof rawResponse === 'object') {
        const action = rawResponse.action;
        if (action === 'allow_once' || action === 'allow_always' || action === 'deny' || action === 'deny_with_reason') {
            return {
                action,
                reason: sanitizeReasonText(rawResponse.reason),
            };
        }
    }

    return {
        action: 'deny',
    };
}

// Commands that can destroy work beyond repair: recursive or forced rm, find
// -delete, git reset --hard / clean / push --force / branch -D, sudo, dd of=,
// mkfs, shred, rmtree/rimraf. A thread's "Always Allow" never covers them:
// one Always Allow on `ls -la 2>&1` granted `bash:thread:<id>:all`, after
// which `rm -rf "$unset"/` ran with no card (Discord: flydreamu2). Each one
// still asks, and Always Allow on its card grants that exact command only.
// Mirrored in server-go/internal/toolapproval (destructiveBash).
const DESTRUCTIVE_BASH = [
    /\brm\s+(?:[^;&|\n]*\s)?(?:-[a-zA-Z]*[rRf]|--recursive|--force)/,
    /\bfind\b[^;&|\n]*\s-delete\b/,
    /\bgit\s+(?:[^;&|\n]*\s)?(?:reset\s+(?:[^;&|\n]*\s)?--hard|clean\s+(?:[^;&|\n]*\s)?-[a-zA-Z]*[fdxX]|push\s+(?:[^;&|\n]*\s)?(?:--force|-f\b)|branch\s+(?:[^;&|\n]*\s)?-D\b)/,
    /\b(?:sudo|shred|mkfs(?:\.[a-z0-9]+)?)\b/,
    /\bdd\s+[^;&|\n]*\bof=/,
    /\b(?:rmtree|rimraf)\b/,
];

export function isDestructiveBashCommand(command: string): boolean {
    return DESTRUCTIVE_BASH.some(re => re.test(command));
}

function buildAlwaysAllowPolicyKeys(input: ToolApprovalRequestInput): string[] {
    const threadScope = input.threadId ? `thread:${input.threadId}` : 'thread:global';
    const keys: string[] = [];

    if (input.source === 'bash') {
        const command = typeof input.metadata?.command === 'string' ? input.metadata.command.trim() : '';
        if (command) {
            keys.push(`${input.source}:${threadScope}:command:${command}`);
        }
        // "Always Allow" should apply to subsequent bash requests in this
        // thread, except the destructive ones.
        if (!isDestructiveBashCommand(command)) keys.push(`${input.source}:${threadScope}:all`);
        return keys;
    }

    if (input.source === 'acp') {
        const kind = typeof input.metadata?.kind === 'string' ? input.metadata.kind.trim() : '';
        const toolName = typeof input.metadata?.toolName === 'string' ? input.metadata.toolName.trim() : '';
        const acpScope = kind || toolName;
        if (acpScope) {
            keys.push(`${input.source}:${threadScope}:tool:${acpScope}`);
        }
        keys.push(`${input.source}:${threadScope}:all`);
        return keys;
    }

    if (input.source === 'ptc') {
        // "Always Allow" applies to subsequent run_script calls in this thread.
        keys.push(`${input.source}:${threadScope}:all`);
        return keys;
    }

    return keys;
}

/**
 * A thread's "Always Allow" outlives the server: a long task (a render that
 * runs for an hour, work resumed the next day) spans app restarts, and an
 * in-memory grant lost there asked the user again for everything they had
 * already allowed in that thread. Threadless grants stay in memory only.
 */
function persistGrants(threadId: string | undefined, keys: string[]): void {
    if (!threadId || keys.length === 0) return;
    try {
        databaseService.addToolApprovalGrants(threadId, keys);
    } catch (error) {
        console.warn('[ToolApproval] Failed to persist Always Allow grant:', error);
    }
}

function hasGrant(input: ToolApprovalRequestInput, keys: string[]): boolean {
    if (keys.some(key => alwaysAllowPolicyKeys.has(key))) return true;
    if (!input.threadId) return false;
    try {
        if (!databaseService.hasToolApprovalGrant(keys)) return false;
    } catch {
        return false;
    }
    for (const key of keys) alwaysAllowPolicyKeys.add(key);
    return true;
}

function shouldSkipApprovalForSubagent(input: ToolApprovalRequestInput): boolean {
    return input.metadata?.isSubagent === true;
}

function shouldSkipApprovalForChannelSource(input: ToolApprovalRequestInput): boolean {
    const source = typeof input.metadata?.source === 'string' ? input.metadata.source.toLowerCase().trim() : '';
    if (!source) {
        return false;
    }
    return (
        source.startsWith('telegram') ||
        source === 'discord' ||
        source === 'feishu' ||
        source === 'lark' ||
        source === 'cron' ||
        source === 'heartbeat' ||
        // Personal-agent runs: nobody is at a dialog; their own rules gate them
        // (electron/personal, checked in toolHooks before every call).
        source === 'dispatch' ||
        source === 'routed'
    );
}

function shouldSkipApprovalForCronThread(threadId?: string): boolean {
    if (!threadId) {
        return false;
    }
    try {
        const thread = databaseService.getThreadById(threadId);
        if (!thread) return false;
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        return !!(thread.metadata as any)?.isCron || thread.title?.startsWith('⏰ Cron:');
    } catch {
        return false;
    }
}

function shouldSkipApprovalForThread(threadId?: string): boolean {
    if (!threadId) {
        return false;
    }

    try {
        const activeMapping = channelMappingService.getMappingByThreadId(threadId);
        if (activeMapping) {
            return (
                activeMapping.platform === 'telegram' ||
                activeMapping.platform === 'discord' ||
                activeMapping.platform === 'feishu' ||
                activeMapping.platform === 'lark'
            );
        }

        // Fallback to historical mapping (inactive included) so channel threads keep the
        // no-approval behavior even if active mapping state has changed.
        const anyMapping = channelMappingService.getAnyMappingByThreadId(threadId);
        if (!anyMapping) {
            return false;
        }

        return anyMapping.platform === 'telegram' || anyMapping.platform === 'discord' || anyMapping.platform === 'feishu' || anyMapping.platform === 'lark';
    } catch (error) {
        console.warn('[ToolApproval] Failed to inspect thread-channel mapping:', error);
        return false;
    }
}

function ensureToolApprovalHandler(): void {
    if (approvalHandlerRegistered) return;
    approvalHandlerRegistered = true;

    if (typeof ipcMain?.handle !== 'function') {
        return;
    }

    ipcMain.handle('tool-approval-dialog-respond', (_event, requestId: string, response: boolean | ToolApprovalDialogResponse) => {
        const handled = respondToToolApproval(requestId, response);
        return { ok: handled };
    });

    // Renderer pull-sync: a freshly (re)loaded window has lost its in-memory
    // pending-approval state — let it re-fetch everything still waiting so a
    // reload can never orphan an approval request.
    ipcMain.handle('tool-approval-dialog-pending', () => {
        return getPendingToolApprovals();
    });
}

function respondToRequest(requestId: string, response: ToolApprovalDialogResponse): boolean {
    const active = activeRequests.get(requestId);
    if (!active) {
        return false;
    }

    const action = response.action;
    const approved = action === 'allow_once' || action === 'allow_always';
    const denyReason = action === 'deny_with_reason' ? sanitizeReasonText(response.reason) : undefined;

    if (action === 'allow_always') {
        for (const key of active.allowPolicyKeys) {
            alwaysAllowPolicyKeys.add(key);
        }
        persistGrants(active.request.threadId, active.allowPolicyKeys);
    }

    finalizeRequest(requestId, {
        approved,
        reason: approved ? 'approved' : 'rejected',
        action,
        denyReason,
    });

    // "Always Allow" covers every request the granted keys cover — including
    // ones already waiting. A model that issues parallel calls (GPT-5.x sends
    // parallel_tool_calls) raises one card per call at once; without this, the
    // user's "Always Allow" on the first card left its sibling still asking.
    if (action === 'allow_always' && active.allowPolicyKeys.length > 0) {
        const granted = new Set(active.allowPolicyKeys);
        for (const [siblingId, sibling] of Array.from(activeRequests.entries())) {
            if (!sibling.allowPolicyKeys.some(key => granted.has(key))) continue;
            finalizeRequest(siblingId, { approved: true, reason: 'approved', action: 'allow_always' });
        }
    }
    return true;
}

function finalizeRequest(requestId: string, outcome: Omit<ToolApprovalDecision, 'requestId'>): void {
    const active = activeRequests.get(requestId);
    if (!active) {
        return;
    }
    activeRequests.delete(requestId);

    if (active.timeoutHandle) {
        clearTimeout(active.timeoutHandle);
    }
    active.abortCleanup?.();

    const decision: ToolApprovalDecision = {
        requestId,
        ...outcome,
    };
    active.resolve(decision);
    broadcastApprovalResolution(decision);
}

/**
 * Settings → "Auto-approve all tool requests" just turned on: the cards
 * already waiting are approved too. Only new requests read the setting, so
 * a run that was waiting kept asking ("运行脚本" still came up after the
 * switch was on — Discord: Miracle-). Mirrored in server-go
 * (toolapproval.Dispatcher.ApproveWaiting).
 */
export function approveWaitingRequests(): number {
    const ids = [...activeRequests.keys()];
    for (const id of ids) finalizeRequest(id, { approved: true, reason: 'approved', action: 'allow_once' });
    return ids.length;
}

/** security.autoApproveToolRequests, as shouldSkipApprovalGlobally reads it. */
export function autoApproveOn(settings: unknown): boolean {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    return (settings as any)?.security?.autoApproveToolRequests === true;
}

function broadcastApprovalResolution(decision: ToolApprovalDecision): void {
    notifyApprovalListeners({ type: 'resolved', decision });
    const allWindows = BrowserWindow.getAllWindows().filter(window => !window.isDestroyed());
    for (const window of allWindows) {
        try {
            window.webContents.send('tool-approval-dialog-resolved', decision);
        } catch (error) {
            console.warn('[ToolApproval] Failed to broadcast resolution:', error);
        }
    }
}

function sendApprovalRequestToWindows(request: ToolApprovalDialogRequest): boolean {
    const allWindows = BrowserWindow.getAllWindows().filter(window => !window.isDestroyed());
    // An authenticated handoff window can answer even when no local window is open.
    let sent = approvalListeners.size > 0;
    notifyApprovalListeners({ type: 'show', request });
    for (const window of allWindows) {
        try {
            window.webContents.send('tool-approval-dialog-show', request);
            sent = true;
        } catch (error) {
            console.warn('[ToolApproval] Failed to send request to window:', error);
        }
    }
    return sent;
}

/**
 * security.trustedWorkspaceIds: projects whose chats run every tool without
 * asking ("Trust This Project" on the card, the project's menu). A worktree
 * of a trusted project is trusted with it. (X: @fukui_wuzhi)
 */
export function trustedWorkspaceIdsOf(settings: unknown): string[] {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const ids = (settings as any)?.security?.trustedWorkspaceIds;
    return Array.isArray(ids) ? ids.filter((id): id is string => typeof id === 'string' && id !== '') : [];
}

function shouldSkipApprovalForTrustedWorkspace(threadId?: string): boolean {
    if (!threadId) return false;
    try {
        const settingsRow = databaseService.getSettings();
        if (!settingsRow) return false;
        const trusted = trustedWorkspaceIdsOf(JSON.parse(settingsRow.settingsData));
        if (trusted.length === 0) return false;
        const thread = databaseService.getThreadById(threadId);
        if (!thread?.workspaceId) return false;
        if (trusted.includes(thread.workspaceId)) return true;
        const parent = databaseService.getWorkspaceById(thread.workspaceId)?.parentWorkspaceId;
        return !!parent && trusted.includes(parent);
    } catch {
        return false;
    }
}

function shouldSkipApprovalGlobally(): boolean {
    try {
        const settingsRow = databaseService.getSettings();
        if (!settingsRow) return false;
        return autoApproveOn(JSON.parse(settingsRow.settingsData));
    } catch {
        return false;
    }
}

/**
 * The decision this request gets without asking anyone — a headless policy,
 * global auto-approve, a subagent/channel/cron run, or an "Always Allow" on
 * record — or null when someone would be asked. Callers that do work only to
 * phrase a prompt (the Bash analyzer's model call) check this first.
 */
export function approvalWithoutAsking(input: ToolApprovalRequestInput): ToolApprovalDecision | null {
    // In headless mode ALMA_TOOL_APPROVAL decides: 'auto' (default) approves,
    // 'deny' refuses, and 'ask' falls through to the normal flow, which asks
    // the paired phone and denies when no client is connected to answer.
    const headlessPolicy = process.env.ALMA_HEADLESS === '1' ? process.env.ALMA_TOOL_APPROVAL || 'auto' : null;
    if (headlessPolicy !== null && headlessPolicy !== 'ask') {
        const approved = headlessPolicy !== 'deny';
        return {
            requestId: createRequestId(),
            approved,
            reason: approved ? 'approved' : 'rejected',
            action: approved ? 'allow_once' : 'deny',
        };
    }

    if (
        shouldSkipApprovalGlobally() ||
        shouldSkipApprovalForSubagent(input) ||
        shouldSkipApprovalForChannelSource(input) ||
        shouldSkipApprovalForThread(input.threadId) ||
        shouldSkipApprovalForCronThread(input.threadId) ||
        shouldSkipApprovalForTrustedWorkspace(input.threadId)
    ) {
        return {
            requestId: createRequestId(),
            approved: true,
            reason: 'approved',
            action: 'allow_once',
        };
    }

    const allowPolicyKeys = buildAlwaysAllowPolicyKeys(input);
    if (hasGrant(input, allowPolicyKeys)) {
        return {
            requestId: createRequestId(),
            approved: true,
            reason: 'approved',
            action: 'allow_always',
        };
    }
    return null;
}

export async function requestToolApproval(input: ToolApprovalRequestInput): Promise<ToolApprovalDecision> {
    // The thread's turn clocks stop while the card waits (user-wait.ts).
    const endWait = beginUserWait(input.threadId);
    try {
        return await askForToolApproval(input);
    } finally {
        endWait();
    }
}

async function askForToolApproval(input: ToolApprovalRequestInput): Promise<ToolApprovalDecision> {
    if (goServer) return requestFromGo(input);
    ensureToolApprovalHandler();

    const decided = approvalWithoutAsking(input);
    if (decided) return decided;
    const allowPolicyKeys = buildAlwaysAllowPolicyKeys(input);

    if (input.abortSignal?.aborted) {
        return {
            requestId: createRequestId(),
            approved: false,
            reason: 'aborted',
            action: 'deny',
        };
    }

    const requestId = createRequestId();
    const timeoutMs = normalizeTimeoutMs(input.timeoutMs);

    const request: ToolApprovalDialogRequest = {
        requestId,
        source: input.source,
        title: input.title,
        message: input.message,
        confirmLabel: input.confirmLabel,
        cancelLabel: input.cancelLabel,
        type: input.type ?? 'warning',
        threadId: input.threadId,
        metadata: input.metadata,
    };

    return new Promise<ToolApprovalDecision>(resolve => {
        const timeoutHandle = setTimeout(() => {
            console.warn(`[ToolApproval] Request ${requestId} (${input.source}) timed out after ${timeoutMs}ms — auto-denying.`);
            finalizeRequest(requestId, {
                approved: false,
                reason: 'timeout',
                action: 'deny',
            });
        }, timeoutMs);

        let abortCleanup: (() => void) | null = null;
        if (input.abortSignal) {
            const signal = input.abortSignal;
            const onAbort = () => {
                finalizeRequest(requestId, {
                    approved: false,
                    reason: 'aborted',
                    action: 'deny',
                });
            };
            signal.addEventListener('abort', onAbort, { once: true });
            abortCleanup = () => signal.removeEventListener('abort', onAbort);
        }

        activeRequests.set(requestId, {
            request,
            resolve,
            timeoutHandle,
            allowPolicyKeys,
            abortCleanup,
        });
        // Register before delivery: a fast IPC/E2E response must not be lost.
        if (input.abortSignal?.aborted) {
            finalizeRequest(requestId, { approved: false, reason: 'aborted', action: 'deny' });
        } else if (!sendApprovalRequestToWindows(request)) {
            finalizeRequest(requestId, { approved: false, reason: 'no-window', action: 'deny' });
        }
    });
}
