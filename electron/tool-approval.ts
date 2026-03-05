import { BrowserWindow, ipcMain } from 'electron';

export type ToolApprovalSource = 'bash' | 'acp';
export type ToolApprovalDecisionReason = 'approved' | 'rejected' | 'timeout' | 'no-window';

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

export interface ToolApprovalDecision {
    requestId: string;
    approved: boolean;
    reason: ToolApprovalDecisionReason;
}

interface QueuedRequest {
    input: ToolApprovalRequestInput;
    resolve: (decision: ToolApprovalDecision) => void;
}

interface ActiveRequest {
    request: ToolApprovalDialogRequest;
    resolve: (decision: ToolApprovalDecision) => void;
    timeoutHandle: ReturnType<typeof setTimeout>;
}

const DEFAULT_APPROVAL_TIMEOUT_MS = 20_000;
const MAX_APPROVAL_TIMEOUT_MS = 120_000;

const queue: QueuedRequest[] = [];
const pendingResponses = new Map<string, (approved: boolean) => void>();
let activeRequest: ActiveRequest | null = null;
let approvalHandlerRegistered = false;

function clampTimeoutMs(timeoutMs?: number): number {
    if (typeof timeoutMs !== 'number' || !Number.isFinite(timeoutMs)) {
        return DEFAULT_APPROVAL_TIMEOUT_MS;
    }
    if (timeoutMs <= 0) {
        return DEFAULT_APPROVAL_TIMEOUT_MS;
    }
    return Math.min(timeoutMs, MAX_APPROVAL_TIMEOUT_MS);
}

function createRequestId(): string {
    return `tool-approval-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}

function ensureToolApprovalHandler(): void {
    if (approvalHandlerRegistered) return;
    approvalHandlerRegistered = true;

    if (typeof ipcMain?.handle !== 'function') {
        return;
    }

    ipcMain.handle('tool-approval-dialog-respond', (_event, requestId: string, approved: boolean) => {
        const resolveResponse = pendingResponses.get(requestId);
        if (!resolveResponse) {
            return { ok: false };
        }
        pendingResponses.delete(requestId);
        resolveResponse(Boolean(approved));
        return { ok: true };
    });
}

function finalizeActiveRequest(requestId: string, approved: boolean, reason: ToolApprovalDecisionReason): void {
    if (!activeRequest || activeRequest.request.requestId !== requestId) {
        return;
    }

    clearTimeout(activeRequest.timeoutHandle);
    pendingResponses.delete(requestId);

    const resolve = activeRequest.resolve;
    activeRequest = null;

    const decision: ToolApprovalDecision = {
        requestId,
        approved,
        reason,
    };
    resolve(decision);
    broadcastApprovalResolution(decision);

    setImmediate(processQueue);
}

function getPreferredWindow(): BrowserWindow | null {
    const allWindows = BrowserWindow.getAllWindows().filter(window => !window.isDestroyed());
    if (allWindows.length === 0) {
        return null;
    }

    const focusedWindow = allWindows.find(window => window.isFocused());
    if (focusedWindow) {
        return focusedWindow;
    }

    const visibleWindow = allWindows.find(window => window.isVisible());
    if (visibleWindow) {
        return visibleWindow;
    }

    return allWindows[0] || null;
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
    const targetWindow = getPreferredWindow();
    if (!targetWindow) {
        return false;
    }

    try {
        targetWindow.webContents.send('tool-approval-dialog-show', request);
        return true;
    } catch (error) {
        console.warn('[ToolApproval] Failed to send request to window:', error);
        return false;
    }
}

function processQueue(): void {
    if (activeRequest || queue.length === 0) {
        return;
    }

    const queued = queue.shift();
    if (!queued) return;

    const requestId = createRequestId();
    const timeoutMs = clampTimeoutMs(queued.input.timeoutMs);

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
        });
        setImmediate(processQueue);
        return;
    }

    const timeoutHandle = setTimeout(() => {
        finalizeActiveRequest(requestId, false, 'timeout');
    }, timeoutMs);

    activeRequest = {
        request,
        resolve: queued.resolve,
        timeoutHandle,
    };

    pendingResponses.set(requestId, approved => {
        finalizeActiveRequest(requestId, approved, approved ? 'approved' : 'rejected');
    });
}

export async function requestToolApproval(input: ToolApprovalRequestInput): Promise<ToolApprovalDecision> {
    ensureToolApprovalHandler();

    return new Promise(resolve => {
        queue.push({ input, resolve });
        processQueue();
    });
}
