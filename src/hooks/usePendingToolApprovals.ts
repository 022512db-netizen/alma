import { useEffect, useMemo, useState } from 'react';

export interface PendingToolApproval {
    requestId: string;
    source: 'bash' | 'acp';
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
    reason: 'approved' | 'rejected' | 'timeout' | 'no-window';
    action?: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
    denyReason?: string;
}

const pendingByRequestId = new Map<string, PendingToolApproval>();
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

    window.toolApprovalDialog.onResolved((resolution: ToolApprovalResolution) => {
        if (pendingByRequestId.delete(resolution.requestId)) {
            notifyListeners();
        }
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
