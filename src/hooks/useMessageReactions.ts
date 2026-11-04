// State for emoji reactions on one chat message (see MessageReactions.tsx).
//
// Optimistic state lives HERE, as a per-card overlay over
// message.metadata.reactions — never in ChatLayout's currentThread (see the
// thread-state rules in CLAUDE.md). The server echoes the row back as
// message_updated, which flows through the normal path; once the prop agrees
// with an op, that op leaves the overlay.

import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react';
import { toast } from 'sonner';
import type { MessageReaction } from 'electron/database-schema';
import { applyReactionOp, normalizeReactions, type ReactionOp } from '@/lib/messageReactions';
import { chatApiClient } from '@/services';
import { useI18n } from './useI18n';

export const QUICK_REACTIONS = ['👍', '❤️', '😂', '🎉', '🔥', '👀'] as const;

/** Drop an overlay op this long after it was sent even if no echo arrived. */
const PENDING_TTL_MS = 10_000;

type PendingOp = { op: ReactionOp; at: number };

export function useMessageReactions(messageId: string, stored: unknown) {
    const { t } = useI18n();
    const serverList = useMemo(() => normalizeReactions(stored), [stored]);
    const [pending, setPending] = useState<Map<string, PendingOp>>(() => new Map());
    // One request at a time per message: a fast add→remove must reach the
    // server in that order.
    const queueRef = useRef<Promise<unknown>>(Promise.resolve());

    // Retire ops the server state already reflects.
    useEffect(() => {
        setPending(prev => {
            if (prev.size === 0) return prev;
            let changed = false;
            const next = new Map(prev);
            for (const [emoji, { op }] of prev) {
                const has = serverList.some(r => r.emoji === emoji);
                if ((op === 'add') === has) {
                    next.delete(emoji);
                    changed = true;
                }
            }
            return changed ? next : prev;
        });
    }, [serverList]);

    const reactions: MessageReaction[] = useMemo(() => {
        let list = serverList;
        for (const [emoji, { op }] of pending) list = applyReactionOp(list, emoji, op) ?? list;
        return list;
    }, [serverList, pending]);

    const retire = useCallback((emoji: string, at: number) => {
        setPending(prev => {
            if (prev.get(emoji)?.at !== at) return prev; // superseded by a newer tap
            const next = new Map(prev);
            next.delete(emoji);
            return next;
        });
    }, []);

    const toggle = useCallback(
        (emoji: string) => {
            const op: ReactionOp = reactions.some(r => r.emoji === emoji) ? 'remove' : 'add';
            if (op === 'add' && applyReactionOp(reactions, emoji, 'add') === null) return; // at the cap
            const at = Date.now();
            setPending(prev => new Map(prev).set(emoji, { op, at }));
            queueRef.current = queueRef.current
                .catch(() => {})
                .then(() => chatApiClient.setMessageReaction(messageId, emoji, op))
                .then(
                    () => setTimeout(() => retire(emoji, at), PENDING_TTL_MS),
                    error => {
                        console.error('[reactions] failed to save', error);
                        retire(emoji, at);
                        toast.error(t('chat.messageMenu.reactionFailed'));
                    }
                );
        },
        [messageId, reactions, retire, t]
    );

    return { reactions, toggle };
}

/**
 * Long press on touch opens the picker. Mouse and pen are left alone (they
 * have the hover toolbar and the native context menu); any movement cancels
 * so scrolling never triggers it.
 */
export function useTouchLongPress(onLongPress: () => void, enabled: boolean, delayMs = 450) {
    const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
    const start = useRef<{ x: number; y: number } | null>(null);
    const cancel = useCallback(() => {
        if (timer.current) clearTimeout(timer.current);
        timer.current = null;
        start.current = null;
    }, []);
    useEffect(() => cancel, [cancel]);
    return useMemo(
        () =>
            enabled
                ? {
                      onPointerDown: (e: ReactPointerEvent) => {
                          if (e.pointerType !== 'touch') return;
                          cancel();
                          start.current = { x: e.clientX, y: e.clientY };
                          timer.current = setTimeout(() => {
                              timer.current = null;
                              onLongPress();
                          }, delayMs);
                      },
                      onPointerMove: (e: ReactPointerEvent) => {
                          const s = start.current;
                          if (s && Math.hypot(e.clientX - s.x, e.clientY - s.y) > 8) cancel();
                      },
                      onPointerUp: cancel,
                      onPointerCancel: cancel,
                  }
                : {},
        [enabled, cancel, onLongPress, delayMs]
    );
}
