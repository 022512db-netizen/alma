/**
 * Telegram-style replies: the right-click menu on a message ("Reply" / "Copy")
 * and the flash that marks a quote's original after a jump. The quote and
 * composer strip themselves are in MessageReply.tsx.
 */

import { useCallback, useEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react';
import { createPortal } from 'react-dom';
import { useSetAtom } from 'jotai';
import { Copy, Reply } from 'lucide-react';
import { toast } from 'sonner';

import { useI18n } from '@/hooks';
import { buildReplyTo } from '@/lib/messageReply';
import { pendingReplyAtom } from '@/atoms/messageReply';

const MENU_WIDTH = 180;
const MENU_HEIGHT = 84;
const EDGE = 12;

/** Where a right-click should keep the platform's own menu (copy a selection, open a link, edit text). */
function wantsNativeMenu(event: ReactMouseEvent<HTMLElement>): boolean {
    const target = event.target as HTMLElement | null;
    if (target?.closest('a[href], input, textarea, select, [contenteditable="true"], video, audio, iframe, webview')) return true;
    const selection = typeof window !== 'undefined' ? window.getSelection() : null;
    return !!selection && !selection.isCollapsed && selection.toString().trim().length > 0;
}

/**
 * Right-click menu for one message. Returns the handler for the message's root
 * element and the menu portal to render next to it.
 */
export function useMessageReplyMenu({
    threadId,
    messageId,
    role,
    text,
    disabled,
}: {
    threadId: string;
    messageId: string;
    role: string;
    text: string;
    disabled?: boolean;
}) {
    const { t } = useI18n();
    const setPendingReplies = useSetAtom(pendingReplyAtom);
    const [position, setPosition] = useState<{ left: number; top: number; up: boolean } | null>(null);
    const menuRef = useRef<HTMLDivElement | null>(null);
    const close = useCallback(() => setPosition(null), []);

    const onContextMenu = useCallback(
        (event: ReactMouseEvent<HTMLElement>) => {
            if (disabled || event.defaultPrevented || wantsNativeMenu(event)) return;
            if (!buildReplyTo({ id: messageId, threadId, role, text })) return;
            event.preventDefault();
            event.stopPropagation();
            const left = Math.max(EDGE, Math.min(event.clientX, window.innerWidth - MENU_WIDTH - EDGE));
            const below = event.clientY + 6;
            const up = below + MENU_HEIGHT + EDGE > window.innerHeight;
            setPosition({ left, top: up ? Math.max(EDGE, event.clientY - MENU_HEIGHT - 6) : below, up });
        },
        [disabled, messageId, threadId, role, text]
    );

    useEffect(() => {
        if (!position) return;
        const onDown = (e: MouseEvent) => {
            if (menuRef.current && !menuRef.current.contains(e.target as Node)) close();
        };
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') close();
        };
        document.addEventListener('mousedown', onDown);
        window.addEventListener('keydown', onKey);
        window.addEventListener('scroll', close, true);
        window.addEventListener('resize', close);
        menuRef.current?.querySelector<HTMLButtonElement>('button')?.focus();
        return () => {
            document.removeEventListener('mousedown', onDown);
            window.removeEventListener('keydown', onKey);
            window.removeEventListener('scroll', close, true);
            window.removeEventListener('resize', close);
        };
    }, [position, close]);

    const reply = useCallback(() => {
        close();
        const replyTo = buildReplyTo({ id: messageId, threadId, role, text });
        if (replyTo) setPendingReplies(prev => ({ ...prev, [threadId]: replyTo }));
    }, [close, messageId, threadId, role, text, setPendingReplies]);

    const copy = useCallback(() => {
        close();
        navigator.clipboard.writeText(text).then(
            () => toast.success(t('common.copied')),
            () => toast.error(t('chat.reply.copyFailed'))
        );
    }, [close, text, t]);

    const menu =
        position && typeof document !== 'undefined'
            ? createPortal(
                  <div
                      ref={menuRef}
                      role="menu"
                      style={{ top: position.top, left: position.left, minWidth: MENU_WIDTH }}
                      data-direction={position.up ? 'up' : 'down'}
                      className="message-menu fixed z-[2050] overflow-hidden select-none rounded-xl border bg-popover/95 p-1 supports-[backdrop-filter]:backdrop-blur-xl shadow-md text-ui-sm text-popover-foreground"
                      onClick={e => e.stopPropagation()}
                      onContextMenu={e => e.preventDefault()}
                  >
                      <button
                          type="button"
                          role="menuitem"
                          className="mb-0.5 flex h-9 w-full items-center gap-2 rounded-md px-3 text-left outline-none transition-colors hover:bg-muted/50 focus-visible:bg-muted/50"
                          onClick={reply}
                      >
                          <Reply className="h-3.5 w-3.5 flex-shrink-0" />
                          <span className="flex-1 text-left">{t('chat.reply.action')}</span>
                      </button>
                      {text.trim() && (
                          <button
                              type="button"
                              role="menuitem"
                              className="flex h-9 w-full items-center gap-2 rounded-md px-3 text-left outline-none transition-colors hover:bg-muted/50 focus-visible:bg-muted/50"
                              onClick={copy}
                          >
                              <Copy className="h-3.5 w-3.5 flex-shrink-0" />
                              <span className="flex-1 text-left">{t('common.copy')}</span>
                          </button>
                      )}
                  </div>,
                  document.body
              )
            : null;

    return { onContextMenu, menu };
}

/**
 * Flash a listed message's row once the virtualized list has mounted it near
 * the viewport. View-only: a class on the row element, removed after the
 * animation; gives up quietly if the row never appears.
 */
export function flashMessageRow(messageId: string, deadlineMs = 2000): void {
    if (typeof document === 'undefined') return;
    const startedAt = performance.now();
    let lastTop: number | null = null;
    const tick = () => {
        const row = document.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(messageId)}"]`);
        if (row) {
            const { top, bottom } = row.getBoundingClientRect();
            // Wait for the smooth scroll to settle on it before flashing.
            const onScreen = bottom > 0 && top < window.innerHeight;
            if (onScreen && lastTop !== null && Math.abs(top - lastTop) < 1) {
                row.classList.remove('reply-target-flash');
                void row.offsetWidth; // restart the animation on a repeat click
                row.classList.add('reply-target-flash');
                window.setTimeout(() => row.classList.remove('reply-target-flash'), 1700);
                return;
            }
            lastTop = top;
        }
        if (performance.now() - startedAt < deadlineMs) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
}
