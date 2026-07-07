import { useEffect, useMemo, useState } from 'react';

export interface UserQuestionOption {
    label: string;
    description?: string;
    preview?: string;
}

export interface UserQuestionItem {
    header: string;
    question: string;
    multiSelect: boolean;
    allowCustomAnswer: boolean;
    isSecret?: boolean;
    options: UserQuestionOption[];
}

export interface PendingUserQuestion {
    requestId: string;
    source: 'claude' | 'codex';
    questions: UserQuestionItem[];
    threadId?: string;
    metadata?: Record<string, unknown>;
    createdAt: number;
}

const pendingByRequestId = new Map<string, PendingUserQuestion>();
const listeners = new Set<() => void>();
let initialized = false;

function notifyListeners(): void {
    for (const listener of listeners) listener();
}

function getSnapshot(): PendingUserQuestion[] {
    return Array.from(pendingByRequestId.values()).sort((a, b) => a.createdAt - b.createdAt);
}

function ensureInitialized(): void {
    if (initialized || typeof window === 'undefined' || !window.userQuestionDialog) return;
    initialized = true;

    window.userQuestionDialog.onShow(request => {
        pendingByRequestId.set(request.requestId, { ...request, createdAt: Date.now() });
        notifyListeners();
    });

    window.userQuestionDialog.onResolved(resolution => {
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

export function usePendingUserQuestions(): PendingUserQuestion[] {
    const [snapshot, setSnapshot] = useState<PendingUserQuestion[]>(() => getSnapshot());

    useEffect(() => {
        setSnapshot(getSnapshot());
        return subscribe(() => setSnapshot(getSnapshot()));
    }, []);

    return snapshot;
}

export function usePendingUserQuestionsByThread(): Map<string, PendingUserQuestion[]> {
    const questions = usePendingUserQuestions();
    return useMemo(() => {
        const map = new Map<string, PendingUserQuestion[]>();
        for (const question of questions) {
            if (!question.threadId) continue;
            const list = map.get(question.threadId) ?? [];
            list.push(question);
            map.set(question.threadId, list);
        }
        return map;
    }, [questions]);
}

/** Respond to a pending question. Safe no-op if the bridge is unavailable. */
export async function respondToUserQuestion(
    requestId: string,
    response: { action: 'accept' | 'decline' | 'cancel'; answers?: { selected: string[]; custom?: string }[] }
): Promise<void> {
    try {
        await window.userQuestionDialog?.respond(requestId, response);
    } catch (error) {
        console.error('[usePendingUserQuestions] Failed to respond:', error);
    }
}
