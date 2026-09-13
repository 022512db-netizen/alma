import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';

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
    if (window.userQuestionDialog.onPending) {
        window.userQuestionDialog.onPending(requests => {
            pendingByRequestId.clear();
            for (const request of requests) pendingByRequestId.set(request.requestId, { ...request, createdAt: Date.now() });
            notifyListeners();
        });
    }
    // Native windows also need a pull-sync after reload. Live resolutions
    // received while pulling must win over the older pending snapshot.
    const settledDuringPull = new Set<string>();
    const unsubscribe = window.userQuestionDialog.onResolved(resolution => {
        settledDuringPull.add(resolution.requestId);
    });
    const pull = window.userQuestionDialog.getPending?.();
    if (pull)
        void pull
            .then(requests => {
                for (const request of requests) {
                    if (!settledDuringPull.has(request.requestId)) pendingByRequestId.set(request.requestId, { ...request, createdAt: Date.now() });
                }
                notifyListeners();
            })
            .catch(error => console.error('[UserQuestion] Pending synchronization failed:', error))
            .finally(unsubscribe);
    else unsubscribe();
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

// ============================================================================
// Resolved-question store
//
// Once the interactive card is answered it is removed from `pendingByRequestId`
// and vanishes. To let the user see (and scroll back to) what they submitted, we
// record the resolution here — keyed by the originating tool-call id — so the
// thread's `ask_user_question` tool block can render a read-only answer summary
// anchored where the question was asked.
// ============================================================================

export type ResolvedUserQuestionAction = 'accept' | 'decline' | 'cancel';

export interface ResolvedUserQuestionAnswer {
    selected: string[];
    custom?: string;
}

export interface ResolvedUserQuestion {
    requestId: string;
    /** Tool-call id this question belongs to (ACP `metadata.toolCallId` / native tool option). */
    toolCallId?: string;
    threadId?: string;
    source: 'claude' | 'codex';
    action: ResolvedUserQuestionAction;
    questions: UserQuestionItem[];
    /** Index-aligned with `questions`. */
    answers: ResolvedUserQuestionAnswer[];
    resolvedAt: number;
}

const resolvedByToolCallId = new Map<string, ResolvedUserQuestion>();
const resolvedByRequestId = new Map<string, ResolvedUserQuestion>();
const resolvedListeners = new Set<() => void>();

function notifyResolvedListeners(): void {
    for (const listener of resolvedListeners) listener();
}

/** Record an answered/dismissed question so the thread can surface the user's choice. */
export function recordResolvedUserQuestion(record: ResolvedUserQuestion): void {
    resolvedByRequestId.set(record.requestId, record);
    if (record.toolCallId) resolvedByToolCallId.set(record.toolCallId, record);
    notifyResolvedListeners();
}

function subscribeResolved(listener: () => void): () => void {
    resolvedListeners.add(listener);
    return () => {
        resolvedListeners.delete(listener);
    };
}

/** Look up the recorded answer for a tool-call id (stable ref while unchanged). */
export function useResolvedUserQuestion(toolCallId?: string): ResolvedUserQuestion | undefined {
    return useSyncExternalStore(subscribeResolved, () => (toolCallId ? resolvedByToolCallId.get(toolCallId) : undefined));
}

/** Resolve locally only after an actual host acknowledgement. */
export async function respondToUserQuestion(
    requestId: string,
    response: { action: 'accept' | 'decline' | 'cancel'; answers?: { selected: string[]; custom?: string }[] }
): Promise<void> {
    if (!window.userQuestionDialog) throw new Error('Question response bridge unavailable');
    const receipt = await window.userQuestionDialog.respond(requestId, response);
    if (!receipt?.ok) throw new Error('Question is no longer pending or the host rejected the response');
}
