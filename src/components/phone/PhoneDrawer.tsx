// The phone's navigation drawer.
//
// Desktop's Sidebar is a workspace surface (resizable card, hover menus,
// selection mode, worktree badges, Time clues, References…). None of that
// belongs at thumb height on a 390pt screen. This drawer is the native
// pattern instead: search + new chat on top, threads grouped by day, and a
// footer that tells the truth about where the phone is connected.
//
// Rows are virtualized (flat list of header|thread rows) so a long history
// scrolls at 60fps; every interaction is transform/opacity only.

import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Search, SquarePen, Settings as SettingsIcon, ChevronRight, Trash2 } from 'lucide-react';
import { useI18n, usePendingToolApprovalsByThread, useThreads } from '@/hooks';
import { useUnreadThreads } from '@/contexts/useUnreadThreads';
import { usePhoneConnection, requestPhoneReconnect } from '@/lib/phoneConnection';
import type { ChatThread } from '@/types/chat';
import { cn } from '@/lib/utils';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';

interface PhoneDrawerProps {
    /** Close the drawer (after navigation, or on explicit dismiss). */
    onClose: () => void;
}

type Row = { type: 'header'; key: string; label: string } | { type: 'thread'; key: string; thread: ChatThread };

const HEADER_H = 34;
const ROW_H = 46;
const LONG_PRESS_MS = 420;
const LONG_PRESS_SLOP = 10;

function startOfDay(ms: number): number {
    const d = new Date(ms);
    d.setHours(0, 0, 0, 0);
    return d.getTime();
}

type Translate = (key: string, fallback?: string) => string;

function useGroupedRows(threads: ChatThread[], t: Translate, locale: string): Row[] {
    return useMemo(() => {
        const now = Date.now();
        const today = startOfDay(now);
        const yesterday = today - 86_400_000;
        const week = today - 6 * 86_400_000;
        const month = today - 29 * 86_400_000;
        const monthFmt = new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' });

        const bucketOf = (thread: ChatThread): { key: string; label: string; order: number } => {
            const ts = new Date(thread.updatedAt || thread.createdAt).getTime() || 0;
            if (thread.isFavoritePinned) return { key: 'pinned', label: t('phone.drawer.pinned', 'Pinned'), order: 0 };
            if (ts >= today) return { key: 'today', label: t('phone.drawer.today', 'Today'), order: 1 };
            if (ts >= yesterday) return { key: 'yesterday', label: t('phone.drawer.yesterday', 'Yesterday'), order: 2 };
            if (ts >= week) return { key: 'week', label: t('phone.drawer.previous7Days', 'Previous 7 days'), order: 3 };
            if (ts >= month) return { key: 'month', label: t('phone.drawer.previous30Days', 'Previous 30 days'), order: 4 };
            const d = new Date(ts);
            const key = `m-${d.getFullYear()}-${d.getMonth()}`;
            return { key, label: monthFmt.format(d), order: 5 + (now - ts) / 1e12 };
        };

        const buckets = new Map<string, { label: string; order: number; threads: ChatThread[] }>();
        for (const thread of threads) {
            const b = bucketOf(thread);
            let entry = buckets.get(b.key);
            if (!entry) {
                entry = { label: b.label, order: b.order, threads: [] };
                buckets.set(b.key, entry);
            }
            entry.threads.push(thread);
        }
        const rows: Row[] = [];
        for (const [key, entry] of [...buckets.entries()].sort((a, b) => a[1].order - b[1].order)) {
            rows.push({ type: 'header', key: `h:${key}`, label: entry.label });
            for (const thread of entry.threads) rows.push({ type: 'thread', key: thread.id, thread });
        }
        return rows;
    }, [threads, t, locale]);
}

