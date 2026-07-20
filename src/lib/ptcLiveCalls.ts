import { useSyncExternalStore } from 'react';
import type { PtcInnerCall } from '@/components/ai-elements/tool';

// Live store for tool calls made inside a run_script sandbox. The backend emits
// `ptc_inner_call` WS events (start + finish) keyed by the run_script tool part's
// toolCallId; this store accumulates them so the run_script card can show inner
// calls AS THEY HAPPEN, before the run finishes. Once the run completes, the
// persisted result.toolCalls becomes the source of truth.

type Listener = () => void;

const callsByParent = new Map<string, PtcInnerCall[]>();
const listeners = new Set<Listener>();
const EMPTY: PtcInnerCall[] = [];
const MAX_LIVE_PARENTS = 64;

function notify() {
    for (const l of listeners) l();
}

export const ptcLiveCalls = {
    /** Upsert a call by its id (so a 'running' event is replaced by its 'completed' one). */
    push(parentToolCallId: string, call: PtcInnerCall) {
        if (!parentToolCallId || !call?.id) return;
        const list = callsByParent.get(parentToolCallId) ?? [];
        const idx = list.findIndex(c => c.id === call.id);
        const next = idx >= 0 ? list.map((c, i) => (i === idx ? { ...c, ...call } : c)) : [...list, call];
        callsByParent.delete(parentToolCallId);
        callsByParent.set(parentToolCallId, next);
        while (callsByParent.size > MAX_LIVE_PARENTS) {
            const oldest = callsByParent.keys().next().value;
            if (oldest === undefined) break;
            callsByParent.delete(oldest);
        }
        notify();
    },
    get(parentToolCallId: string): PtcInnerCall[] {
        return callsByParent.get(parentToolCallId) ?? EMPTY;
    },
    clear(parentToolCallId: string) {
        if (callsByParent.delete(parentToolCallId)) notify();
    },
};

export function usePtcLiveCalls(parentToolCallId: string | undefined): PtcInnerCall[] {
    return useSyncExternalStore(
        cb => {
            listeners.add(cb);
            return () => {
                listeners.delete(cb);
            };
        },
        () => (parentToolCallId ? ptcLiveCalls.get(parentToolCallId) : EMPTY)
    );
}
