import { BrowserWindow, ipcMain } from 'electron';
import { channelMappingService } from './channels/channel-mapping';
import { databaseService } from './database-sqlite';

export type ToolApprovalSource = 'bash' | 'acp' | 'ptc';
export type ToolApprovalDecisionReason = 'approved' | 'rejected' | 'timeout' | 'no-window';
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

interface QueuedRequest {
    input: ToolApprovalRequestInput;
    resolve: (decision: ToolApprovalDecision) => void;
}

interface ActiveRequest {
    request: ToolApprovalDialogRequest;
    resolve: (decision: ToolApprovalDecision) => void;
    timeoutHandle: ReturnType<typeof setTimeout> | null;
    allowPolicyKeys: string[];
}

const MAX_APPROVAL_TIMEOUT_MS = 120_000;

const queue: QueuedRequest[] = [];
const pendingResponses = new Map<string, (response: ToolApprovalDialogResponse) => void>();
const alwaysAllowPolicyKeys = new Set<string>();
let activeRequest: ActiveRequest | null = null;
let approvalHandlerRegistered = false;

function normalizeTimeoutMs(timeoutMs?: number): number | null {
    if (typeof timeoutMs !== 'number' || !Number.isFinite(timeoutMs)) {
        return null;
    }
    if (timeoutMs <= 0) {
        return null;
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

function buildAlwaysAllowPolicyKeys(input: ToolApprovalRequestInput): string[] {
    const threadScope = input.threadId ? `thread:${input.threadId}` : 'thread:global';
    const keys: string[] = [];

    if (input.source === 'bash') {
        const command = typeof input.metadata?.command === 'string' ? input.metadata.command.trim() : '';
        if (command) {
            keys.push(`${input.source}:${threadScope}:command:${command}`);
        }
        // "Always Allow" should apply to subsequent bash requests in this thread.
        keys.push(`${input.source}:${threadScope}:all`);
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

    return keys;
}

function shouldSkipApprovalForSubagent(input: ToolApprovalRequestInput): boolean {
    return input.metadata?.isSubagent === true;
}

function shouldSkipApprovalForChannelSource(input: ToolApprovalRequestInput): boolean {
    const source = typeof input.metadata?.source === 'string' ? input.metadata.source.toLowerCase().trim() : '';
    if (!source) {
        return false;
    }
    return source.startsWith('telegram') || source === 'discord' || source === 'feishu' || source === 'lark' || source === 'cron' || source === 'heartbeat';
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
        const resolveResponse = pendingResponses.get(requestId);
        if (!resolveResponse) {
            return { ok: false };
        }
        pendingResponses.delete(requestId);
        resolveResponse(normalizeDialogResponse(response));
        return { ok: true };
    });
}

function finalizeActiveRequest(requestId: string, outcome: Omit<ToolApprovalDecision, 'requestId'>): void {
    if (!activeRequest || activeRequest.request.requestId !== requestId) {
        return;
    }

    if (activeRequest.timeoutHandle) {
        clearTimeout(activeRequest.timeoutHandle);
    }
    pendingResponses.delete(requestId);

    const resolve = activeRequest.resolve;
    activeRequest = null;

    const decision: ToolApprovalDecision = {
        requestId,
        ...outcome,
    };
    resolve(decision);
    broadcastApprovalResolution(decision);

    setImmediate(processQueue);
}

function broadcastApprovalResolution(decision: ToolApprovalDecision): void {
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
    if (allWindows.length === 0) {
        return false;
    }

    let sent = false;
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

function processQueue(): void {
    if (activeRequest || queue.length === 0) {
        return;
    }

    const queued = queue.shift();
    if (!queued) return;

    const requestId = createRequestId();
    const timeoutMs = normalizeTimeoutMs(queued.input.timeoutMs);

    const request: ToolApprovalDialogRequest = {
        requestId,
        source: queued.input.source,
        title: queued.input.title,
        message: queued.input.message,
        confirmLabel: queued.input.confirmLabel,
        cancelLabel: queued.input.cancelLabel,
        type: queued.input.type ?? 'warning',
        threadId: queued.input.threadId,
        metadata: queued.input.metadata,
    };

    const delivered = sendApprovalRequestToWindows(request);
    if (!delivered) {
        queued.resolve({
            requestId,
            approved: false,
            reason: 'no-window',
            action: 'deny',
        });
        setImmediate(processQueue);
        return;
    }

    const timeoutHandle =
        timeoutMs !== null
            ? setTimeout(() => {
                  finalizeActiveRequest(requestId, {
                      approved: false,
                      reason: 'timeout',
                      action: 'deny',
                  });
              }, timeoutMs)
            : null;

    const allowPolicyKeys = buildAlwaysAllowPolicyKeys(queued.input);

    activeRequest = {
        request,
        resolve: queued.resolve,
        timeoutHandle,
        allowPolicyKeys,
    };

    pendingResponses.set(requestId, response => {
        const action = response.action;
        const approved = action === 'allow_once' || action === 'allow_always';
        const denyReason = action === 'deny_with_reason' ? sanitizeReasonText(response.reason) : undefined;

        if (action === 'allow_always') {
            for (const key of activeRequest?.allowPolicyKeys || []) {
                alwaysAllowPolicyKeys.add(key);
            }
        }

        finalizeActiveRequest(requestId, {
            approved,
            reason: approved ? 'approved' : 'rejected',
            action,
            denyReason,
        });
    });
}

function shouldSkipApprovalGlobally(): boolean {
    try {
        const settingsRow = databaseService.getSettings();
        if (!settingsRow) return false;
        const settings = JSON.parse(settingsRow.settingsData);
        return settings?.security?.autoApproveToolRequests === true;
    } catch {
        return false;
    }
}

export async function requestToolApproval(input: ToolApprovalRequestInput): Promise<ToolApprovalDecision> {
    // In headless mode, use ALMA_TOOL_APPROVAL env var to auto-decide
    if (process.env.ALMA_HEADLESS === '1') {
        const policy = process.env.ALMA_TOOL_APPROVAL || 'auto';
        const approved = policy !== 'deny';
        return {
            requestId: createRequestId(),
            approved,
            reason: approved ? 'approved' : 'rejected',
            action: approved ? 'allow_once' : 'deny',
        };
    }

    ensureToolApprovalHandler();

    if (shouldSkipApprovalGlobally()) {
        return {
            requestId: createRequestId(),
            approved: true,
            reason: 'approved',
            action: 'allow_once',
        };
    }

    if (shouldSkipApprovalForSubagent(input)) {
        return {
            requestId: createRequestId(),
            approved: true,
            reason: 'approved',
            action: 'allow_once',
        };
    }

    if (shouldSkipApprovalForChannelSource(input)) {
        return {
            requestId: createRequestId(),
            approved: true,
            reason: 'approved',
            action: 'allow_once',
        };
    }

    if (shouldSkipApprovalForThread(input.threadId)) {
        return {
            requestId: createRequestId(),
            approved: true,
            reason: 'approved',
            action: 'allow_once',
        };
    }

    if (shouldSkipApprovalForCronThread(input.threadId)) {
        return {
            requestId: createRequestId(),
            approved: true,
            reason: 'approved',
            action: 'allow_once',
        };
    }

    const allowPolicyKeys = buildAlwaysAllowPolicyKeys(input);
    if (allowPolicyKeys.some(key => alwaysAllowPolicyKeys.has(key))) {
        return {
            requestId: createRequestId(),
            approved: true,
            reason: 'approved',
            action: 'allow_always',
        };
    }

    return new Promise(resolve => {
        queue.push({ input, resolve });
        processQueue();
    });
}
