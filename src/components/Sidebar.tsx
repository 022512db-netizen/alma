import * as React from 'react';
import { useNavigate, useLocation } from 'react-router-dom';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { cn } from '@/lib/utils';
import { CircleX, Cog, ImageIcon, MessageSquare, MoreHorizontal, Pencil, Star, Trash2, ArrowUpCircle, Music, CheckSquare, X } from 'lucide-react';
import { PromptAppsMenuItems } from '@/components/prompt-apps/PromptAppsMenu';
import { SidebarModeSwitcher } from '@/components/SidebarModeSwitcher';
import { usePromptAppsContext } from '@/contexts/PromptAppsContext';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n, usePendingToolApprovalsByThread, useSettings, useThreads } from '@/hooks';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { UpdaterDialog } from '@/components/UpdaterDialog';
import type { AutoUpdateStatusPayload } from '@/types';
import { useVirtualizer } from '@tanstack/react-virtual';
import { MESSAGE_SMOKE_DURATION_MS } from '@/constants/animations';
import type { ChatThread } from '@/lib/newChatThreads';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { ThreadTitle } from './ThreadTitle';
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuSeparator, ContextMenuTrigger } from '@/components/ui/context-menu';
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

interface SidebarProps {
    className?: string;
    collapsed?: boolean;
    onToggle?: () => void;
    width?: number;
    onWidthChange?: (width: number) => void;
    onResizingChange?: (isResizing: boolean) => void;
    minWidth?: number;
    maxWidth?: number;
}

