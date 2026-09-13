import { useEffect, useMemo, useState } from 'react';

export interface PendingToolApproval {
    requestId: string;
    source: 'bash' | 'acp' | 'ptc';
    title: string;
    message: string;
    confirmLabel?: string;
    cancelLabel?: string;
    type?: 'info' | 'warning' | 'danger';
    threadId?: string;
    metadata?: Record<string, unknown>;
    createdAt: number;
}

interface ToolApprovalResolution {
    requestId: string;
    approved: boolean;
    reason: 'approved' | 'rejected' | 'timeout' | 'no-window' | 'aborted';
    action?: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
    denyReason?: string;
}

export interface ResolvedToolApproval {
    requestId: string;
    threadId?: string;
    toolCallId: string;
    action: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
    reason?: string;
    decidedAt: number;
}

const pendingByRequestId = new Map<string, PendingToolApproval>();
const resolvedByToolCallKey = new Map<string, ResolvedToolApproval>();
const listeners = new Set<() => void>();
let initialized = false;

function notifyListeners(): void {
    for (const listener of listeners) {
        listener();
    }
}

function getSnapshot(): PendingToolApproval[] {
    return Array.from(pendingByRequestId.values()).sort((a, b) => a.createdAt - b.createdAt);
}

function getResolvedSnapshot(): ResolvedToolApproval[] {
    return Array.from(resolvedByToolCallKey.values()).sort((a, b) => a.decidedAt - b.decidedAt);
}

function getToolCallIdFromMetadata(metadata?: Record<string, unknown>): string | undefined {
    const toolCallId = metadata?.toolCallId;
    return typeof toolCallId === 'string' && toolCallId.trim() ? toolCallId : undefined;
}

function getToolApprovalAction(resolution: ToolApprovalResolution): ResolvedToolApproval['action'] {
    if (resolution.action) {
        return resolution.action;
    }
    return resolution.approved ? 'allow_once' : 'deny';
}

function getResolvedToolCallKey(threadId: string | undefined, toolCallId: string): string {
    return `${threadId || '__global__'}::${toolCallId}`;
}

function ensureInitialized(): void {
    if (initialized || typeof window === 'undefined') {
        return;
    }
    if (!window.toolApprovalDialog) {
        return;
    }
    initialized = true;

    window.toolApprovalDialog.onShow(request => {
        pendingByRequestId.set(request.requestId, {
            ...request,
            createdAt: Date.now(),
        });
        notifyListeners();
    });

    // The connected window can miss decisions while offline. Replace pending
    // cards from the host's complete reconnect snapshot without inventing decisions.
    window.toolApprovalDialog.onPending?.(requests => {
        pendingByRequestId.clear();
        for (const request of requests) pendingByRequestId.set(request.requestId, { ...request, createdAt: Date.now() });
        notifyListeners();
    });

    // Pull-sync any approvals that were requested before this window loaded
    // (fresh launch or reload) — main keeps them pending; without this they
    // would wait invisibly until their timeout auto-denies them.
    window.toolApprovalDialog
        .getPending?.()
        .then(pending => {
            if (!Array.isArray(pending) || pending.length === 0) return;
            let added = false;
            for (const request of pending) {
                if (!request?.requestId || pendingByRequestId.has(request.requestId)) continue;
                pendingByRequestId.set(request.requestId, {
                    ...request,
                    createdAt: Date.now(),
                });
                added = true;
            }
            if (added) notifyListeners();
        })
        .catch(() => {
            // best effort — live onShow events still cover the common path
        });

    window.toolApprovalDialog.onResolved((resolution: ToolApprovalResolution) => {
        const pendingRequest = pendingByRequestId.get(resolution.requestId);
        pendingByRequestId.delete(resolution.requestId);

        const toolCallId = pendingRequest ? getToolCallIdFromMetadata(pendingRequest.metadata) : undefined;
        if (pendingRequest && toolCallId) {
            const key = getResolvedToolCallKey(pendingRequest.threadId, toolCallId);
            resolvedByToolCallKey.set(key, {
                requestId: resolution.requestId,
                threadId: pendingRequest.threadId,
                toolCallId,
                action: getToolApprovalAction(resolution),
                reason: resolution.denyReason,
                decidedAt: Date.now(),
            });
        }

        notifyListeners();
    });
}

function subscribe(listener: () => void): () => void {
    ensureInitialized();
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
}

export function usePendingToolApprovals(): PendingToolApproval[] {
    const [snapshot, setSnapshot] = useState<PendingToolApproval[]>(() => getSnapshot());

    useEffect(() => {
        setSnapshot(getSnapshot());
        return subscribe(() => {
            setSnapshot(getSnapshot());
        });
    }, []);

    return snapshot;
}

export function usePendingToolApprovalsByThread(): Map<string, PendingToolApproval[]> {
    const approvals = usePendingToolApprovals();
    return useMemo(() => {
        const map = new Map<string, PendingToolApproval[]>();
        for (const approval of approvals) {
            if (!approval.threadId) continue;
            const list = map.get(approval.threadId) ?? [];
            list.push(approval);
            map.set(approval.threadId, list);
        }
        return map;
    }, [approvals]);
}

export function useResolvedToolApprovals(): ResolvedToolApproval[] {
    const [snapshot, setSnapshot] = useState<ResolvedToolApproval[]>(() => getResolvedSnapshot());

    useEffect(() => {
        setSnapshot(getResolvedSnapshot());
        return subscribe(() => {
            setSnapshot(getResolvedSnapshot());
        });
    }, []);

    return snapshot;
}

export function useResolvedToolApprovalsByThread(): Map<string, ResolvedToolApproval[]> {
    const approvals = useResolvedToolApprovals();
    return useMemo(() => {
        const map = new Map<string, ResolvedToolApproval[]>();
        for (const approval of approvals) {
            if (!approval.threadId) continue;
            const list = map.get(approval.threadId) ?? [];
            list.push(approval);
            map.set(approval.threadId, list);
        }
        return map;
    }, [approvals]);
}