export const PhoneDrawer = memo(function PhoneDrawer({ onClose }: PhoneDrawerProps) {
    const { t, getCurrentLanguage } = useI18n();
    const navigate = useNavigate();
    const location = useLocation();
    const { threads, deleteThread } = useThreads(false);
    const { unreadIds } = useUnreadThreads();
    const pendingApprovals = usePendingToolApprovalsByThread();
    const connection = usePhoneConnection();
    const listRef = useRef<HTMLDivElement>(null);
    const [confirmDelete, setConfirmDelete] = useState<ChatThread | null>(null);

    const activeThreadId = useMemo(() => {
        const m = location.pathname.match(/^\/chat\/([^/]+)/);
        return m ? decodeURIComponent(m[1]) : null;
    }, [location.pathname]);

    const rows = useGroupedRows(threads, t as unknown as Translate, getCurrentLanguage());

    const virtualizer = useVirtualizer({
        count: rows.length,
        getScrollElement: () => listRef.current,
        estimateSize: i => (rows[i]?.type === 'header' ? HEADER_H : ROW_H),
        overscan: 10,
        getItemKey: i => rows[i]?.key ?? i,
    });

    // Bring the active thread into view when the drawer opens.
    useEffect(() => {
        if (!activeThreadId) return;
        const idx = rows.findIndex(r => r.type === 'thread' && r.thread.id === activeThreadId);
        if (idx >= 0) virtualizer.scrollToIndex(idx, { align: 'auto' });
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    const openThread = useCallback(
        (id: string) => {
            window.haptics?.tick?.('weak');
            if (id !== activeThreadId) navigate(`/chat/${id}`);
            onClose();
        },
        [activeThreadId, navigate, onClose]
    );

    const openNewChat = useCallback(() => {
        window.haptics?.tick?.('weak');
        navigate('/');
        window.dispatchEvent(new Event('app:focusNewChatHero'));
        onClose();
    }, [navigate, onClose]);

    const openSearch = useCallback(() => {
        onClose();
        // Let the drawer's slide-out start before the modal fades in.
        window.setTimeout(() => window.dispatchEvent(new Event('app:openSearchModal')), 120);
    }, [onClose]);

    const openSettings = useCallback(
        (tab?: string) => {
            window.haptics?.tick?.('weak');
            window.settingsWindow?.open(tab).catch(() => {});
            onClose();
        },
        [onClose]
    );

    // ---- long-press → delete ------------------------------------------------
    const pressRef = useRef<{ timer: number; x: number; y: number; fired: boolean } | null>(null);
    const cancelPress = useCallback(() => {
        if (pressRef.current) {
            window.clearTimeout(pressRef.current.timer);
            if (!pressRef.current.fired) pressRef.current = null;
        }
    }, []);
    const onPressStart = useCallback((thread: ChatThread, e: React.PointerEvent) => {
        if (e.pointerType === 'mouse' && e.button !== 0) return;
        const timer = window.setTimeout(() => {
            if (pressRef.current) pressRef.current.fired = true;
            window.haptics?.tick?.('strong');
            setConfirmDelete(thread);
        }, LONG_PRESS_MS);
        pressRef.current = { timer, x: e.clientX, y: e.clientY, fired: false };
    }, []);
    const onPressMove = useCallback(
        (e: React.PointerEvent) => {
            const p = pressRef.current;
            if (!p || p.fired) return;
            if (Math.abs(e.clientX - p.x) > LONG_PRESS_SLOP || Math.abs(e.clientY - p.y) > LONG_PRESS_SLOP) cancelPress();
        },
        [cancelPress]
    );
    const onRowClick = useCallback(
        (thread: ChatThread) => {
            const fired = pressRef.current?.fired;
            pressRef.current = null;
            if (fired) return;
            openThread(thread.id);
        },
        [openThread]
    );

    const handleConfirmDelete = useCallback(async () => {
        const thread = confirmDelete;
        setConfirmDelete(null);
        if (!thread) return;
        window.haptics?.tick?.('weak');
        await deleteThread(thread.id, thread.id === activeThreadId);
    }, [confirmDelete, deleteThread, activeThreadId]);

    // ---- connection row -------------------------------------------------------
    const conn = useMemo(() => {
        if (connection.kind === 'local') {
            return {
                dot: 'bg-emerald-500',
                title: t('phone.drawer.onThisPhone', 'On this iPhone'),
                sub: t('phone.drawer.localSub', 'Chats stay on device'),
                busy: false,
            };
        }
        const peer = connection.peer || t('phone.drawer.noPeer', 'Not paired');
        const via = connection.kind === 'relay' ? t('phone.drawer.viaRelay', 'via relay, end-to-end encrypted') : peer;
        switch (connection.status) {
            case 'online':
                return { dot: 'bg-emerald-500', title: t('phone.drawer.connectedToMac', 'Connected to your Mac'), sub: via, busy: false };
            case 'connecting':
                return { dot: 'bg-amber-500', title: t('phone.drawer.connecting', 'Connecting…'), sub: peer, busy: true };
            case 'offline':
                return {
                    dot: 'bg-muted-foreground/50',
                    title: t('phone.drawer.offline', 'Offline'),
                    sub: t('phone.drawer.tapToReconnect', 'Tap to reconnect'),
                    busy: false,
                };
            default:
                return {
                    dot: 'bg-red-500',
                    title: t('phone.drawer.cantReach', "Can't reach your Mac"),
                    sub: connection.error || t('phone.drawer.tapToReconnect', 'Tap to reconnect'),
                    busy: false,
                };
        }
    }, [connection, t]);

    const onConnectionTap = useCallback(() => {
        if (connection.kind !== 'local' && connection.status !== 'online' && connection.status !== 'connecting') {
            window.haptics?.tick?.('weak');
            requestPhoneReconnect();
            return;
        }
        openSettings('ios-connection');
    }, [connection.kind, connection.status, openSettings]);

    const items = virtualizer.getVirtualItems();

    return (
        <div className="flex h-full flex-col bg-background text-foreground">
            {/* Top: search field + new chat */}
            <div className="shrink-0 px-3 pb-1 pt-2">
                <button
                    type="button"
                    onClick={openSearch}
                    className="flex h-10 w-full items-center gap-2 rounded-xl bg-muted/70 px-3 text-left text-[16px] text-muted-foreground active:bg-muted"
                >
                    <Search size={17} className="shrink-0 opacity-70" />
                    <span className="flex-1 truncate text-left">{t('common.search', 'Search')}</span>
                </button>
                <button
                    type="button"
                    onClick={openNewChat}
                    className="mt-1 flex h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-[16px] font-medium active:bg-muted"
                >
                    <SquarePen size={19} className="shrink-0 text-muted-foreground" />
                    <span className="flex-1 truncate text-left">{t('chat.newChat', 'New chat')}</span>
                </button>
            </div>

            {/* Thread list */}
            <div ref={listRef} className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-2" style={{ WebkitOverflowScrolling: 'touch' }}>
                {rows.length === 0 ? (
                    <div className="px-3 pt-10 text-center text-[14px] text-muted-foreground">{t('phone.drawer.empty', 'No conversations yet')}</div>
                ) : (
                    <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
                        {items.map(item => {
                            const row = rows[item.index];
                            if (!row) return null;
                            if (row.type === 'header') {
                                return (
                                    <div
                                        key={item.key}
                                        className="absolute left-0 top-0 flex w-full items-end px-3 pb-1 text-[12px] font-semibold uppercase tracking-wide text-muted-foreground/80"
                                        style={{ height: HEADER_H, transform: `translateY(${item.start}px)` }}
                                    >
                                        {row.label}
                                    </div>
                                );
                            }
                            const thread = row.thread;
                            const isActive = thread.id === activeThreadId;
                            const unread = unreadIds.has(thread.id);
                            const approvals = pendingApprovals.get(thread.id)?.length ?? 0;
                            const title = thread.title === 'New Chat' || !thread.title ? t('chat.newChat', 'New chat') : thread.title;
                            return (
                                <div
                                    key={item.key}
                                    className="absolute left-0 top-0 w-full py-[2px]"
                                    style={{ height: ROW_H, transform: `translateY(${item.start}px)` }}
                                >
                                    <button
                                        type="button"
                                        onPointerDown={e => onPressStart(thread, e)}
                                        onPointerMove={onPressMove}
                                        onPointerUp={cancelPress}
                                        onPointerCancel={cancelPress}
                                        onPointerLeave={cancelPress}
                                        onContextMenu={e => e.preventDefault()}
                                        onClick={() => onRowClick(thread)}
                                        className={cn(
                                            'flex h-full w-full items-center gap-2.5 rounded-xl px-3 text-left transition-colors duration-100',
                                            isActive ? 'bg-primary/12 text-foreground' : 'active:bg-muted'
                                        )}
                                        style={{ WebkitTouchCallout: 'none', WebkitUserSelect: 'none' } as React.CSSProperties}
                                    >
                                        <span
                                            className={cn(
                                                'flex-1 truncate text-left text-[16px] leading-tight',
                                                unread && !isActive ? 'font-semibold' : 'font-normal',
                                                thread.isIncognito && 'italic text-muted-foreground'
                                            )}
                                        >
                                            {title}
                                        </span>
                                        {approvals > 0 && (
                                            <span className="shrink-0 rounded-full bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-semibold leading-none text-amber-600 dark:text-amber-400">
                                                {approvals}
                                            </span>
                                        )}
                                        {thread.isGenerating ? (
                                            <span className="relative flex h-2 w-2 shrink-0">
                                                <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-primary/60" />
                                                <span className="relative inline-flex h-2 w-2 rounded-full bg-primary" />
                                            </span>
                                        ) : unread && !isActive ? (
                                            <span className="h-2 w-2 shrink-0 rounded-full bg-sky-400" />
                                        ) : null}
                                    </button>
                                </div>
                            );
                        })}
                    </div>
                )}
                <div className="h-3" />
            </div>

            {/* Footer: connection + settings */}
            <div className="shrink-0 border-t border-border/60 px-2 pt-1" style={{ paddingBottom: 'max(env(safe-area-inset-bottom), 8px)' }}>
                <button type="button" onClick={onConnectionTap} className="flex h-12 w-full items-center gap-3 rounded-xl px-3 text-left active:bg-muted">
                    <span className="relative flex h-2.5 w-2.5 shrink-0 items-center justify-center">
                        {conn.busy && <span className={cn('absolute inline-flex h-full w-full animate-ping rounded-full opacity-60', conn.dot)} />}
                        <span className={cn('relative inline-flex h-2 w-2 rounded-full', conn.dot)} />
                    </span>
                    <span className="flex min-w-0 flex-1 flex-col text-left">
                        <span className="truncate text-[14px] font-medium leading-tight">{conn.title}</span>
                        <span className="truncate text-[12px] leading-tight text-muted-foreground">{conn.sub}</span>
                    </span>
                    <ChevronRight size={16} className="shrink-0 text-muted-foreground/60" />
                </button>
                <button
                    type="button"
                    onClick={() => openSettings()}
                    className="flex h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-[16px] font-medium active:bg-muted"
                >
                    <SettingsIcon size={19} className="shrink-0 text-muted-foreground" />
                    <span className="flex-1 truncate text-left">{t('settings.title', 'Settings')}</span>
                </button>
            </div>

            <AlertDialog open={confirmDelete !== null} onOpenChange={open => !open && setConfirmDelete(null)}>
                <AlertDialogContent className="w-[calc(100vw-48px)] max-w-sm rounded-2xl">
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('phone.drawer.deleteTitle', 'Delete this chat?')}</AlertDialogTitle>
                        <AlertDialogDescription className="truncate">
                            {confirmDelete?.title === 'New Chat' || !confirmDelete?.title ? t('chat.newChat', 'New chat') : confirmDelete?.title}
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel', 'Cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleConfirmDelete}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            <Trash2 size={14} className="mr-1.5" />
                            {t('common.delete', 'Delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
});