export function Sidebar({ className, collapsed = false, width, onWidthChange, onResizingChange, minWidth = 200, maxWidth = 400 }: SidebarProps) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const location = useLocation();
    const { settings } = useSettings();
    const [showExternalThreads, setShowExternalThreads] = useState(() => localStorage.getItem('alma-show-external-threads') === 'true');
    const { threads, highlightedThread, deleteThread, generatingTitleThreadIds, titleGeneratedMap, clearTitleGenerated, mutate } =
        useThreads(showExternalThreads);
    const { openManager, openRunner } = usePromptAppsContext();
    const [isResizing, setIsResizing] = useState(false);
    const [startX, setStartX] = useState(0);
    const [startWidth, setStartWidth] = useState(0);
    const [isSettingsClicked, setIsSettingsClicked] = useState(false);
    const [isMoreMenuOpen, setIsMoreMenuOpen] = useState(false);
    const moreMenuCloseTimerRef = useRef<number | null>(null);
    const sidebarRef = useRef<HTMLDivElement>(null);
    const listParentRef = useRef<HTMLDivElement>(null);
    const [deletingThreadIds, setDeletingThreadIds] = useState<Set<string>>(new Set());
    const [removedThreadIds, setRemovedThreadIds] = useState<Set<string>>(new Set());
    const deletionSnapshotsRef = useRef<Map<string, { thread: ChatThread; index: number; wasActive: boolean }>>(new Map());
    const deletionTimersRef = useRef<Record<string, number>>({});
    const previousThreadsRef = useRef<ChatThread[]>([]);
    // Track threads that completed Web Animation - these should not be restored by useEffect cleanup
    const animationCompletedIdsRef = useRef<Set<string>>(new Set());
    // Use ref to store threads to avoid re-creating callbacks on every threads update
    const threadsRef = useRef(threads);
    threadsRef.current = threads;
    // Ref for rendered threads (for selection mode range selection)
    const renderedThreadsRef = useRef<ChatThread[]>([]);

    // Inline rename state
    const [editingThreadId, setEditingThreadId] = useState<string | null>(null);
    const [editingTitle, setEditingTitle] = useState('');
    const renameInputRef = useRef<HTMLInputElement>(null);
    const isRenameFocusedRef = useRef(false);

    // Platform detection for conditional styling
    const { isMac } = usePlatformContext();

    // Delete confirmation state
    const [deleteConfirmThread, setDeleteConfirmThread] = useState<{ thread: ChatThread; isActive: boolean } | null>(null);

    // Selection mode state
    const [isSelectionMode, setIsSelectionMode] = useState(false);
    const [selectedThreadIds, setSelectedThreadIds] = useState<Set<string>>(new Set());
    const [lastSelectedIndex, setLastSelectedIndex] = useState<number | null>(null);
    const [batchDeleteConfirm, setBatchDeleteConfirm] = useState(false);

    // Auto-update state
    const [updateStatus, setUpdateStatus] = useState<AutoUpdateStatusPayload | null>(null);
    const [isUpdaterOpen, setIsUpdaterOpen] = useState(false);

    // Scroll state for gradient indicators
    const [canScrollUp, setCanScrollUp] = useState(false);
    const [canScrollDown, setCanScrollDown] = useState(false);
    const pendingToolApprovalsByThread = usePendingToolApprovalsByThread();

    // Listen for auto-update status
    useEffect(() => {
        let unsubscribe: (() => void) | undefined;

        const bootstrap = async () => {
            if (!window.almaApp) return;
            try {
                const info = await window.almaApp.getInfo();
                if (info.autoUpdateSupported) {
                    setUpdateStatus(info.autoUpdateStatus);
                }
                unsubscribe = window.almaApp.onAutoUpdateStatus?.(payload => {
                    setUpdateStatus(payload);
                });
            } catch (error) {
                console.error('Failed to initialize auto-update listener:', error);
            }
        };

        bootstrap();

        return () => {
            unsubscribe?.();
        };
    }, []);

    const hasUpdate = updateStatus?.status === 'update-available' || updateStatus?.status === 'update-downloaded';

    // Exit selection mode on Escape
    useEffect(() => {
        const handleKeyDown = (e: KeyboardEvent) => {
            if (e.key === 'Escape' && isSelectionMode) {
                setIsSelectionMode(false);
                setSelectedThreadIds(new Set());
                setLastSelectedIndex(null);
            }
        };

        document.addEventListener('keydown', handleKeyDown);
        return () => document.removeEventListener('keydown', handleKeyDown);
    }, [isSelectionMode]);

    // Track editing state in a ref so onBlur timeout can check the latest value
    const editingThreadIdRef = useRef<string | null>(null);
    editingThreadIdRef.current = editingThreadId;

    // Focus input when inline editing starts, and re-focus after virtualizer re-renders
    useEffect(() => {
        if (editingThreadId) {
            isRenameFocusedRef.current = false;
            // Use rAF + setTimeout to ensure DOM is updated by virtualizer and context menu focus restore is complete
            const raf = requestAnimationFrame(() => {
                setTimeout(() => {
                    if (renameInputRef.current) {
                        renameInputRef.current.focus();
                        renameInputRef.current.select();
                        setTimeout(() => {
                            isRenameFocusedRef.current = true;
                        }, 50);
                    }
                }, 0);
            });
            return () => cancelAnimationFrame(raf);
        } else {
            isRenameFocusedRef.current = false;
        }
    }, [editingThreadId]);

    // Use settings width if not provided
    const actualWidth = width ?? settings?.ui?.sidebarWidth ?? 200;

    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            setIsResizing(true);
            onResizingChange?.(true);
            setStartX(e.clientX);
            setStartWidth(actualWidth);
        },
        [actualWidth, onResizingChange]
    );

    useEffect(() => {
        const handleMouseMove = (e: MouseEvent) => {
            if (!isResizing || collapsed) return;

            const deltaX = e.clientX - startX;
            const newWidth = startWidth + deltaX;
            const constrainedWidth = Math.max(minWidth, Math.min(maxWidth, newWidth));

            if (onWidthChange) {
                onWidthChange(constrainedWidth);
            }
        };

        const handleMouseUp = () => {
            setIsResizing(false);
            onResizingChange?.(false);
        };

        if (isResizing) {
            document.addEventListener('mousemove', handleMouseMove);
            document.addEventListener('mouseup', handleMouseUp);
            document.body.style.cursor = 'col-resize';
            document.body.style.userSelect = 'none';
        }

        return () => {
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
            document.body.style.cursor = '';
            document.body.style.userSelect = '';
        };
    }, [isResizing, collapsed, minWidth, maxWidth, onWidthChange, startX, startWidth, onResizingChange]);

    useEffect(() => {
        const timers = deletionTimersRef.current;
        return () => {
            Object.values(timers).forEach(timer => clearTimeout(timer));
        };
    }, []);

    useEffect(() => {
        setRemovedThreadIds(prev => {
            if (prev.size === 0) return prev;
            const threadIdSet = new Set(threads.map(thread => thread.id));
            let changed = false;
            const next = new Set(prev);
            prev.forEach(id => {
                // Don't remove IDs that completed Web Animation - they should stay removed
                if (!threadIdSet.has(id) && !animationCompletedIdsRef.current.has(id)) {
                    next.delete(id);
                    changed = true;
                }
            });
            return changed ? next : prev;
        });
    }, [threads]);

    const finalizeThreadDeletion = useCallback((threadId: string) => {
        deletionSnapshotsRef.current.delete(threadId);
        setDeletingThreadIds(prev => {
            if (!prev.has(threadId)) return prev;
            const next = new Set(prev);
            next.delete(threadId);
            return next;
        });
        if (deletionTimersRef.current[threadId]) {
            clearTimeout(deletionTimersRef.current[threadId]);
            delete deletionTimersRef.current[threadId];
        }
    }, []);

    const markThreadDeleting = useCallback(
        (thread: ChatThread, fallbackIndex?: number, wasActive?: boolean) => {
            const currentThreads = threadsRef.current;
            const baseIndex = currentThreads.findIndex(item => item.id === thread.id);
            const snapshotIndex = baseIndex >= 0 ? baseIndex : typeof fallbackIndex === 'number' ? fallbackIndex : currentThreads.length;
            if (!deletionSnapshotsRef.current.has(thread.id)) {
                deletionSnapshotsRef.current.set(thread.id, { thread, index: snapshotIndex, wasActive: wasActive ?? false });
            }

            setRemovedThreadIds(prev => {
                if (prev.has(thread.id)) return prev;
                const next = new Set(prev);
                next.add(thread.id);
                return next;
            });

            setDeletingThreadIds(prev => {
                if (prev.has(thread.id)) return prev;
                const next = new Set(prev);
                next.add(thread.id);
                return next;
            });

            if (typeof window === 'undefined') {
                finalizeThreadDeletion(thread.id);
                return;
            }

            if (deletionTimersRef.current[thread.id]) {
                clearTimeout(deletionTimersRef.current[thread.id]);
            }

            deletionTimersRef.current[thread.id] = window.setTimeout(() => {
                finalizeThreadDeletion(thread.id);
            }, MESSAGE_SMOKE_DURATION_MS);
        },
        [finalizeThreadDeletion]
    );

    useEffect(() => {
        const prevThreads = previousThreadsRef.current;
        previousThreadsRef.current = threads;

        if (prevThreads.length === 0) {
            return;
        }

        const currentIds = new Set(threads.map(thread => thread.id));
        prevThreads.forEach((thread, index) => {
            // Skip if already deleting, or already completed Web Animation deletion
            if (!currentIds.has(thread.id) && !deletingThreadIds.has(thread.id) && !animationCompletedIdsRef.current.has(thread.id)) {
                markThreadDeleting(thread, index);
            }
        });
    }, [threads, deletingThreadIds, markThreadDeleting]);

    const handleThreadDelete = useCallback(
        (thread: ChatThread, isActive: boolean) => {
            const currentThreads = threadsRef.current;
            const fallbackIndex = currentThreads.findIndex(item => item.id === thread.id);

            // Use Web Animations API for immediate animation start
            const threadElement = document.querySelector(`[data-thread-id="${thread.id}"]`);
            if (threadElement) {
                // Mark as being deleted - this keeps it in renderedThreads with deletingThreadIds
                animationCompletedIdsRef.current.add(thread.id);
                markThreadDeleting(thread, fallbackIndex >= 0 ? fallbackIndex : undefined, isActive);

                // Use Web Animations API for immediate visual feedback
                (threadElement as HTMLElement).style.pointerEvents = 'none';
                threadElement.animate(
                    [
                        { opacity: 1, transform: 'translateY(0) scale(1)', filter: 'blur(0px)' },
                        { opacity: 0, transform: 'translateY(-20px) scale(1.1)', filter: 'blur(8px)' },
                    ],
                    {
                        duration: MESSAGE_SMOKE_DURATION_MS,
                        easing: 'cubic-bezier(0.25, 0.1, 0.25, 1)',
                        fill: 'forwards',
                    }
                );

                // Start API call
                deleteThread(thread.id, false).catch(error => {
                    console.error('Failed to delete thread:', error);
                });
            } else {
                // Fallback if element not found - use React state animation
                markThreadDeleting(thread, fallbackIndex >= 0 ? fallbackIndex : undefined, isActive);
                deleteThread(thread.id, false).catch(error => {
                    console.error('Failed to delete thread:', error);
                });
            }

            // Navigate to main page after animation completes
            if (isActive) {
                setTimeout(() => {
                    navigate('/');
                }, MESSAGE_SMOKE_DURATION_MS);
            }
        },
        [deleteThread, markThreadDeleting, navigate]
    );

    // Handle inline rename
    const handleRenameClick = useCallback((thread: ChatThread) => {
        setEditingTitle(thread.title);
        // Delay to let context menu fully close and focus settle
        setTimeout(() => {
            setEditingThreadId(thread.id);
        }, 150);
    }, []);

    const handleRenameSubmit = useCallback(async () => {
        if (!editingThreadId || !editingTitle.trim()) {
            setEditingThreadId(null);
            setEditingTitle('');
            return;
        }

        const trimmedTitle = editingTitle.trim();

        try {
            await chatThreadManager.updateThreadTitle(editingThreadId, trimmedTitle, { skipUpdatedAt: true });
            // Wait for mutate to complete before clearing edit state
            // so the new title is displayed immediately
            await mutate();
            setEditingThreadId(null);
            setEditingTitle('');
        } catch (error) {
            console.error('Failed to rename thread:', error);
            setEditingThreadId(null);
            setEditingTitle('');
        }
    }, [editingThreadId, editingTitle, mutate]);

    const handleRenameCancel = useCallback(() => {
        setEditingThreadId(null);
        setEditingTitle('');
    }, []);

    // Handle delete confirmation
    const handleDeleteConfirm = useCallback(() => {
        if (deleteConfirmThread) {
            handleThreadDelete(deleteConfirmThread.thread, deleteConfirmThread.isActive);
            setDeleteConfirmThread(null);
        }
    }, [deleteConfirmThread, handleThreadDelete]);

    // Handle favorite toggle
    const handleFavoriteToggle = useCallback(
        async (thread: ChatThread) => {
            try {
                const willBeFavorited = !thread.isFavorited;
                await chatThreadManager.updateThread(thread.id, {
                    isFavorited: willBeFavorited,
                    // If removing from favorites, also clear pin state
                    ...(willBeFavorited
                        ? {}
                        : {
                              isFavoritePinned: false,
                              favoritePinnedOrder: null,
                          }),
                    skipUpdatedAt: true,
                });
                mutate();
            } catch (error) {
                console.error('Failed to toggle favorite:', error);
            }
        },
        [mutate]
    );

    const handleFavoritePinToggle = useCallback(
        async (thread: ChatThread) => {
            try {
                if (!thread.isFavorited) return;
                const willBePinned = !thread.isFavoritePinned;

                let nextPinnedOrder: number | null = thread.favoritePinnedOrder ?? null;
                if (willBePinned) {
                    // When pinning, assign an order higher than all existing pinned favorites
                    const allThreads = renderedThreadsRef.current;
                    const maxOrder = allThreads.reduce((max, t) => {
                        if (!t.isFavorited || !t.isFavoritePinned) return max;
                        const order = t.favoritePinnedOrder ?? 0;
                        return Math.max(max, order);
                    }, 0);
                    nextPinnedOrder = maxOrder + 1;
                } else {
                    nextPinnedOrder = null;
                }

                await chatThreadManager.updateThread(thread.id, {
                    isFavoritePinned: willBePinned,
                    favoritePinnedOrder: nextPinnedOrder,
                    skipUpdatedAt: true,
                });
                mutate();
            } catch (error) {
                console.error('Failed to toggle favorite pin:', error);
            }
        },
        [mutate]
    );

    // Enter selection mode
    const enterSelectionMode = useCallback((threadId: string) => {
        setIsSelectionMode(true);
        setSelectedThreadIds(new Set([threadId]));
        // Find the index of the thread to set as reference for range selection
        const index = renderedThreadsRef.current.findIndex(t => t.id === threadId);
        setLastSelectedIndex(index >= 0 ? index : null);
    }, []);

    // Handle selection toggle with shift-click support
    const handleSelectionToggle = useCallback(
        (thread: ChatThread, index: number, e?: React.MouseEvent) => {
            if (e?.shiftKey && lastSelectedIndex !== null) {
                // Range selection
                const start = Math.min(lastSelectedIndex, index);
                const end = Math.max(lastSelectedIndex, index);
                const newSelection = new Set(selectedThreadIds);
                for (let i = start; i <= end; i++) {
                    const t = renderedThreadsRef.current[i];
                    if (t) {
                        newSelection.add(t.id);
                    }
                }
                setSelectedThreadIds(newSelection);
            } else {
                // Single selection toggle
                setSelectedThreadIds(prev => {
                    const next = new Set(prev);
                    if (next.has(thread.id)) {
                        next.delete(thread.id);
                    } else {
                        next.add(thread.id);
                    }
                    return next;
                });
                setLastSelectedIndex(index);
            }
        },
        [lastSelectedIndex, selectedThreadIds]
    );

    // Batch delete handler
    const handleBatchDelete = useCallback(async () => {
        const idsToDelete = Array.from(selectedThreadIds);
        const activeThreadId = location.pathname.startsWith('/chat/') ? location.pathname.split('/chat/')[1] : null;
        const hasActiveThread = activeThreadId && selectedThreadIds.has(activeThreadId);

        // Mark all as deleting
        idsToDelete.forEach(id => {
            const thread = threads.find(t => t.id === id);
            if (thread) {
                const isActive = thread.id === activeThreadId;
                markThreadDeleting(thread, undefined, isActive);
            }
        });

        // Delete all
        await Promise.all(idsToDelete.map(id => deleteThread(id, false)));

        // Exit selection mode
        setIsSelectionMode(false);
        setSelectedThreadIds(new Set());
        setLastSelectedIndex(null);
        setBatchDeleteConfirm(false);

        // Navigate away if active thread was deleted
        if (hasActiveThread) {
            navigate('/');
        }
    }, [selectedThreadIds, threads, deleteThread, markThreadDeleting, location.pathname, navigate]);

    const renderedThreads = useMemo(() => {
        // Filter out removed threads and threads that completed Web Animation deletion
        const filtered = threads.filter(thread => !removedThreadIds.has(thread.id) && !animationCompletedIdsRef.current.has(thread.id));
        if (deletingThreadIds.size === 0) {
            return filtered;
        }

        const pending = Array.from(deletionSnapshotsRef.current.values())
            .filter(snapshot => deletingThreadIds.has(snapshot.thread.id))
            .sort((a, b) => (a.index ?? 0) - (b.index ?? 0));

        if (pending.length === 0) {
            return filtered;
        }

        const nextThreads = [...filtered];
        pending.forEach(({ thread, index }) => {
            if (nextThreads.some(item => item.id === thread.id)) return;
            const insertIndex = typeof index === 'number' && index >= 0 ? Math.min(index, nextThreads.length) : nextThreads.length;
            nextThreads.splice(insertIndex, 0, thread);
        });

        return nextThreads;
    }, [threads, removedThreadIds, deletingThreadIds]);

    // Keep ref updated for selection handlers
    renderedThreadsRef.current = renderedThreads;

    const rowVirtualizer = useVirtualizer({
        count: renderedThreads.length,
        getScrollElement: () => listParentRef.current,
        estimateSize: () => 64,
        overscan: 8,
        // Use thread id as stable key to prevent unnecessary re-renders
        getItemKey: index => renderedThreads[index]?.id ?? index,
    });

    // Update scroll indicators
    const updateScrollIndicators = useCallback(() => {
        const el = listParentRef.current;
        if (!el) return;
        setCanScrollUp(el.scrollTop > 0);
        setCanScrollDown(el.scrollTop + el.clientHeight < el.scrollHeight - 1);
    }, []);

    useEffect(() => {
        const el = listParentRef.current;
        if (!el) return;

        updateScrollIndicators();
        el.addEventListener('scroll', updateScrollIndicators);

        // Also update on resize
        const resizeObserver = new ResizeObserver(updateScrollIndicators);
        resizeObserver.observe(el);

        return () => {
            el.removeEventListener('scroll', updateScrollIndicators);
            resizeObserver.disconnect();
        };
    }, [updateScrollIndicators]);

    // Update indicators when threads change
    useEffect(() => {
        updateScrollIndicators();
    }, [renderedThreads.length, updateScrollIndicators]);

    const sidebarStyle = { width: actualWidth };

    return (
        <div
            ref={sidebarRef}
            className={cn(
                // Container: fully opaque background to hide overlap during transitions
                'm-2.5 bg-background dark:bg-sidebar shadow-lg flex flex-col relative overflow-hidden',
                isMac ? 'rounded-[18px]' : 'rounded-md', // macOS: 18px, Windows: ~6px (8px window corner - padding)
                'h-[calc(100vh-1.25rem)]',
                // Subtle bright edge to mimic macOS liquid glass
                'border border-white/30 dark:border-white/20',
                // Highlight edge gradients (only on macOS)
                isMac &&
                    'before:absolute before:inset-0 before:rounded-[18px] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none dark:before:hidden',
                isMac &&
                    'after:absolute after:left-0 after:w-[1px] after:top-[1px] after:h-[calc(100%-2px)] after:bg-gradient-to-b after:from-white/40 after:via-white/10 after:to-transparent after:pointer-events-none',
                // Slightly dim and blend the highlight only in dark mode (macOS only)
                isMac &&
                    'dark:after:bg-[linear-gradient(180deg,rgba(255,255,255,0)_0%,rgba(255,255,255,0.24)_20%,rgba(255,255,255,0.06)_68%,rgba(255,255,255,0)_100%)]',
                !isResizing && 'transition-all duration-500 ease-in-out',
                collapsed && 'opacity-0 pointer-events-none',
                className
            )}
            style={{
                ...sidebarStyle,
                // Force GPU layer to prevent flicker during main content scroll
                // The backdrop-blur effect can cause repaints when other areas scroll
                transform: 'translateZ(0)',
                willChange: 'transform',
                backfaceVisibility: 'hidden',
            }}
        >
            <div className="h-12 flex items-center bg-transparent relative z-10" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}></div>

            <div className="flex-1 p-2 relative z-10 overflow-hidden flex flex-col">
                {/* Scroll gradient indicators */}
                <div
                    className={cn(
                        'pointer-events-none absolute top-0 left-0 right-0 h-10 bg-gradient-to-b from-background dark:from-sidebar to-transparent z-20 transition-opacity duration-200',
                        canScrollUp ? 'opacity-100' : 'opacity-0'
                    )}
                />
                {/* Selection mode header */}
                {isSelectionMode && (
                    <div className="flex items-center justify-between mb-2 px-1">
                        <div className="flex items-center gap-2">
                            <span className="text-sm text-muted-foreground">{t('sidebar.selectionMode.selected', { count: selectedThreadIds.size })}</span>
                        </div>
                        <div className="flex items-center gap-1">
                            <Button
                                variant="ghost"
                                size="sm"
                                className="h-7 px-2 text-destructive hover:text-destructive hover:bg-destructive/10"
                                disabled={selectedThreadIds.size === 0}
                                onClick={() => setBatchDeleteConfirm(true)}
                            >
                                <Trash2 size={14} className="mr-1" />
                                {t('common.delete')}
                            </Button>
                            <Button
                                variant="ghost"
                                size="sm"
                                className="h-7 w-7 p-0"
                                onClick={() => {
                                    setIsSelectionMode(false);
                                    setSelectedThreadIds(new Set());
                                    setLastSelectedIndex(null);
                                }}
                            >
                                <X size={14} />
                            </Button>
                        </div>
                    </div>
                )}
                {/* Chat history list */}
                <div ref={listParentRef} className="overflow-y-auto overflow-x-hidden max-h-full flex-1">
                    {renderedThreads.length === 0 ? (
                        !collapsed && (
                            <div className="text-center text-muted-foreground text-sm py-8">
                                <p>{t('chat.clearHistory')}</p>
                                <p className="text-xs mt-1">{t('chat.newChat')}</p>
                            </div>
                        )
                    ) : (
                        <div style={{ height: rowVirtualizer.getTotalSize(), width: '100%', position: 'relative' }}>
                            {rowVirtualizer.getVirtualItems().map(virtualRow => {
                                const thread = renderedThreads[virtualRow.index];
                                const isDeleting = deletingThreadIds.has(thread.id);
                                // When deleting, preserve the active state from the snapshot to avoid style changes during animation
                                const snapshot = deletionSnapshotsRef.current.get(thread.id);
                                const isActive = isDeleting && snapshot ? snapshot.wasActive : location.pathname === `/chat/${thread.id}`;
                                const isHighlighted = highlightedThread === thread.id;
                                const pendingApprovalCount = pendingToolApprovalsByThread.get(thread.id)?.length ?? 0;

                                return (
                                    <div
                                        key={thread.id}
                                        data-index={virtualRow.index}
                                        ref={rowVirtualizer.measureElement}
                                        className="absolute left-0 top-0 w-full pb-1"
                                        style={{ transform: `translateY(${virtualRow.start}px)` }}
                                    >
                                        <ContextMenu
                                            modal={false}
                                            onOpenChange={open => {
                                                // Prevent context menu from opening while rename input is active
                                                // to avoid Radix focus management stealing focus from the input
                                                if (open && editingThreadId === thread.id) {
                                                    return;
                                                }
                                            }}
                                        >
                                            <ContextMenuTrigger asChild disabled={editingThreadId === thread.id}>
                                                <div
                                                    data-thread-id={thread.id}
                                                    className={cn('group relative fleeting', isHighlighted && 'highlight', isDeleting && 'pointer-events-none')}
                                                >
                                                    {isSelectionMode ? (
                                                        <div
                                                            className={cn(
                                                                'w-full flex items-center gap-2 py-2 px-3 rounded-md cursor-pointer transition-all duration-200 select-none',
                                                                selectedThreadIds.has(thread.id) ? 'bg-primary/10' : 'hover:bg-muted'
                                                            )}
                                                            onClick={e => handleSelectionToggle(thread, virtualRow.index, e)}
                                                        >
                                                            <Checkbox
                                                                checked={selectedThreadIds.has(thread.id)}
                                                                onCheckedChange={() => handleSelectionToggle(thread, virtualRow.index)}
                                                                onClick={e => e.stopPropagation()}
                                                            />
                                                            <div className="flex-1 text-left min-w-0">
                                                                <div className="truncate text-sm font-medium flex items-center gap-1.5">
                                                                    {thread.isFavorited && (
                                                                        <Star size={12} className="text-amber-500/50 fill-amber-500/50 flex-shrink-0" />
                                                                    )}
                                                                    <span className="truncate">
                                                                        {thread.title === 'New Chat' ? t('chat.newChat') : thread.title}
                                                                    </span>
                                                                </div>
                                                                {pendingApprovalCount > 0 && (
                                                                    <div className="truncate text-[10px] mt-0.5 text-primary/70 dark:text-primary/75">
                                                                        {pendingApprovalCount > 1
                                                                            ? `${pendingApprovalCount} permission requests pending`
                                                                            : 'Permission request pending'}
                                                                    </div>
                                                                )}
                                                            </div>
                                                        </div>
                                                    ) : (
                                                        <>
                                                            <Button
                                                                variant={isActive ? 'secondary' : 'ghost'}
                                                                className={cn(
                                                                    'w-full justify-start h-auto py-2 px-3 overflow-hidden transition-all duration-200 dark:hover:text-sidebar-foreground',
                                                                    collapsed && 'justify-center px-2 pr-2',
                                                                    !isActive && 'text-sidebar-foreground/80'
                                                                )}
                                                                onClick={() => {
                                                                    // Don't navigate if we're editing this thread
                                                                    if (editingThreadId !== thread.id) {
                                                                        navigate(`/chat/${thread.id}`);
                                                                    }
                                                                }}
                                                            >
                                                                {!collapsed && (
                                                                    <div className="flex-1 text-left min-w-0 pr-4">
                                                                        <div
                                                                            className={cn(
                                                                                'truncate text-sm font-medium transition-all duration-200 flex items-center gap-1.5'
                                                                            )}
                                                                        >
                                                                            {thread.isFavorited && (
                                                                                <Star size={12} className="text-amber-500/50 fill-amber-500/50 flex-shrink-0" />
                                                                            )}
                                                                            {editingThreadId === thread.id ? (
                                                                                <input
                                                                                    ref={renameInputRef}
                                                                                    type="text"
                                                                                    value={editingTitle}
                                                                                    onChange={e => setEditingTitle(e.target.value)}
                                                                                    onKeyDown={e => {
                                                                                        e.stopPropagation();
                                                                                        if (e.key === 'Enter') {
                                                                                            e.preventDefault();
                                                                                            void handleRenameSubmit();
                                                                                        } else if (e.key === 'Escape') {
                                                                                            e.preventDefault();
                                                                                            handleRenameCancel();
                                                                                        }
                                                                                    }}
                                                                                    onBlur={() => {
                                                                                        // Delay blur handling to avoid race conditions with virtualizer re-renders
                                                                                        setTimeout(() => {
                                                                                            // If we're no longer editing, nothing to do
                                                                                            if (!editingThreadIdRef.current) return;
                                                                                            // If input regained focus (e.g. after virtualizer re-render), skip
                                                                                            if (document.activeElement === renameInputRef.current) return;
                                                                                            // If input ref still exists but lost focus due to re-render, re-focus it
                                                                                            if (renameInputRef.current && isRenameFocusedRef.current) {
                                                                                                renameInputRef.current.focus();
                                                                                                return;
                                                                                            }
                                                                                            // Only submit if focus was truly established and then lost
                                                                                            if (isRenameFocusedRef.current) {
                                                                                                void handleRenameSubmit();
                                                                                            }
                                                                                        }, 150);
                                                                                    }}
                                                                                    onClick={e => e.stopPropagation()}
                                                                                    onMouseDown={e => e.stopPropagation()}
                                                                                    onPointerDown={e => e.stopPropagation()}
                                                                                    onContextMenu={e => e.stopPropagation()}
                                                                                    className="w-full bg-transparent border-none outline-none text-sm font-medium p-0 m-0 focus:ring-0"
                                                                                />
                                                                            ) : (
                                                                                <ThreadTitle
                                                                                    title={thread.title === 'New Chat' ? t('chat.newChat') : thread.title}
                                                                                    isGenerating={generatingTitleThreadIds.has(thread.id)}
                                                                                    newTitle={titleGeneratedMap.get(thread.id)}
                                                                                    onAnimationComplete={() => clearTitleGenerated(thread.id)}
                                                                                />
                                                                            )}
                                                                        </div>
                                                                        {pendingApprovalCount > 0 && (
                                                                            <div className="truncate text-[10px] mt-0.5 text-primary/70 dark:text-primary/75">
                                                                                {pendingApprovalCount > 1
                                                                                    ? `${pendingApprovalCount} permission requests pending`
                                                                                    : 'Permission request pending'}
                                                                            </div>
                                                                        )}
                                                                    </div>
                                                                )}
                                                            </Button>
                                                            {!collapsed &&
                                                                (thread.isGenerating ? (
                                                                    <span className="absolute right-3 top-1/2 -translate-y-1/2 w-1.5 h-1.5 rounded-full bg-muted-foreground/60 animate-pulse" />
                                                                ) : (
                                                                    <button
                                                                        className="absolute cursor-pointer right-2 top-1/2 -translate-y-1/2 text-xs opacity-0 group-hover:opacity-100 transition-opacity"
                                                                        onClick={e => {
                                                                            e.stopPropagation();
                                                                            if (e.shiftKey) {
                                                                                handleThreadDelete(thread, isActive);
                                                                            } else {
                                                                                setDeleteConfirmThread({ thread, isActive });
                                                                            }
                                                                        }}
                                                                        title={t('common.delete')}
                                                                    >
                                                                        <CircleX size={14} />
                                                                    </button>
                                                                ))}
                                                        </>
                                                    )}
                                                </div>
                                            </ContextMenuTrigger>
                                            <ContextMenuContent className="w-48">
                                                <ContextMenuItem onClick={() => handleRenameClick(thread)} className="gap-2">
                                                    <Pencil size={14} />
                                                    {t('sidebar.contextMenu.rename')}
                                                </ContextMenuItem>
                                                <ContextMenuItem onClick={() => handleFavoriteToggle(thread)} className="gap-2">
                                                    <Star size={14} className={thread.isFavorited ? 'text-amber-500/50 fill-amber-500/50' : ''} />
                                                    {thread.isFavorited ? t('sidebar.contextMenu.unfavorite') : t('sidebar.contextMenu.favorite')}
                                                </ContextMenuItem>
                                                {thread.isFavorited && (
                                                    <ContextMenuItem onClick={() => handleFavoritePinToggle(thread)} className="gap-2">
                                                        <Star
                                                            size={14}
                                                            className={thread.isFavoritePinned ? 'text-amber-500 fill-amber-500' : 'text-muted-foreground'}
                                                        />
                                                        {thread.isFavoritePinned
                                                            ? t('sidebar.contextMenu.unpinFavorite')
                                                            : t('sidebar.contextMenu.pinFavorite')}
                                                    </ContextMenuItem>
                                                )}
                                                <ContextMenuSeparator />
                                                <ContextMenuItem onClick={() => enterSelectionMode(thread.id)} className="gap-2">
                                                    <CheckSquare size={14} />
                                                    {t('sidebar.contextMenu.selectMode')}
                                                </ContextMenuItem>
                                                <ContextMenuItem
                                                    onClick={() => setDeleteConfirmThread({ thread, isActive })}
                                                    className="gap-2 text-destructive focus:text-destructive"
                                                >
                                                    <Trash2 size={14} />
                                                    {t('sidebar.contextMenu.delete')}
                                                </ContextMenuItem>
                                            </ContextMenuContent>
                                        </ContextMenu>
                                    </div>
                                );
                            })}
                        </div>
                    )}
                </div>
                <div
                    className={cn(
                        'pointer-events-none absolute bottom-0 left-0 right-0 h-10 bg-gradient-to-t from-background dark:from-sidebar to-transparent z-20 transition-opacity duration-200',
                        canScrollDown ? 'opacity-100' : 'opacity-0'
                    )}
                />
            </div>

            {!collapsed && (
                <div className="p-2 flex items-center justify-between">
                    <Popover
                        open={isMoreMenuOpen}
                        onOpenChange={open => {
                            // Only allow closing (not opening) via onOpenChange
                            // This handles clicking outside to close
                            if (!open) {
                                if (moreMenuCloseTimerRef.current) {
                                    clearTimeout(moreMenuCloseTimerRef.current);
                                }
                                setIsMoreMenuOpen(false);
                            }
                        }}
                    >
                        <PopoverTrigger asChild>
                            <Button
                                variant="ghost"
                                size="sm"
                                className="p-0 justify-start"
                                onMouseEnter={() => {
                                    if (moreMenuCloseTimerRef.current) {
                                        clearTimeout(moreMenuCloseTimerRef.current);
                                        moreMenuCloseTimerRef.current = null;
                                    }
                                    setIsMoreMenuOpen(true);
                                }}
                                onClick={e => {
                                    e.preventDefault();
                                    e.stopPropagation();
                                }}
                            >
                                <MoreHorizontal size={14} />
                            </Button>
                        </PopoverTrigger>
                        <PopoverContent
                            side="top"
                            align="start"
                            className="w-auto min-w-[180px] max-w-[220px] p-1 flex flex-col gap-1"
                            onMouseEnter={() => {
                                if (moreMenuCloseTimerRef.current) {
                                    clearTimeout(moreMenuCloseTimerRef.current);
                                    moreMenuCloseTimerRef.current = null;
                                }
                            }}
                            onMouseLeave={() => {
                                moreMenuCloseTimerRef.current = window.setTimeout(() => {
                                    setIsMoreMenuOpen(false);
                                    moreMenuCloseTimerRef.current = null;
                                }, 300);
                            }}
                        >
                            <SidebarModeSwitcher />
                            <div className="h-px bg-border my-1" />
                            <PromptAppsMenuItems
                                onOpenManager={() => {
                                    setIsMoreMenuOpen(false);
                                    openManager();
                                }}
                                onRunApp={app => {
                                    setIsMoreMenuOpen(false);
                                    openRunner(app);
                                }}
                            />
                            <div className="h-px bg-border my-1" />
                            <Button
                                variant="ghost"
                                size="sm"
                                className="justify-start gap-2 px-2"
                                onClick={() => {
                                    setIsMoreMenuOpen(false);
                                    if (window.galleryWindow) {
                                        window.galleryWindow.open().catch(console.error);
                                    }
                                }}
                            >
                                <ImageIcon size={14} />
                                <span className="text-sm">{t('gallery.title')}</span>
                            </Button>
                            <Button
                                variant="ghost"
                                size="sm"
                                className="justify-start gap-2 px-2"
                                onClick={() => {
                                    setIsMoreMenuOpen(false);
                                    if (window.liveCodingWindow) {
                                        window.liveCodingWindow.open().catch(console.error);
                                    }
                                }}
                            >
                                <Music size={14} />
                                <span className="text-sm">{t('liveCoding.title')}</span>
                            </Button>
                            <Button
                                variant="ghost"
                                size="sm"
                                className="justify-start gap-2 px-2"
                                onClick={() => {
                                    setIsSettingsClicked(true);
                                    setTimeout(() => setIsSettingsClicked(false), 300);
                                    setIsMoreMenuOpen(false);
                                    if (window.settingsWindow) {
                                        window.settingsWindow.open().catch(console.error);
                                    }
                                }}
                            >
                                <Cog size={14} className={cn('transition-transform duration-300 ease-out', isSettingsClicked && 'rotate-90')} />
                                <span className="text-sm">{t('settings.title')}</span>
                            </Button>
                            <div className="h-px bg-border my-1" />
                            <Button
                                variant="ghost"
                                size="sm"
                                className="justify-start gap-2 px-2"
                                onClick={() => {
                                    const next = !showExternalThreads;
                                    setShowExternalThreads(next);
                                    localStorage.setItem('alma-show-external-threads', String(next));
                                    setIsMoreMenuOpen(false);
                                }}
                            >
                                <MessageSquare size={14} />
                                <span className="text-sm">{showExternalThreads ? 'Hide' : 'Show'} External Chats</span>
                            </Button>
                        </PopoverContent>
                    </Popover>

                    {/* Update Badge */}
                    {hasUpdate && (
                        <button
                            onClick={() => setIsUpdaterOpen(true)}
                            className={cn(
                                'flex items-center gap-1.5 px-2 py-1 rounded-md text-xs',
                                'bg-primary/15 hover:bg-primary/25',
                                'text-primary hover:text-primary',
                                'transition-colors duration-150'
                            )}
                            title={t('updater.updateAvailable')}
                        >
                            <ArrowUpCircle size={12} />
                            <span>{t('updater.badge')}</span>
                        </button>
                    )}
                </div>
            )}

            {!collapsed && (
                <div
                    className={cn(
                        'absolute top-0 right-0 w-1 h-full cursor-col-resize bg-transparent hover:bg-border/50 transition-colors z-20',
                        isResizing && 'bg-border'
                    )}
                    onMouseDown={handleMouseDown}
                />
            )}

            {/* Updater Dialog */}
            <UpdaterDialog open={isUpdaterOpen} onOpenChange={setIsUpdaterOpen} />

            <AlertDialog open={!!deleteConfirmThread} onOpenChange={open => !open && setDeleteConfirmThread(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('sidebar.deleteConfirm.title')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('sidebar.deleteConfirm.description')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleDeleteConfirm}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {t('common.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>

            {/* Batch delete confirmation dialog */}
            <AlertDialog open={batchDeleteConfirm} onOpenChange={setBatchDeleteConfirm}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('sidebar.batchDeleteConfirm.title')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('sidebar.batchDeleteConfirm.description', { count: selectedThreadIds.size })}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleBatchDelete}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {t('common.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
