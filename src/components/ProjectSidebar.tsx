import * as React from 'react';
import { SidebarSideToggle } from '@/components/herdr/SidebarSideToggle';
import { useNavigate, useLocation } from 'react-router-dom';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { newThreadDragProps, threadDragProps } from '@/lib/references/dragDrop';
import { ThreadSplitPartnerLine } from '@/components/ThreadSplitPartnerLine';
import {
    CheckSquare,
    ChevronDown,
    ChevronRight,
    ChevronUp,
    Copy,
    FolderOpen,
    FolderPlus,
    IdCard,
    MoreHorizontal,
    Pencil,
    Pin,
    Plus,
    Server,
    Star,
    Trash2,
    ArrowUpCircle,
    X,
} from 'lucide-react';
import { copyThreadId } from '@/lib/copyThreadId';
import { WorkingIndicator } from '@/components/WorkingIndicator';
import { usePromptAppsContext } from '@/contexts/PromptAppsContext';
import { useI18n, usePendingToolApprovalsByThread, usePendingUserQuestionsByThread, useSettings, useThreads, useWorkspaces } from '@/hooks';
import { useDoubleClickRenameGuard, useRenameOutsidePress } from '@/hooks/useInlineRename';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { useUnreadThreads } from '@/contexts/useUnreadThreads';
import { UpdaterDialog } from '@/components/UpdaterDialog';
import { isUpdateBadgeVisible, useSkippedUpdateVersion } from '@/lib/updateBadgeSkip';
import { PluginUpdatesBadge } from '@/components/PluginUpdatesBadge';
import { CrystalDock } from '@/components/crystal/CrystalDock';
import { SettingsWindowChip } from '@/components/SettingsWindowChip';
import { ProjectCardDialog } from '@/components/projects/ProjectCardDialog';
import type { AutoUpdateStatusPayload } from '@/types';
import { useSelfHealingVirtualizer } from '@/hooks/useSelfHealingVirtualizer';
import { MESSAGE_SMOKE_DURATION_MS } from '@/constants/animations';
import { UI_DENSITY_DEFAULT } from '@/lib/ui-appearance-defaults';
import { projectGlyph, workspaceDisplayName } from '@/lib/workspaceDisplay';
import type { ChatThread } from '@/lib/newChatThreads';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { ThreadTitle } from './ThreadTitle';
import { ThreadRowEndButton } from './ThreadRowEndButton';
import { Checkbox } from '@/components/ui/checkbox';
import {
    ContextMenu,
    ContextMenuContent,
    ContextMenuItem,
    ContextMenuSeparator,
    ContextMenuSub,
    ContextMenuSubContent,
    ContextMenuSubTrigger,
    ContextMenuTrigger,
} from '@/components/ui/context-menu';
import { ShareWithTeamMenuItem } from '@/components/team/ShareWithTeamMenuItem';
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
import { workspaceApiClient, type Workspace } from '@/services/workspaceApiClient';
import { chatApiClient } from '@/services/chatApiClient';
import { formatDistance } from 'date-fns';
import { ja, zhCN } from 'date-fns/locale';
import useSWR from 'swr';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
import { firstAvailableSidebarPinSlot } from '@/lib/sidebarPins';
import { sortProjectThreads } from '@/lib/projectThreadOrder';
import { useMinuteNow } from '@/hooks/useMinuteNow';

/** Windows 98 pixel folder (closed / open), replacing the letter chip under
 *  the win98 theme. Drawn with crisp rects — classic yellow. */
function Folder98({ open }: { open: boolean }) {
    return open ? (
        <svg className="w-[18px] h-[15px] flex-shrink-0" viewBox="0 0 18 15" shapeRendering="crispEdges" aria-hidden>
            <rect x="0" y="2" width="8" height="2" fill="#0a0a0a" />
            <rect x="1" y="3" width="6" height="1" fill="#fdf5a2" />
            <rect x="0" y="4" width="15" height="10" fill="#0a0a0a" />
            <rect x="1" y="5" width="13" height="8" fill="#fce97c" />
            <rect x="1" y="5" width="13" height="2" fill="#fdf5a2" />
            <rect x="3" y="7" width="14" height="7" fill="#0a0a0a" />
            <rect x="4" y="8" width="12" height="5" fill="#fdf5a2" />
        </svg>
    ) : (
        <svg className="w-[18px] h-[15px] flex-shrink-0" viewBox="0 0 18 15" shapeRendering="crispEdges" aria-hidden>
            <rect x="1" y="2" width="8" height="2" fill="#0a0a0a" />
            <rect x="2" y="3" width="6" height="1" fill="#fdf5a2" />
            <rect x="1" y="4" width="16" height="10" fill="#0a0a0a" />
            <rect x="2" y="5" width="14" height="8" fill="#fce97c" />
            <rect x="2" y="5" width="14" height="2" fill="#fdf5a2" />
        </svg>
    );
}

interface DiffStats {
    additions: number;
    deletions: number;
    filesChanged: number;
}

// Component to display diff stats badge (memoized).
//
// Each MOUNTED row fetches its own stats. The list is virtualized, so that is a
// few dozen requests, cached per thread by SWR. The previous design fetched
// stats for EVERY thread in the sidebar from one batch hook (one HTTP request
// per thread, three at a time, re-run every 2 minutes): on a 3.6k-thread
// profile that was ~35 requests/s to the API server for minutes at a time —
// starving the main process and, through the renderer's fetch instrumentation,
// eating ~5% of the main thread while the user was scrolling a chat.
const DiffStatsBadge = React.memo(function DiffStatsBadge({ threadId }: { threadId: string }) {
    const { data: stats } = useSWR<DiffStats>(['thread-diff-stats', threadId], () => chatApiClient.getThreadDiffStats(threadId), {
        revalidateOnFocus: false,
        dedupingInterval: 60000, // 1 minute deduping
        refreshInterval: 120000, // Refresh every 2 minutes (only while the row is mounted)
        shouldRetryOnError: false,
    });

    if (!stats || (stats.additions === 0 && stats.deletions === 0)) {
        return null;
    }

    return (
        <span className="inline-flex items-center gap-0.5 text-[9.5px] ml-auto tabular-nums tracking-wide">
            {stats.additions > 0 && <span className="text-emerald-600/60 dark:text-emerald-400/50 font-medium">+{stats.additions}</span>}
            {stats.additions > 0 && stats.deletions > 0 && <span className="text-muted-foreground/30">/</span>}
            {stats.deletions > 0 && <span className="text-rose-600/50 dark:text-rose-400/40 font-medium">-{stats.deletions}</span>}
        </span>
    );
});

const MergedThreadBadge = React.memo(function MergedThreadBadge({ title }: { title: string }) {
    return (
        <span className="inline-flex flex-shrink-0" title={title}>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" className="text-violet-500/60 dark:text-violet-400/55">
                <circle cx="8" cy="3.5" r="1.6" stroke="currentColor" strokeWidth="1.3" />
                <circle cx="8" cy="12.5" r="1.6" stroke="currentColor" strokeWidth="1.3" />
                <path d="M8 5.1V10.9" stroke="currentColor" strokeWidth="1.3" />
                <path d="M12.5 5.1C12.5 7.5 10 8 8 8" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                <circle cx="12.5" cy="3.5" r="1.6" stroke="currentColor" strokeWidth="1.3" />
            </svg>
        </span>
    );
});

interface ProjectSidebarProps {
    className?: string;
    collapsed?: boolean;
    onToggle?: () => void;
    width?: number;
    onWidthChange?: (width: number) => void;
    onResizingChange?: (isResizing: boolean) => void;
    /** Divider double-click: restore the default width. */
    onResetWidth?: () => void;
    minWidth?: number;
    maxWidth?: number;
}

interface ProjectGroup {
    workspace: Workspace | null;
    threads: ChatThread[];
}

// Virtual list item types for flattened rendering
type VirtualItem =
    | { type: 'group-header'; workspaceId: string; workspace: Workspace | null }
    | { type: 'group-empty'; workspaceId: string }
    | { type: 'group-more'; workspaceId: string; hiddenCount: number; revealed: boolean }
    | { type: 'thread'; thread: ChatThread; workspaceId: string; indexInGroup: number };
const PROJECT_GROUP_HEADER_HEIGHT = 34;
const PROJECT_EMPTY_ROW_HEIGHT = 28;
const PROJECT_THREAD_ROW_HEIGHT = 42;
// An expanded project lists only its most recent threads; the rest fold into a
// "show all" row (Discord request: a project with dozens of threads pushed
// every other project off the screen). The row is the last one before the
// next header so the cut is visible, and reveal is per project, per session.
const PROJECT_RECENT_THREAD_LIMIT = 5;

/** Which projects are listed in full, kept across remounts for the session. */
let sessionRevealedProjects = new Set<string>();

/** A card proposal from Alma that the person has not accepted or dismissed yet. */
function hasPendingCardProposal(workspace: Workspace): boolean {
    if (!workspace.projectCard) return false;
    try {
        return Boolean((JSON.parse(workspace.projectCard) as { proposal?: unknown }).proposal);
    } catch {
        // A malformed card has nothing to review.
        return false;
    }
}

export function ProjectSidebar({
    className,
    collapsed = false,
    width,
    onWidthChange,
    onResizingChange,
    onResetWidth,
    minWidth = 200,
    maxWidth = 400,
}: ProjectSidebarProps) {
    const isWin98Theme = useIsWin98Theme();
    const { t, getCurrentLanguage } = useI18n();
    const dateLocale = getCurrentLanguage();
    const relativeNow = useMinuteNow();
    const navigate = useNavigate();
    const location = useLocation();
    const { settings, updateSettings } = useSettings();
    // Layout density (Compact/Comfortable/Spacious). The global [data-slot=button] density
    // rule in index.css changes each thread-row button's height, but the virtualizer keeps
    // its per-key measurement cache, so switching density leaves stale gaps between rows
    // until they remount. We fold density into the virtual row keys below so a density
    // change remounts the rows and forces a fresh measure — same effect the user otherwise
    // gets by collapsing/re-expanding a group.
    const density = settings?.ui?.density ?? UI_DENSITY_DEFAULT;
    const [showExternalThreads, setShowExternalThreads] = useState(() => localStorage.getItem('alma-show-external-threads') === 'true');
    const { threads, highlightedThread, deleteThread, generatingTitleThreadIds, titleGeneratedMap, clearTitleGenerated, mutate } =
        useThreads(showExternalThreads);
    const { workspaces: listedWorkspaces, mutate: mutateWorkspaces } = useWorkspaces({ includeWorktrees: true, includeArchived: true });
    // A deleted project that still had threads is archived: it and its worktrees
    // leave the sidebar, and so do their threads (they come back when the folder
    // is added as a project again).
    const { workspaces, hiddenWorkspaceIds } = useMemo(() => {
        const byId = new Map(listedWorkspaces.map(ws => [ws.id, ws]));
        const isArchived = (ws: Workspace | undefined, depth = 0): boolean =>
            !!ws && (!!ws.archivedAt || (!!ws.parentWorkspaceId && depth < 8 && isArchived(byId.get(ws.parentWorkspaceId), depth + 1)));
        const hidden = new Set(listedWorkspaces.filter(ws => isArchived(ws)).map(ws => ws.id));
        return { workspaces: listedWorkspaces.filter(ws => !hidden.has(ws.id)), hiddenWorkspaceIds: hidden };
    }, [listedWorkspaces]);
    const { openManager } = usePromptAppsContext();
    const { unreadIds } = useUnreadThreads();
    const [isResizing, setIsResizing] = useState(false);
    const [startX, setStartX] = useState(0);
    const [startWidth, setStartWidth] = useState(0);
    const moreButtonRef = useRef<HTMLButtonElement>(null);
    const [isMoreMenuOpen, setIsMoreMenuOpen] = useState(false);
    const sidebarRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!window.moreMenu?.onState) return;
        return window.moreMenu.onState(state => setIsMoreMenuOpen(state === 'open'));
    }, []);

    useEffect(() => {
        if (!window.moreMenu?.onAction) return;
        return window.moreMenu.onAction(({ action, payload }) => {
            if (action === 'toggle-external-threads') {
                const next = typeof payload === 'boolean' ? payload : !showExternalThreads;
                setShowExternalThreads(next);
                localStorage.setItem('alma-show-external-threads', String(next));
            } else if (action === 'open-prompt-apps-manager') {
                openManager();
            }
        });
    }, [openManager, showExternalThreads]);

    const openMoreMenu = useCallback(() => {
        const btn = moreButtonRef.current;
        if (!btn || !window.moreMenu) return;
        const r = btn.getBoundingClientRect();
        window.moreMenu.open({
            clientRect: { x: r.left, y: r.top, width: r.width, height: r.height },
            showExternalThreads,
        });
    }, [showExternalThreads]);
    const listParentRef = useRef<HTMLDivElement>(null);
    const [deletingThreadIds, setDeletingThreadIds] = useState<Set<string>>(new Set());
    const [removedThreadIds, setRemovedThreadIds] = useState<Set<string>>(new Set());
    const deletionSnapshotsRef = useRef<Map<string, { thread: ChatThread; index: number; wasActive: boolean }>>(new Map());
    const deletionTimersRef = useRef<Record<string, number>>({});
    const previousThreadsRef = useRef<ChatThread[]>([]);
    const animationCompletedIdsRef = useRef<Set<string>>(new Set());
    const threadsRef = useRef(threads);
    threadsRef.current = threads;

    // Collapsed state for project groups
    // Project card dialog: the project's stable entry (brief/focus/resume…).
    const [cardWorkspace, setCardWorkspace] = useState<Workspace | null>(null);

    const [collapsedProjects, setCollapsedProjects] = useState<Set<string>>(() => {
        // Initialize from settings or empty set
        const saved = settings?.ui?.projectSidebarSections;
        if (saved) {
            return new Set(
                Object.entries(saved)
                    .filter(([, collapsed]) => collapsed)
                    .map(([id]) => id)
            );
        }
        return new Set();
    });

    // Persisting to settings inside a setCollapsedProjects updater runs
    // updateSettings' optimistic SWR mutate during the render phase (React:
    // "Cannot update ConditionalPostHogProvider while rendering
    // ProjectSidebar"), so updaters only mark this ref and the effect below
    // saves after commit.
    const collapsedProjectsDirtyRef = useRef(false);

    useEffect(() => {
        if (!collapsedProjectsDirtyRef.current) return;
        if (!settings?.ui) return;
        collapsedProjectsDirtyRef.current = false;
        // Expanded projects are saved as false, not left out: the server
        // deep-merges settings, so a dropped key kept its old `true` and every
        // project ever collapsed came back collapsed on the next mount, after a
        // visit to herdr for one (Discord: Been).
        const sections: Record<string, boolean> = {};
        for (const id of Object.keys(settings.ui.projectSidebarSections ?? {})) sections[id] = false;
        collapsedProjects.forEach(id => {
            sections[id] = true;
        });
        void updateSettings({
            ui: {
                ...settings.ui,
                projectSidebarSections: sections,
            },
        });
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [collapsedProjects, settings?.ui]);

    // Platform detection for conditional styling
    const { isMac } = usePlatformContext();

    // Delete confirmation state
    const [deleteConfirmThread, setDeleteConfirmThread] = useState<{ thread: ChatThread; isActive: boolean } | null>(null);
    const [deleteConfirmWorkspace, setDeleteConfirmWorkspace] = useState<{ workspace: Workspace; threadCount: number } | null>(null);

    // Inline rename state
    const [editingThreadId, setEditingThreadId] = useState<string | null>(null);
    const [editingTitle, setEditingTitle] = useState('');
    const renameInputRef = useRef<HTMLInputElement>(null);
    const isRenameFocusedRef = useRef(false);

    // Selection mode state
    const [isSelectionMode, setIsSelectionMode] = useState(false);
    const [selectedThreadIds, setSelectedThreadIds] = useState<Set<string>>(new Set());
    const [, setLastSelectedIndex] = useState<number | null>(null);
    const [batchDeleteConfirm, setBatchDeleteConfirm] = useState(false);
    const [draggedProjectId, setDraggedProjectId] = useState<string | null>(null);
    const [localProjectOrder, setLocalProjectOrder] = useState<string[] | null>(null);
    const isProjectDraggingRef = useRef(false);
    const initialProjectOrderRef = useRef<string[]>([]);
    const [isDroppingProject, setIsDroppingProject] = useState(false);

    // Auto-update state
    const [updateStatus, setUpdateStatus] = useState<AutoUpdateStatusPayload | null>(null);
    const [isUpdaterOpen, setIsUpdaterOpen] = useState(false);

    // Scroll state for gradient indicators
    const [canScrollUp, setCanScrollUp] = useState(false);
    const [canScrollDown, setCanScrollDown] = useState(false);
    const [stickyHeader, setStickyHeader] = useState<{ workspaceId: string; workspace: Workspace | null } | null>(null);
    const [pinnedSectionCollapsed, setPinnedSectionCollapsed] = useState(() => localStorage.getItem('alma-project-sidebar-pins-collapsed') === 'true');
    const [pinUpdatingThreadIds, setPinUpdatingThreadIds] = useState<Set<string>>(new Set());
    const pinUpdatesInFlightRef = useRef<Set<string>>(new Set());
    const pendingToolApprovalsByThread = usePendingToolApprovalsByThread();
    const pendingUserQuestionsByThread = usePendingUserQuestionsByThread();

    const pinnedThreads = useMemo(
        () =>
            threads
                .filter(thread => typeof thread.sidebarPinSlot === 'number' && thread.sidebarPinSlot >= 1 && thread.sidebarPinSlot <= 3)
                .sort((a, b) => (a.sidebarPinSlot ?? 0) - (b.sidebarPinSlot ?? 0)),
        [threads]
    );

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

    const skippedUpdateVersion = useSkippedUpdateVersion();
    const hasUpdate = isUpdateBadgeVisible(updateStatus, skippedUpdateVersion);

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
                if (animationCompletedIdsRef.current.has(id)) return;
                // Gone from the server list: nothing left to hide. Back in the
                // list after its exit finished (the external-threads filter was
                // flipped off and on again): it is a live thread, show it.
                if (!threadIdSet.has(id) || !deletingThreadIds.has(id)) {
                    next.delete(id);
                    changed = true;
                }
            });
            return changed ? next : prev;
        });
    }, [threads, deletingThreadIds]);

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
            if (!currentIds.has(thread.id) && !deletingThreadIds.has(thread.id) && !animationCompletedIdsRef.current.has(thread.id)) {
                markThreadDeleting(thread, index);
            }
        });
    }, [threads, deletingThreadIds, markThreadDeleting]);

    const handleThreadDelete = useCallback(
        (thread: ChatThread, isActive: boolean) => {
            const currentThreads = threadsRef.current;
            const fallbackIndex = currentThreads.findIndex(item => item.id === thread.id);

            const threadElement = document.querySelector(`[data-thread-id="${thread.id}"]`);
            if (threadElement) {
                animationCompletedIdsRef.current.add(thread.id);
                markThreadDeleting(thread, fallbackIndex >= 0 ? fallbackIndex : undefined, isActive);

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

                deleteThread(thread.id, false).catch(error => {
                    console.error('Failed to delete thread:', error);
                });
            } else {
                markThreadDeleting(thread, fallbackIndex >= 0 ? fallbackIndex : undefined, isActive);
                deleteThread(thread.id, false).catch(error => {
                    console.error('Failed to delete thread:', error);
                });
            }

            if (isActive) {
                setTimeout(() => {
                    navigate('/');
                }, MESSAGE_SMOKE_DURATION_MS);
            }
        },
        [deleteThread, markThreadDeleting, navigate]
    );

    // Handle delete confirmation
    const handleDeleteConfirm = useCallback(() => {
        if (deleteConfirmThread) {
            handleThreadDelete(deleteConfirmThread.thread, deleteConfirmThread.isActive);
            setDeleteConfirmThread(null);
        }
    }, [deleteConfirmThread, handleThreadDelete]);

    const handleDeleteWorkspaceConfirm = useCallback(async () => {
        if (!deleteConfirmWorkspace) return;
        const { workspace } = deleteConfirmWorkspace;
        setDeleteConfirmWorkspace(null);
        try {
            await workspaceApiClient.deleteWorkspace(workspace.id);
        } catch (error) {
            // The project stays in the list; say why instead of failing silently.
            console.error('Failed to delete workspace:', error);
            toast.error(t('workspace.deleteFailed'), { description: error instanceof Error ? error.message : undefined });
        }
        // The server broadcasts workspace_deleted and thread_updated for the moved
        // threads; refetch as well so this window never waits on the socket.
        void mutateWorkspaces();
        void mutate();
    }, [deleteConfirmWorkspace, mutate, mutateWorkspaces, t]);

    // Rename handlers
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

    useRenameOutsidePress(!!editingThreadId, renameInputRef, () => void handleRenameSubmit());
    const { noteClick: noteRenameClick, allowsRename: allowsDoubleClickRename } = useDoubleClickRenameGuard();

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
                    const maxOrder = threads.reduce((max, t) => {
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
        [mutate, threads]
    );

    const updateSidebarPin = useCallback(
        async (thread: ChatThread, slot: number | null) => {
            if (pinUpdatesInFlightRef.current.has(thread.id)) return;
            pinUpdatesInFlightRef.current.add(thread.id);
            setPinUpdatingThreadIds(prev => new Set(prev).add(thread.id));
            try {
                await chatApiClient.setThreadSidebarPin(thread.id, slot);
                await mutate();
            } catch (error) {
                console.error('Failed to update sidebar pin:', error);
            } finally {
                pinUpdatesInFlightRef.current.delete(thread.id);
                setPinUpdatingThreadIds(prev => {
                    const next = new Set(prev);
                    next.delete(thread.id);
                    return next;
                });
            }
        },
        [mutate]
    );

    const handleSidebarPinClick = useCallback(
        (thread: ChatThread) => {
            if (thread.sidebarPinSlot) {
                void updateSidebarPin(thread, null);
                return;
            }
            const availableSlot = firstAvailableSidebarPinSlot(pinnedThreads.map(item => item.sidebarPinSlot));
            if (availableSlot !== null) {
                void updateSidebarPin(thread, availableSlot);
            }
        },
        [pinnedThreads, updateSidebarPin]
    );

    const togglePinnedSection = useCallback(() => {
        setPinnedSectionCollapsed(previous => {
            const next = !previous;
            localStorage.setItem('alma-project-sidebar-pins-collapsed', String(next));
            return next;
        });
    }, []);

    // Enter selection mode
    const enterSelectionMode = useCallback((threadId: string) => {
        setIsSelectionMode(true);
        setSelectedThreadIds(new Set([threadId]));
    }, []);

    // Handle selection toggle
    const handleSelectionToggle = useCallback((thread: ChatThread) => {
        setSelectedThreadIds(prev => {
            const next = new Set(prev);
            if (next.has(thread.id)) {
                next.delete(thread.id);
            } else {
                next.add(thread.id);
            }
            return next;
        });
    }, []);

    // Handle batch delete
    const handleBatchDelete = useCallback(() => {
        selectedThreadIds.forEach(threadId => {
            const thread = threads.find(t => t.id === threadId);
            if (thread) {
                const isActive = location.pathname === `/chat/${thread.id}`;
                handleThreadDelete(thread, isActive);
            }
        });
        setIsSelectionMode(false);
        setSelectedThreadIds(new Set());
        setLastSelectedIndex(null);
        setBatchDeleteConfirm(false);
    }, [selectedThreadIds, threads, location.pathname, handleThreadDelete]);

    // Track editing state in a ref so onBlur timeout can check the latest value
    const editingThreadIdRef = useRef<string | null>(null);
    editingThreadIdRef.current = editingThreadId;

    // Focus rename input when editing starts
    useEffect(() => {
        if (editingThreadId) {
            isRenameFocusedRef.current = false;
            // Use rAF + setTimeout to ensure DOM is updated by virtualizer and context menu focus restore is complete
            const raf = requestAnimationFrame(() => {
                setTimeout(() => {
                    if (renameInputRef.current) {
                        renameInputRef.current.focus();
                        renameInputRef.current.select();
                        // Mark focus as established after a small delay
                        setTimeout(() => {
                            isRenameFocusedRef.current = true;
                        }, 50);
                    }
                }, 0);
            });
            return () => cancelAnimationFrame(raf);
        }
    }, [editingThreadId]);

    // Toggle project collapse
    // The group the user just expanded, so its rows play a staggered entrance
    // animation. The virtualized list inserts rows instantly (no height
    // animation is possible), so the entrance animation is what makes
    // expanding feel smooth instead of an abrupt pop-in.
    const recentlyExpandedRef = useRef<{ id: string; at: number } | null>(null);

    // Collapse is two-phase: rows can't height-animate out of a virtualized
    // list, so we first play an exit animation on the group's rows (they stay
    // in the list, marked by collapsingGroup), then actually remove them.
    const [collapsingGroup, setCollapsingGroup] = useState<string | null>(null);
    const collapseTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const PROJECT_COLLAPSE_EXIT_MS = 260;

    const applyCollapsedChange = useCallback((mutate: (next: Set<string>) => void) => {
        collapsedProjectsDirtyRef.current = true;
        setCollapsedProjects(prev => {
            const next = new Set(prev);
            mutate(next);
            return next;
        });
    }, []);

    const toggleProjectCollapse = useCallback(
        (workspaceId: string) => {
            // Re-click while this group's exit animation is playing → cancel the collapse
            if (collapsingGroup === workspaceId) {
                if (collapseTimerRef.current) {
                    clearTimeout(collapseTimerRef.current);
                    collapseTimerRef.current = null;
                }
                setCollapsingGroup(null);
                return;
            }
            // A different group is mid-collapse → flush it immediately
            if (collapsingGroup) {
                if (collapseTimerRef.current) {
                    clearTimeout(collapseTimerRef.current);
                    collapseTimerRef.current = null;
                }
                const flushId = collapsingGroup;
                setCollapsingGroup(null);
                applyCollapsedChange(next => next.add(flushId));
            }

            if (collapsedProjects.has(workspaceId)) {
                // Expand: immediate, rows play the entrance animation
                recentlyExpandedRef.current = { id: workspaceId, at: Date.now() };
                applyCollapsedChange(next => next.delete(workspaceId));
            } else {
                // Collapse: play the exit animation first, then remove the rows
                setCollapsingGroup(workspaceId);
                collapseTimerRef.current = setTimeout(() => {
                    collapseTimerRef.current = null;
                    setCollapsingGroup(null);
                    applyCollapsedChange(next => next.add(workspaceId));
                }, PROJECT_COLLAPSE_EXIT_MS);
            }
        },
        [collapsingGroup, collapsedProjects, applyCollapsedChange]
    );

    // Create new thread in workspace
    const handleNewThreadInWorkspace = useCallback(
        async (workspaceId: string | null) => {
            try {
                // Auto-expand the group if it's collapsed
                const groupId = workspaceId ?? '__uncategorized__';
                if (collapsedProjects.has(groupId)) {
                    applyCollapsedChange(next => next.delete(groupId));
                }

                // Create the thread inside the project directly so the server can
                // seed it with the project's run defaults (model / thinking effort).
                const thread = await chatThreadManager.createThread(undefined, undefined, undefined, workspaceId ?? undefined);
                // Optimistically update SWR cache so the new thread appears
                // instantly. Dedupe by id: the WebSocket `thread_updated`
                // event from updateThread() above may have already inserted
                // this thread into the cache via useThreads.ts's listener,
                // so an unconditional prepend would briefly show a duplicate
                // until the 300ms debouncedMutate refetch reconciles.
                await mutate(
                    (currentThreads: ChatThread[] | undefined) => {
                        if (!currentThreads) return [thread];
                        if (currentThreads.some(t => t.id === thread.id)) {
                            return [thread, ...currentThreads.filter(t => t.id !== thread.id)];
                        }
                        return [thread, ...currentThreads];
                    },
                    { revalidate: false }
                );
                navigate(`/chat/${thread.id}`);
                // Trigger highlight animation after navigation completes and new components mount
                setTimeout(() => {
                    chatThreadManager.focusThread(thread.id);
                }, 100);
            } catch (error) {
                console.error('Failed to create thread:', error);
            }
        },
        [navigate, collapsedProjects, applyCollapsedChange, mutate]
    );

    const workspaceById = useMemo(() => {
        const map = new Map<string, Workspace>();
        workspaces.forEach(ws => map.set(ws.id, ws));
        return map;
    }, [workspaces]);

    // Group threads by workspace (with worktrees grouped under parent)
    const baseProjectGroups = useMemo(() => {
        const renderedThreads = threads.filter(thread => !removedThreadIds.has(thread.id) && !animationCompletedIdsRef.current.has(thread.id));

        // Add deleting threads back
        if (deletingThreadIds.size > 0) {
            const pending = Array.from(deletionSnapshotsRef.current.values())
                .filter(snapshot => deletingThreadIds.has(snapshot.thread.id))
                .sort((a, b) => (a.index ?? 0) - (b.index ?? 0));

            pending.forEach(({ thread }) => {
                if (!renderedThreads.some(item => item.id === thread.id)) {
                    renderedThreads.push(thread);
                }
            });
        }

        // Create workspace lookup map
        const workspaceMap = workspaceById;

        // Helper function to get root parent workspace ID
        // Worktrees have parentWorkspaceId pointing to their parent
        const getRootWorkspaceId = (wsId: string): string => {
            const ws = workspaceMap.get(wsId);
            if (!ws) return wsId;
            if (!ws.parentWorkspaceId) return wsId;
            // Recurse to find root (in case of nested worktrees)
            return getRootWorkspaceId(ws.parentWorkspaceId);
        };

        // Group threads by root parent workspace
        const groups = new Map<string, ProjectGroup>();

        // Initialize with "Uncategorized" group
        groups.set('__uncategorized__', { workspace: null, threads: [] });

        renderedThreads.forEach(thread => {
            if (thread.workspaceId && hiddenWorkspaceIds.has(thread.workspaceId)) return;
            // If thread has no workspaceId or workspace doesn't exist, treat as uncategorized
            const workspace = thread.workspaceId ? (workspaceMap.get(thread.workspaceId) ?? null) : null;
            if (!workspace) {
                groups.get('__uncategorized__')!.threads.push(thread);
                return;
            }

            // Get root parent workspace ID (for worktrees, this resolves to the parent project)
            const rootWsId = getRootWorkspaceId(thread.workspaceId!);
            const rootWorkspace = workspaceMap.get(rootWsId) ?? workspace;

            if (!groups.has(rootWsId)) {
                groups.set(rootWsId, { workspace: rootWorkspace, threads: [] });
            }
            groups.get(rootWsId)!.threads.push(thread);
        });

        // Add empty groups for workspaces that have no threads yet
        // (exclude temporary workspaces and worktrees)
        workspaces.forEach(ws => {
            if (ws.isTemporary || ws.isWorktree) return;
            const rootId = getRootWorkspaceId(ws.id);
            if (rootId !== ws.id) return; // Skip non-root workspaces
            if (!groups.has(ws.id)) {
                groups.set(ws.id, { workspace: ws, threads: [] });
            }
        });

        // Sort threads within each group by updatedAt; inside a project,
        // favorited threads come first (a star pins within its project).
        groups.forEach(group => {
            if (group.workspace) {
                group.threads = sortProjectThreads(group.threads);
            } else {
                group.threads.sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime());
            }
        });

        // Convert to array and sort by workspace name (uncategorized at end)
        const result: ProjectGroup[] = [];
        const uncategorized = groups.get('__uncategorized__');
        groups.delete('__uncategorized__');

        // Sort workspaces by name
        const sortedGroups = Array.from(groups.values()).sort((a, b) => {
            const nameA = a.workspace?.name ?? '';
            const nameB = b.workspace?.name ?? '';
            return nameA.localeCompare(nameB);
        });

        result.push(...sortedGroups);

        // Add uncategorized at the end if it has threads
        if (uncategorized && uncategorized.threads.length > 0) {
            result.push(uncategorized);
        }

        return result;
    }, [threads, workspaces, workspaceById, hiddenWorkspaceIds, removedThreadIds, deletingThreadIds]);

    const projectGroups = useMemo(() => {
        const order = localProjectOrder ?? settings?.ui?.projectSidebarOrder ?? [];
        if (order.length === 0) return baseProjectGroups;

        const priorityMap = new Map(order.map((id, index) => [id, index]));
        return [...baseProjectGroups].sort((a, b) => {
            const idA = a.workspace?.id ?? '__uncategorized__';
            const idB = b.workspace?.id ?? '__uncategorized__';
            const rankA = priorityMap.get(idA);
            const rankB = priorityMap.get(idB);

            if (rankA !== undefined && rankB !== undefined) return rankA - rankB;
            if (rankA !== undefined) return -1;
            if (rankB !== undefined) return 1;
            return 0;
        });
    }, [baseProjectGroups, localProjectOrder, settings?.ui?.projectSidebarOrder]);

    // Projects the user asked to list in full. Session-only on purpose: the
    // fold is the resting state, a reveal is a moment of looking. It lives
    // outside the component because going to herdr unmounts this sidebar, and
    // coming back must not fold every project up again (Discord: Been).
    const [revealedProjects, setRevealedProjects] = useState<Set<string>>(() => sessionRevealedProjects);
    const toggleProjectRevealed = useCallback((workspaceId: string) => {
        setRevealedProjects(prev => {
            const next = new Set(prev);
            if (next.has(workspaceId)) next.delete(workspaceId);
            else next.add(workspaceId);
            sessionRevealedProjects = next;
            return next;
        });
    }, []);
    const activeThreadId = location.pathname.match(/^\/chat\/([^/]+)/)?.[1] ?? null;

    // Flatten project groups into a single list for virtualization
    const virtualItems = useMemo(() => {
        const items: VirtualItem[] = [];
        projectGroups.forEach(group => {
            const workspaceId = group.workspace?.id ?? '__uncategorized__';
            const isCollapsed = collapsedProjects.has(workspaceId);

            // Add group header
            items.push({ type: 'group-header', workspaceId, workspace: group.workspace });

            // Add threads if not collapsed
            if (!isCollapsed) {
                if (group.threads.length === 0) {
                    items.push({ type: 'group-empty', workspaceId });
                } else {
                    const revealed = revealedProjects.has(workspaceId);
                    const folds = group.threads.length > PROJECT_RECENT_THREAD_LIMIT;
                    if (folds && !revealed) {
                        group.threads.slice(0, PROJECT_RECENT_THREAD_LIMIT).forEach((thread, indexInGroup) => {
                            items.push({ type: 'thread', thread, workspaceId, indexInGroup });
                        });
                        // The open thread is never folded away: an old thread
                        // (search, a link, history) sits under the recent ones
                        // so the highlighted row is on screen. It used to force
                        // the whole project open instead, which left "Show recent
                        // only" doing nothing for as long as that thread was open.
                        const activeIndex = activeThreadId ? group.threads.findIndex(thread => thread.id === activeThreadId) : -1;
                        const pinsActive = activeIndex >= PROJECT_RECENT_THREAD_LIMIT;
                        if (pinsActive) {
                            items.push({ type: 'thread', thread: group.threads[activeIndex], workspaceId, indexInGroup: activeIndex });
                        }
                        const hiddenCount = group.threads.length - PROJECT_RECENT_THREAD_LIMIT - (pinsActive ? 1 : 0);
                        items.push({ type: 'group-more', workspaceId, hiddenCount, revealed });
                    } else {
                        group.threads.forEach((thread, indexInGroup) => {
                            items.push({ type: 'thread', thread, workspaceId, indexInGroup });
                        });
                        if (folds) {
                            items.push({ type: 'group-more', workspaceId, hiddenCount: group.threads.length - PROJECT_RECENT_THREAD_LIMIT, revealed });
                        }
                    }
                }
            }
        });
        return items;
    }, [projectGroups, collapsedProjects, revealedProjects, activeThreadId]);

    const groupThreadCounts = useMemo(() => {
        const counts = new Map<string, number>();
        projectGroups.forEach(group => {
            counts.set(group.workspace?.id ?? '__uncategorized__', group.threads.length);
        });
        return counts;
    }, [projectGroups]);

    // Width of the widest group count, in the badge's own digits (`ch` of a
    // tabular-nums font is one digit) plus the badge's horizontal padding.
    const countSlotStyle = useMemo(() => {
        let digits = 1;
        groupThreadCounts.forEach(count => {
            digits = Math.max(digits, String(count).length);
        });
        // Never narrower than the two 18px hover buttons and their 4px gap.
        return { minWidth: `max(calc(${digits}ch + 12px), 40px)` };
    }, [groupThreadCounts]);

    const projectSummary = useMemo(
        () => ({
            projectCount: projectGroups.filter(group => group.workspace).length,
            threadCount: projectGroups.reduce((total, group) => total + group.threads.length, 0),
        }),
        [projectGroups]
    );

    // Workspace groups that contain at least one unread completed thread, so a
    // collapsed group header can surface the unread "blue dot" reminder.
    const groupsWithUnread = useMemo(() => {
        const set = new Set<string>();
        if (unreadIds.size === 0) return set;
        projectGroups.forEach(group => {
            const workspaceId = group.workspace?.id ?? '__uncategorized__';
            if (group.threads.some(thread => !thread.isGenerating && unreadIds.has(thread.id))) {
                set.add(workspaceId);
            }
        });
        return set;
    }, [projectGroups, unreadIds]);

    // Workspace groups that contain at least one actively-generating thread, so a
    // collapsed group header can surface the "working" spinner without expanding.
    const groupsWithWorking = useMemo(() => {
        const set = new Set<string>();
        projectGroups.forEach(group => {
            const workspaceId = group.workspace?.id ?? '__uncategorized__';
            if (group.threads.some(thread => thread.isGenerating)) {
                set.add(workspaceId);
            }
        });
        return set;
    }, [projectGroups]);

    const currentProjectOrderIds = useMemo(() => {
        return projectGroups.map(group => group.workspace?.id ?? '__uncategorized__');
    }, [projectGroups]);

    const persistProjectOrder = useCallback(
        (nextOrder: string[]) => {
            if (!settings?.ui) return;
            void updateSettings({
                ui: {
                    ...settings.ui,
                    projectSidebarOrder: nextOrder,
                },
            });
        },
        [settings?.ui, updateSettings]
    );

    const finalizeProjectDrag = useCallback(() => {
        if (!isProjectDraggingRef.current) return;

        const nextOrder = localProjectOrder ?? currentProjectOrderIds;
        const orderChanged = initialProjectOrderRef.current.join('|') !== nextOrder.join('|');

        if (orderChanged) {
            persistProjectOrder(nextOrder);
        }

        isProjectDraggingRef.current = false;
        initialProjectOrderRef.current = [];
        setDraggedProjectId(null);
        setLocalProjectOrder(null);
    }, [currentProjectOrderIds, localProjectOrder, persistProjectOrder]);

    const handleProjectDragStart = useCallback(
        (e: React.DragEvent, workspaceId: string) => {
            isProjectDraggingRef.current = true;
            const baseOrder = currentProjectOrderIds;
            initialProjectOrderRef.current = baseOrder;
            setLocalProjectOrder(baseOrder);
            setDraggedProjectId(workspaceId);
            e.dataTransfer.effectAllowed = 'move';
            e.dataTransfer.setData('text/plain', workspaceId);
        },
        [currentProjectOrderIds]
    );

    const handleProjectDragOver = useCallback(
        (e: React.DragEvent, targetWorkspaceId: string) => {
            e.preventDefault();
            e.dataTransfer.dropEffect = 'move';
            if (!draggedProjectId) return;

            setLocalProjectOrder(prevOrder => {
                const currentOrder = prevOrder ?? currentProjectOrderIds;
                const from = currentOrder.indexOf(draggedProjectId);
                const to = currentOrder.indexOf(targetWorkspaceId);
                if (from === -1 || to === -1 || from === to) return currentOrder;
                const nextOrder = [...currentOrder];
                const [moved] = nextOrder.splice(from, 1);
                nextOrder.splice(to, 0, moved);
                return nextOrder;
            });
        },
        [currentProjectOrderIds, draggedProjectId]
    );

    const handleProjectDrop = useCallback(
        (e: React.DragEvent) => {
            e.preventDefault();
            finalizeProjectDrag();
        },
        [finalizeProjectDrag]
    );

    const handleProjectDragEnd = useCallback(() => {
        finalizeProjectDrag();
    }, [finalizeProjectDrag]);

    // Add project via native directory picker
    const handleAddProject = useCallback(async () => {
        if (typeof window === 'undefined' || !window.selectDirectory) return;
        try {
            const selectedPath = await window.selectDirectory();
            if (!selectedPath) return;
            try {
                await workspaceApiClient.createWorkspace({
                    path: selectedPath,
                    name: selectedPath.split(/[/\\]/).filter(Boolean).pop() || selectedPath,
                });
            } catch (error: unknown) {
                if (!(error instanceof Error && error.message.includes('already exists'))) {
                    throw error;
                }
            }
            await mutateWorkspaces();
        } catch (error) {
            console.error('Failed to add project:', error);
            toast.error(error instanceof Error ? error.message : String(error));
        }
    }, [mutateWorkspaces]);

    // Add project from a filesystem path (used by drag-and-drop)
    const handleAddProjectFromPath = useCallback(
        async (path: string) => {
            try {
                await workspaceApiClient.createWorkspace({
                    path,
                    name: path.split(/[/\\]/).filter(Boolean).pop() || path,
                });
            } catch (error: unknown) {
                if (!(error instanceof Error && error.message.includes('already exists'))) {
                    throw error;
                }
            }
            await mutateWorkspaces();
        },
        [mutateWorkspaces]
    );

    // OS directory drop handlers for the list area (using dragEnter counter pattern)
    const dropCounterRef = useRef(0);

    const handleListDragEnter = useCallback((e: React.DragEvent) => {
        e.preventDefault();
        e.stopPropagation();
        dropCounterRef.current++;
        if (e.dataTransfer.types.includes('Files')) {
            setIsDroppingProject(true);
        }
    }, []);

    const handleListDragOver = useCallback((e: React.DragEvent) => {
        // Only handle OS file drops, not internal project reorder drags
        if (!e.dataTransfer.types.includes('Files')) return;
        e.preventDefault();
        e.stopPropagation();
        e.dataTransfer.dropEffect = 'copy';
    }, []);

    const handleListDragLeave = useCallback((e: React.DragEvent) => {
        e.preventDefault();
        e.stopPropagation();
        dropCounterRef.current--;
        if (dropCounterRef.current === 0) {
            setIsDroppingProject(false);
        }
    }, []);

    const handleListDrop = useCallback(
        async (e: React.DragEvent) => {
            e.preventDefault();
            e.stopPropagation();
            setIsDroppingProject(false);
            dropCounterRef.current = 0;

            if (!e.dataTransfer.types.includes('Files')) return;
            const file = e.dataTransfer.files[0];
            if (!file) return;
            // Use webUtils.getPathForFile exposed via preload (File.path removed in Electron 32)
            const filePath = window.getPathForFile?.(file);
            if (!filePath) return;
            await handleAddProjectFromPath(filePath);
        },
        [handleAddProjectFromPath]
    );

    // Virtualizer for efficient rendering
    const rowVirtualizer = useSelfHealingVirtualizer({
        count: virtualItems.length,
        getScrollElement: () => listParentRef.current,
        estimateSize: index => {
            const item = virtualItems[index];
            if (item?.type === 'group-header') return PROJECT_GROUP_HEADER_HEIGHT;
            if (item?.type === 'group-empty' || item?.type === 'group-more') return PROJECT_EMPTY_ROW_HEIGHT;
            return PROJECT_THREAD_ROW_HEIGHT;
        },
        overscan: 5,
        getItemKey: index => {
            const item = virtualItems[index];
            if (!item) return index;
            if (item.type === 'group-header') return `header-${item.workspaceId}`;
            if (item.type === 'group-empty') return `empty-${item.workspaceId}`;
            if (item.type === 'group-more') return `more-${item.workspaceId}`;
            return `thread-${item.thread.id}`;
        },
    });

    // Toggle a project between all threads and the recent few. Folding a long
    // project from deep inside it would drop the view into whatever follows it,
    // so a fold whose header has scrolled away first brings the header back to
    // the top; rows above the header don't change, so its offset holds.
    const toggleProjectFold = useCallback(
        (workspaceId: string) => {
            const el = listParentRef.current;
            if (el && revealedProjects.has(workspaceId)) {
                const headerIndex = virtualItems.findIndex(item => item.type === 'group-header' && item.workspaceId === workspaceId);
                const headerStart = headerIndex >= 0 ? rowVirtualizer.measurementsCache[headerIndex]?.start : undefined;
                if (headerStart !== undefined && headerStart < el.scrollTop) el.scrollTop = headerStart;
            }
            toggleProjectRevealed(workspaceId);
        },
        [revealedProjects, virtualItems, rowVirtualizer, toggleProjectRevealed]
    );

    // The sidebar only needs the last persisted PR state. Refreshing every
    // worktree here used to launch one `gh` subprocess per workspace (and do it
    // again every five minutes), freezing large profiles. The open Git panel
    // remains responsible for live PR polling and broadcasts workspace updates.
    const workspacePRMergedMap = useMemo(
        () => new Map(workspaces.filter(workspace => workspace.isWorktree).map(workspace => [workspace.id, workspace.prState === 'MERGED'] as const)),
        [workspaces]
    );

    // Refresh workspaces when threads reference unknown workspace IDs
    // This handles the case when auto-worktree creates a new workspace and the frontend hasn't fetched it yet
    useEffect(() => {
        const workspaceIds = new Set(workspaces.map(ws => ws.id));
        const hasUnknownWorkspace = threads.some(thread => thread.workspaceId && !workspaceIds.has(thread.workspaceId));
        if (hasUnknownWorkspace) {
            // Trigger a workspace refresh
            mutateWorkspaces();
        }
    }, [threads, workspaces, mutateWorkspaces]);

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

        const resizeObserver = new ResizeObserver(updateScrollIndicators);
        resizeObserver.observe(el);

        return () => {
            el.removeEventListener('scroll', updateScrollIndicators);
            resizeObserver.disconnect();
        };
    }, [updateScrollIndicators]);

    useEffect(() => {
        updateScrollIndicators();
    }, [projectGroups, updateScrollIndicators]);

    // Keep only the currently expanded project's header pinned while scrolling its thread rows.
    // Use virtualizer measurements to avoid sticky timing drift from estimated heights.
    useEffect(() => {
        const el = listParentRef.current;
        if (!el) return;

        const updateStickyHeader = () => {
            const scrollTop = el.scrollTop;
            if (scrollTop <= 0) {
                setStickyHeader(prev => (prev === null ? prev : null));
                return;
            }

            // Refresh through the public API before reading its public cache.
            // Alignment offsets are clamped near the list end and are not row starts.
            rowVirtualizer.getVirtualItems();
            const measurements = rowVirtualizer.measurementsCache;
            let candidate: { workspaceId: string; workspace: Workspace | null; headerStart: number } | null = null;

            for (let index = 0; index < virtualItems.length; index++) {
                const item = virtualItems[index];
                if (!item || item.type !== 'group-header') continue;

                const headerStart = measurements[index]?.start ?? 0;
                if (headerStart <= scrollTop) {
                    candidate = {
                        workspaceId: item.workspaceId,
                        workspace: item.workspace,
                        headerStart,
                    };
                } else {
                    break;
                }
            }

            if (!candidate || scrollTop <= candidate.headerStart) {
                setStickyHeader(prev => (prev === null ? prev : null));
                return;
            }

            const candidateHeaderEl = el.querySelector(`[data-project-group-header-id="${candidate.workspaceId}"]`) as HTMLElement | null;
            if (candidateHeaderEl) {
                const viewportTop = el.getBoundingClientRect().top;
                const headerTop = candidateHeaderEl.getBoundingClientRect().top;
                if (headerTop >= viewportTop) {
                    setStickyHeader(prev => (prev === null ? prev : null));
                    return;
                }
            }

            const visibleThreadCount = collapsedProjects.has(candidate.workspaceId) ? 0 : (groupThreadCounts.get(candidate.workspaceId) ?? 0);
            const nextSticky = visibleThreadCount > 0 ? { workspaceId: candidate.workspaceId, workspace: candidate.workspace } : null;
            setStickyHeader(prev => (prev?.workspaceId === nextSticky?.workspaceId && prev?.workspace?.id === nextSticky?.workspace?.id ? prev : nextSticky));
        };

        updateStickyHeader();
        el.addEventListener('scroll', updateStickyHeader, { passive: true });
        return () => el.removeEventListener('scroll', updateStickyHeader);
    }, [virtualItems, collapsedProjects, groupThreadCounts, rowVirtualizer]);

    const sidebarStyle = { width: actualWidth };

    // Format relative time
    const formatRelativeTime = (dateString: string) => {
        try {
            return formatDistance(new Date(dateString), relativeNow, {
                addSuffix: false,
                locale: dateLocale.startsWith('zh') ? zhCN : dateLocale.startsWith('ja') ? ja : undefined,
            });
        } catch {
            return '';
        }
    };

    // Get workspace display name
    const getWorkspaceDisplayName = (workspace: Workspace | null): string => {
        if (!workspace) return t('sidebar.project.uncategorized');
        return workspaceDisplayName(workspace);
    };

    // Get workspace icon: the user's emoji, else the name's first letter
    const getWorkspaceGlyph = (workspace: Workspace | null) => (workspace ? projectGlyph(workspace) : { text: 'U', isEmoji: false });

    const renderProjectGroupHeader = (workspaceId: string, workspace: Workspace | null, sticky = false) => {
        const isGroupCollapsed = collapsedProjects.has(workspaceId) || collapsingGroup === workspaceId;
        const workspaceName = getWorkspaceDisplayName(workspace);
        const workspaceGlyph = getWorkspaceGlyph(workspace);
        const groupThreadCount = groupThreadCounts.get(workspaceId) ?? 0;
        const isDraggingGroup = !sticky && draggedProjectId === workspaceId;
        // Surface an unread reminder on the header only while collapsed; once
        // expanded, the per-thread dots take over.
        const showGroupUnreadDot = isGroupCollapsed && groupsWithUnread.has(workspaceId);
        // Alma's card proposals wait for the person; the dot says one is there to review.
        const hasCardProposal = workspace ? hasPendingCardProposal(workspace) : false;
        // Likewise surface the working spinner while collapsed so an in-progress
        // thread is visible without expanding the group.
        const showGroupWorking = isGroupCollapsed && groupsWithWorking.has(workspaceId);

        const header = (
            <div
                className={cn(
                    'project-group-header group flex items-center gap-1.5 px-2 py-[3px] cursor-pointer rounded-lg border transition-all duration-200',
                    isGroupCollapsed ? 'border-transparent hover:border-border/20 hover:bg-foreground/[0.025]' : 'border-border/20 bg-foreground/[0.03]',
                    sticky && 'bg-background dark:bg-sidebar shadow-[0_1px_3px_rgba(0,0,0,0.08)]',
                    isDraggingGroup && 'opacity-40'
                )}
                data-project-header=""
                draggable={!sticky}
                onDragStart={sticky ? undefined : e => handleProjectDragStart(e, workspaceId)}
                onDragOver={sticky ? undefined : e => handleProjectDragOver(e, workspaceId)}
                onDrop={sticky ? undefined : handleProjectDrop}
                onDragEnd={sticky ? undefined : handleProjectDragEnd}
                onClick={() => toggleProjectCollapse(workspaceId)}
            >
                <div className="flex items-center gap-2 min-w-0 flex-1">
                    <ChevronRight
                        size={11}
                        className={cn(
                            'project-group-expander text-muted-foreground/50 flex-shrink-0 transition-transform duration-250 ease-out',
                            !isGroupCollapsed && 'rotate-90'
                        )}
                    />
                    {isWin98Theme ? (
                        <Folder98 open={!isGroupCollapsed} />
                    ) : workspaceGlyph.image ? (
                        // An app icon carries its own shape, so it goes without the tile.
                        <img
                            data-project-glyph=""
                            src={workspaceGlyph.image}
                            alt=""
                            draggable={false}
                            className="h-[18px] w-[18px] flex-shrink-0 object-contain"
                        />
                    ) : (
                        <div
                            data-project-glyph=""
                            className={cn(
                                'w-[18px] h-[18px] rounded-[6px] border flex items-center justify-center flex-shrink-0',
                                workspaceGlyph.isEmoji ? 'text-[11px] leading-none' : 'text-[9px] font-semibold',
                                workspace
                                    ? 'bg-foreground/[0.04] border-foreground/[0.08] text-muted-foreground/80'
                                    : 'bg-primary/8 border-primary/15 text-primary/70'
                            )}
                        >
                            {/* A picked emoji says nothing about the name, so captures keep it; the letter would. */}
                            {workspaceGlyph.isEmoji ? <span>{workspaceGlyph.text}</span> : <span data-capture-redact="blank">{workspaceGlyph.text}</span>}
                        </div>
                    )}
                    <span
                        data-capture-redact=""
                        data-project-name=""
                        className="text-[12.5px] font-medium truncate text-left flex-1 text-foreground/85 tracking-[0.01em]"
                    >
                        {workspaceName}
                    </span>
                    {workspace?.remoteHostId && <Server size={10} className="flex-shrink-0 text-muted-foreground/60" />}
                    {showGroupUnreadDot && <span className="w-1.5 h-1.5 rounded-full bg-sky-400/70 flex-shrink-0" title={t('sidebar.unreadCompletion')} />}
                    {showGroupWorking && <WorkingIndicator className="flex-shrink-0" />}
                    {hasCardProposal && workspace && (
                        <button
                            type="button"
                            className="flex h-[18px] w-3 flex-shrink-0 items-center justify-center"
                            onClick={e => {
                                e.stopPropagation();
                                setCardWorkspace(workspace);
                            }}
                            title={t('projectCard.proposalWaiting')}
                            aria-label={t('projectCard.proposalWaiting')}
                        >
                            <span className="h-1.5 w-1.5 rounded-full bg-amber-500/85 dark:bg-amber-400/85" />
                        </button>
                    )}
                    {/* One trailing slot closes the row: the count at rest, the project-card
                        and new-thread buttons on hover, swapped in place. Nothing is reserved
                        for the hover state, so the count ends at the row's edge instead of
                        floating mid-row ahead of two invisible buttons. The slot is one width
                        for every header — the widest count in the sidebar, or the two buttons,
                        whichever is wider — and right-aligns, so every number ends on the same
                        x and the unread dot keeps its own column. */}
                    <span className="relative inline-flex shrink-0 justify-end text-[10px] tabular-nums" style={countSlotStyle}>
                        <span className="inline-flex items-center rounded-[4px] bg-foreground/[0.045] px-1.5 py-0 font-medium text-muted-foreground/70 transition-opacity duration-200 group-hover:opacity-0">
                            {groupThreadCount}
                        </span>
                        <span className="absolute inset-y-0 right-0 flex items-center justify-end gap-1 opacity-0 transition-opacity duration-200 group-hover:opacity-100">
                            {workspace && (
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    className="size-[18px] rounded-md text-muted-foreground/70 hover:text-foreground hover:bg-transparent dark:hover:bg-transparent"
                                    onClick={e => {
                                        e.stopPropagation();
                                        setCardWorkspace(workspace);
                                    }}
                                    title={hasCardProposal ? t('projectCard.proposalWaiting') : t('projectCard.open')}
                                >
                                    <IdCard size={12} />
                                </Button>
                            )}
                            <Button
                                variant="ghost"
                                size="icon-xs"
                                className="size-[18px] rounded-md text-muted-foreground/70 hover:text-foreground hover:bg-transparent dark:hover:bg-transparent"
                                onClick={e => {
                                    e.stopPropagation();
                                    handleNewThreadInWorkspace(workspace?.id ?? null);
                                }}
                                {...newThreadDragProps(workspace?.id ?? null)}
                                title={t('chat.newChatDragHint')}
                            >
                                <Plus size={12} />
                            </Button>
                        </span>
                    </span>
                </div>
            </div>
        );

        if (!workspace) return header;
        // A project on an SSH host has no folder on this machine to open.
        const canOpenFolder = !workspace.remoteHostId && Boolean(window.systemFile?.openExternal);
        // The built-in default project cannot be deleted.
        const canDelete = !workspace.isDefault;
        if (!canOpenFolder && !canDelete) return header;
        return (
            <ContextMenu>
                <ContextMenuTrigger asChild>{header}</ContextMenuTrigger>
                <ContextMenuContent className="w-48">
                    {canOpenFolder && (
                        // Open the folder itself (not its parent) so files can be dropped straight in.
                        <ContextMenuItem onClick={() => void window.systemFile?.openExternal(`file://${workspace.path}`)} className="gap-2">
                            <FolderOpen size={14} />
                            {isMac ? t('workspace.openInFinder') : t('workspace.openInExplorer')}
                        </ContextMenuItem>
                    )}
                    {canOpenFolder && canDelete && <ContextMenuSeparator />}
                    {canDelete && (
                        <ContextMenuItem
                            onClick={() => setDeleteConfirmWorkspace({ workspace, threadCount: groupThreadCount })}
                            className="gap-2 text-destructive focus:text-destructive"
                        >
                            <Trash2 size={14} />
                            {t('workspace.deleteKeepThreads.menu')}
                        </ContextMenuItem>
                    )}
                </ContextMenuContent>
            </ContextMenu>
        );
    };

    const mergedBadgeLabel = t('github.pr.merged');

    // Track previous pathname to only auto-expand on actual navigation
    const prevPathnameRef = useRef(location.pathname);

    // Auto-expand the group when navigating to a thread
    useEffect(() => {
        // Only run when pathname actually changes (not on other dependency changes)
        if (prevPathnameRef.current === location.pathname) return;
        prevPathnameRef.current = location.pathname;

        // Extract thread ID from path like /chat/:threadId
        const match = location.pathname.match(/^\/chat\/([^/]+)/);
        if (!match) return;

        const currentThreadId = match[1];
        const currentThread = threads.find(t => t.id === currentThreadId);
        if (!currentThread) return;

        // Build workspace map for lookup
        const workspaceMap = new Map<string, Workspace>();
        workspaces.forEach(ws => workspaceMap.set(ws.id, ws));

        // Helper to get root workspace ID
        const getRootWorkspaceId = (wsId: string): string => {
            const ws = workspaceMap.get(wsId);
            if (!ws) return wsId;
            if (!ws.parentWorkspaceId) return wsId;
            return getRootWorkspaceId(ws.parentWorkspaceId);
        };

        // Determine which group this thread belongs to
        let groupId = '__uncategorized__';
        if (currentThread.workspaceId) {
            const workspace = workspaceMap.get(currentThread.workspaceId);
            if (workspace) {
                groupId = getRootWorkspaceId(currentThread.workspaceId);
            }
        }

        // Auto-expand if collapsed
        setCollapsedProjects(prev => {
            if (!prev.has(groupId)) return prev;
            collapsedProjectsDirtyRef.current = true;
            const next = new Set(prev);
            next.delete(groupId);
            return next;
        });
    }, [location.pathname, threads, workspaces]);

    return (
        <>
            <div
                ref={sidebarRef}
                className={cn(
                    'm-2.5 bg-background dark:bg-sidebar shadow-[0_8px_32px_-12px_rgba(15,23,42,0.35)] dark:shadow-[0_8px_32px_-12px_rgba(0,0,0,0.6)] flex flex-col relative overflow-hidden',
                    isMac ? 'rounded-[var(--window-card-radius)]' : 'rounded-md',
                    'h-[calc(100vh-1.25rem)]',
                    'border border-border/40 dark:border-white/[0.08]',
                    isMac &&
                        'before:absolute before:inset-0 before:rounded-[var(--window-card-radius)] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none dark:before:hidden',
                    isMac &&
                        'after:absolute after:left-0 after:w-[1px] after:top-[1px] after:h-[calc(100%-2px)] after:bg-gradient-to-b after:from-white/40 after:via-white/10 after:to-transparent after:pointer-events-none',
                    isMac &&
                        'dark:after:bg-[linear-gradient(180deg,rgba(255,255,255,0)_0%,rgba(255,255,255,0.24)_20%,rgba(255,255,255,0.06)_68%,rgba(255,255,255,0)_100%)]',
                    !isResizing && 'transition-all duration-500 ease-in-out',
                    collapsed && 'opacity-0 pointer-events-none',
                    className
                )}
                style={{
                    ...sidebarStyle,
                    transform: 'translateZ(0)',
                    willChange: 'transform',
                    backfaceVisibility: 'hidden',
                }}
            >
                {/* Height chosen so the gap between the floating header buttons (fixed at top 4px
                    + h-12 in Layout, so h-7 buttons span 4px+0.625rem to 4px+2.375rem) and this
                    strip's bottom divider equals the 3px gap between the buttons and the card's
                    top border above them: buttons bottom + 3px gap + 1px border - card top
                    (0.625rem + 1px) = 1.75rem + 7px. */}
                <div
                    className="sidebar-titlebar-strip h-[calc(1.75rem+7px)] flex items-center bg-transparent relative z-10 border-b border-border/25 dark:border-white/[0.06]"
                    onDoubleClick={e => {
                        const target = e.target as HTMLElement;
                        if (target.closest('button, input, textarea, select, a, [role="button"], [data-no-zoom]')) return;
                        window.windowControls?.maximize?.().catch(() => {});
                    }}
                    style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
                ></div>

                {/* The other sidebars' strip is h-12; this one is shorter, so pad the
                    toggle down to the same 3rem or it jumps when switching sides. */}
                <SidebarSideToggle className="pt-[calc(1.25rem-7px)]" />
                <div className="flex-1 px-2.5 pb-2.5 pt-2 relative z-10 overflow-hidden flex flex-col">
                    {/* Scroll gradient indicators */}
                    <div
                        className={cn(
                            'pointer-events-none absolute top-0 left-0 right-0 h-8 bg-gradient-to-b from-background dark:from-sidebar to-transparent z-20 transition-opacity duration-300',
                            canScrollUp ? 'opacity-80' : 'opacity-0'
                        )}
                    />

                    {!isSelectionMode && (
                        <div className="mb-2 shrink-0 border-b border-border/20 pb-2">
                            <button
                                type="button"
                                className="flex w-full items-center gap-1 px-2 py-0.5 text-left text-[10.5px] font-semibold uppercase tracking-widest text-muted-foreground/70"
                                onClick={togglePinnedSection}
                                aria-expanded={!pinnedSectionCollapsed}
                            >
                                <ChevronRight size={11} className={cn('shrink-0 transition-transform duration-200', !pinnedSectionCollapsed && 'rotate-90')} />
                                <span>{t('sidebar.pinned.title')}</span>
                                <span className="ml-auto rounded-[4px] bg-foreground/[0.05] px-1.5 py-px text-[10px] font-medium tabular-nums">
                                    {pinnedThreads.length}/3
                                </span>
                            </button>
                            {/* Content stays mounted and glides via the 0fr→1fr grid track;
                                the wrapper owns the top gap so a collapsed section is exactly 0. */}
                            <div
                                className={cn(
                                    'grid transition-[grid-template-rows] duration-200 ease-out',
                                    pinnedSectionCollapsed ? 'grid-rows-[0fr]' : 'grid-rows-[1fr]'
                                )}
                                // React 18 types predate the `inert` attribute; the string form is
                                // what the DOM needs to drop focus/hit-testing while collapsed.
                                {...({ inert: pinnedSectionCollapsed ? '' : undefined } as Record<string, unknown>)}
                                aria-hidden={pinnedSectionCollapsed || undefined}
                            >
                                <div className="min-h-0 overflow-hidden">
                                    <div className="pt-1 space-y-1">
                                        {pinnedThreads.length === 0 && (
                                            <p className="px-2 py-1 text-[10.5px] leading-snug text-muted-foreground/55">{t('sidebar.pinned.empty')}</p>
                                        )}
                                        {pinnedThreads.map(thread => {
                                            const workspace = thread.workspaceId ? (workspaceById.get(thread.workspaceId) ?? null) : null;
                                            const isActive = location.pathname === `/chat/${thread.id}`;
                                            return (
                                                <ContextMenu key={thread.id} modal={false}>
                                                    <ContextMenuTrigger asChild>
                                                        <div className="group/pinned relative">
                                                            <Button
                                                                variant="ghost"
                                                                data-active={isActive || undefined}
                                                                className={cn(
                                                                    'h-auto w-full justify-start rounded-lg border border-transparent px-2.5 py-1.5 text-left',
                                                                    thread.isGenerating && '!pr-8',
                                                                    isActive ? 'bg-muted/60 text-foreground' : 'text-sidebar-foreground/80'
                                                                )}
                                                                onClick={() => navigate(`/chat/${thread.id}`)}
                                                                {...threadDragProps(thread.id, thread.title === 'New Chat' ? t('chat.newChat') : thread.title)}
                                                            >
                                                                <div className="min-w-0 flex-1">
                                                                    <div data-capture-redact="" className="truncate text-[12.5px] font-medium leading-snug">
                                                                        {thread.title === 'New Chat' ? t('chat.newChat') : thread.title}
                                                                    </div>
                                                                    <div data-capture-redact="" className="mt-px truncate text-[10px] text-muted-foreground/60">
                                                                        {getWorkspaceDisplayName(workspace)}
                                                                    </div>
                                                                    <ThreadSplitPartnerLine threadId={thread.id} />
                                                                </div>
                                                            </Button>
                                                            {thread.isGenerating && <WorkingIndicator className="absolute right-2 top-1/2 -translate-y-1/2" />}
                                                        </div>
                                                    </ContextMenuTrigger>
                                                    <ContextMenuContent className="w-48">
                                                        <ContextMenuItem
                                                            disabled={pinUpdatingThreadIds.has(thread.id)}
                                                            onClick={() => void updateSidebarPin(thread, null)}
                                                            className="gap-2"
                                                        >
                                                            <Pin size={14} className="fill-current text-primary" />
                                                            {t('sidebar.pinned.unpin')}
                                                        </ContextMenuItem>
                                                    </ContextMenuContent>
                                                </ContextMenu>
                                            );
                                        })}
                                    </div>
                                </div>
                            </div>
                        </div>
                    )}

                    {!isSelectionMode && (
                        <div className="group/header mb-2 flex items-center justify-between px-2 py-0.5">
                            {/* Same chevron+gap offset the PINNED title above gets
                                from its collapse chevron (11px icon + gap-1), so the
                                two section titles share a left edge. Hardcoding a
                                px value drifts here: the root font-size is 13px, so
                                gap-1 is 3.25px, not 4. */}
                            <div className="flex items-center gap-1 pl-[calc(11px+0.25rem)]">
                                <span className="text-[10.5px] font-semibold uppercase tracking-widest text-muted-foreground/70">
                                    {t('settings.appearance.sidebarProject', { defaultValue: 'Projects' })}
                                </span>
                                <Button
                                    variant="ghost"
                                    size="icon"
                                    className="h-[18px] w-[18px] rounded-md opacity-0 group-hover/header:opacity-100 transition-all duration-200 flex-shrink-0 hover:bg-foreground/[0.06]"
                                    onClick={handleAddProject}
                                    title={t('workspace.selectDirectory', { defaultValue: 'Add Project' })}
                                >
                                    <FolderPlus size={11} />
                                </Button>
                            </div>
                            <div className="project-top-counts flex items-center gap-1 text-[10px] text-muted-foreground">
                                <span className="inline-flex items-center rounded-[4px] bg-foreground/[0.05] px-1.5 py-px font-medium tabular-nums">
                                    {projectSummary.projectCount}
                                </span>
                                <span>/</span>
                                <span className="inline-flex items-center rounded-[4px] bg-foreground/[0.05] px-1.5 py-px font-medium tabular-nums">
                                    {projectSummary.threadCount}
                                </span>
                            </div>
                        </div>
                    )}

                    {/* Selection mode toolbar */}
                    {isSelectionMode && (
                        <div className="project-sidebar-band mb-2 flex items-center justify-between rounded-lg border border-border/35 bg-muted/30 px-3 py-1.5">
                            <div className="flex items-center gap-2">
                                <span className="text-xs text-muted-foreground">{t('sidebar.selectionMode.selected', { count: selectedThreadIds.size })}</span>
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    className="h-6 px-2 text-xs text-destructive hover:text-destructive hover:bg-destructive/10"
                                    disabled={selectedThreadIds.size === 0}
                                    onClick={() => setBatchDeleteConfirm(true)}
                                >
                                    <Trash2 size={12} className="mr-1" />
                                    {t('sidebar.contextMenu.delete')}
                                </Button>
                            </div>
                            <Button
                                variant="ghost"
                                size="sm"
                                className="h-6 w-6 p-0"
                                onClick={() => {
                                    setIsSelectionMode(false);
                                    setSelectedThreadIds(new Set());
                                    setLastSelectedIndex(null);
                                }}
                            >
                                <X size={14} />
                            </Button>
                        </div>
                    )}

                    {/* Project groups list (virtualized) */}
                    <div className="relative flex-1 min-h-0">
                        {stickyHeader && (
                            <div className="absolute top-0 left-0 right-0.5 z-30 pointer-events-none">
                                <div className="pb-1 pointer-events-auto">
                                    {renderProjectGroupHeader(stickyHeader.workspaceId, stickyHeader.workspace, true)}
                                    {/* Deep inside a fully listed project the fold at its end is a
                                        long scroll away; offer it right under the pinned header. */}
                                    {revealedProjects.has(stickyHeader.workspaceId) && !collapsedProjects.has(stickyHeader.workspaceId) && (
                                        <div className="pointer-events-auto rounded-b-lg bg-background pl-[18px] pb-1 pt-0.5 shadow-[0_1px_3px_rgba(0,0,0,0.08)] dark:bg-sidebar">
                                            <button
                                                type="button"
                                                data-testid="project-sticky-fold"
                                                className="flex items-center gap-1.5 rounded-md px-2.5 py-1 text-left text-[11px] text-muted-foreground/65 transition-colors hover:text-foreground focus-visible:text-foreground focus-visible:outline-none"
                                                onClick={() => toggleProjectFold(stickyHeader.workspaceId)}
                                            >
                                                <ChevronUp className="size-3 shrink-0 opacity-70" />
                                                <span className="truncate">{t('sidebar.project.showRecent', { defaultValue: 'Show recent only' })}</span>
                                            </button>
                                        </div>
                                    )}
                                </div>
                            </div>
                        )}
                        <div
                            ref={listParentRef}
                            className={cn(
                                // p-1/-m-1 (and pr-1/-mr-0.5, preserving the 2px scrollbar gutter) expand the
                                // clip box so row focus rings aren't cut flat at the scroll-container edges.
                                'h-full overflow-y-auto overflow-x-hidden pl-1 -ml-1 pt-1 -mt-1 pb-1 -mb-1 pr-1 -mr-0.5 sidebar-scroll-area transition-colors duration-200',
                                isDroppingProject && 'rounded-lg border-2 border-dashed border-primary/40 bg-primary/[0.04]'
                            )}
                            onDragEnter={handleListDragEnter}
                            onDragOver={handleListDragOver}
                            onDragLeave={handleListDragLeave}
                            onDrop={handleListDrop}
                        >
                            {virtualItems.length === 0 ? (
                                !collapsed && (
                                    <div className="text-center text-muted-foreground text-sm py-8">
                                        <p>{t('chat.noHistory')}</p>
                                        <p className="text-xs mt-1">{t('chat.startChatting')}</p>
                                    </div>
                                )
                            ) : (
                                <div style={{ height: rowVirtualizer.getTotalSize(), width: '100%', position: 'relative' }}>
                                    {rowVirtualizer.getVirtualItems().map(virtualRow => {
                                        const item = virtualItems[virtualRow.index];
                                        if (!item) return null;

                                        if (item.type === 'group-header') {
                                            const isStickySource = stickyHeader?.workspaceId === item.workspaceId;
                                            return (
                                                <div
                                                    key={`header-${item.workspaceId}-${density}`}
                                                    data-project-group-header-id={item.workspaceId}
                                                    data-index={virtualRow.index}
                                                    ref={rowVirtualizer.measureElement}
                                                    className="absolute left-0 top-0 w-full pb-1"
                                                    style={{ transform: `translateY(${virtualRow.start}px)` }}
                                                >
                                                    <div className={cn(isStickySource && 'opacity-0 pointer-events-none')}>
                                                        {renderProjectGroupHeader(item.workspaceId, item.workspace)}
                                                    </div>
                                                </div>
                                            );
                                        }

                                        if (item.type === 'group-more') {
                                            return (
                                                <div
                                                    key={`more-${item.workspaceId}-${density}`}
                                                    data-index={virtualRow.index}
                                                    ref={rowVirtualizer.measureElement}
                                                    className="absolute left-0 top-0 w-full pl-[18px] pb-0.5"
                                                    style={{ transform: `translateY(${virtualRow.start}px)` }}
                                                >
                                                    <button
                                                        type="button"
                                                        data-testid="project-group-more"
                                                        className={cn(
                                                            'flex w-full items-center gap-1.5 rounded-md px-2.5 py-1 text-left text-[11px] text-muted-foreground/65 transition-colors hover:text-foreground focus-visible:text-foreground focus-visible:outline-none',
                                                            collapsingGroup === item.workspaceId && 'project-row-exit'
                                                        )}
                                                        onClick={() => toggleProjectFold(item.workspaceId)}
                                                    >
                                                        {item.revealed ? (
                                                            <ChevronUp className="size-3 shrink-0 opacity-70" />
                                                        ) : (
                                                            <ChevronDown className="size-3 shrink-0 opacity-70" />
                                                        )}
                                                        <span className="truncate">
                                                            {item.revealed
                                                                ? t('sidebar.project.showRecent', { defaultValue: 'Show recent only' })
                                                                : t('sidebar.project.showAll', {
                                                                      count: item.hiddenCount,
                                                                      defaultValue: 'Show all · {{count}} more',
                                                                  })}
                                                        </span>
                                                    </button>
                                                </div>
                                            );
                                        }

                                        if (item.type === 'group-empty') {
                                            return (
                                                <div
                                                    key={`empty-${item.workspaceId}-${density}`}
                                                    data-index={virtualRow.index}
                                                    ref={rowVirtualizer.measureElement}
                                                    className="absolute left-0 top-0 w-full pl-[18px] pb-0.5"
                                                    style={{ transform: `translateY(${virtualRow.start}px)` }}
                                                >
                                                    <div
                                                        className={cn(
                                                            'px-2.5 py-1 text-[11px] text-muted-foreground/65 italic',
                                                            collapsingGroup === item.workspaceId && 'project-row-exit'
                                                        )}
                                                    >
                                                        {t('sidebar.project.noThreads', { defaultValue: 'No threads yet' })}
                                                    </div>
                                                </div>
                                            );
                                        }

                                        // Thread item
                                        const { thread } = item;
                                        // Staggered entrance for rows of a just-expanded group;
                                        // staggered exit while the group is collapsing (phase 1)
                                        const isExiting = collapsingGroup === item.workspaceId;
                                        const expandedAnim = recentlyExpandedRef.current;
                                        const isEntering =
                                            !isExiting && !!expandedAnim && expandedAnim.id === item.workspaceId && Date.now() - expandedAnim.at < 450;
                                        const rowAnimDelayMs = isEntering
                                            ? Math.min(item.indexInGroup, 12) * 18
                                            : isExiting
                                              ? Math.min(item.indexInGroup, 8) * 12
                                              : 0;
                                        const isDeleting = deletingThreadIds.has(thread.id);
                                        const snapshot = deletionSnapshotsRef.current.get(thread.id);
                                        const isActive = isDeleting && snapshot ? snapshot.wasActive : location.pathname === `/chat/${thread.id}`;
                                        const isHighlighted = highlightedThread === thread.id;
                                        // win98 tree connectors: the group's last row ends the rail (└).
                                        const isLastInGroup = item.indexInGroup === (groupThreadCounts.get(item.workspaceId) ?? 0) - 1;
                                        const pendingApprovalCount = pendingToolApprovalsByThread.get(thread.id)?.length ?? 0;
                                        const pendingQuestionCount = pendingUserQuestionsByThread.get(thread.id)?.length ?? 0;
                                        const isUnread = !thread.isGenerating && unreadIds.has(thread.id);
                                        const chronology = thread.metadata?.chronology;
                                        const relativeTime = formatRelativeTime(chronology?.lastUserMessageAt || thread.updatedAt);
                                        const timeDetails = [
                                            `${t('conversationTime.created', { defaultValue: 'Created' })}: ${new Date(thread.createdAt).toLocaleString(dateLocale)}`,
                                            chronology?.coverage === 'active-path' && chronology.firstUserMessageAt
                                                ? `${t('conversationTime.firstConversation', { defaultValue: 'First conversation' })}: ${new Date(chronology.firstUserMessageAt).toLocaleString(dateLocale)}`
                                                : '',
                                            chronology?.lastUserMessageAt
                                                ? `${t('conversationTime.lastConversation', { defaultValue: 'Last conversation' })}: ${new Date(chronology.lastUserMessageAt).toLocaleString(dateLocale)}`
                                                : '',
                                            `${t('conversationTime.lastActivity', { defaultValue: 'Last activity' })}: ${new Date(thread.updatedAt).toLocaleString(dateLocale)}`,
                                        ]
                                            .filter(Boolean)
                                            .join('\n');
                                        const threadWorkspace = thread.workspaceId ? workspaceById.get(thread.workspaceId) : null;
                                        const isBranchMerged = !!(threadWorkspace?.isWorktree && workspacePRMergedMap.get(threadWorkspace.id));

                                        return (
                                            <div
                                                key={`${thread.id}-${density}`}
                                                data-index={virtualRow.index}
                                                ref={rowVirtualizer.measureElement}
                                                className="absolute left-0 top-0 w-full pl-[18px] pb-1"
                                                style={{ transform: `translateY(${virtualRow.start}px)` }}
                                            >
                                                {/* Animation lives on an inner wrapper — the outer div's
                                                    transform is the virtualizer's row position and must not
                                                    be animated */}
                                                <div
                                                    className={cn(isEntering && 'project-row-enter', isExiting && 'project-row-exit')}
                                                    style={isEntering || isExiting ? { animationDelay: `${rowAnimDelayMs}ms` } : undefined}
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
                                                                className={cn(
                                                                    'project-thread-row group relative fleeting',
                                                                    isLastInGroup && 'project-thread-row-last',
                                                                    isHighlighted && 'highlight',
                                                                    isDeleting && 'pointer-events-none'
                                                                )}
                                                            >
                                                                {isSelectionMode ? (
                                                                    <div
                                                                        className={cn(
                                                                            'w-full flex items-center gap-2 py-0.5 px-2.5 rounded-md cursor-pointer transition-colors duration-150 select-none border',
                                                                            selectedThreadIds.has(thread.id)
                                                                                ? 'border-border/35 bg-foreground/[0.05]'
                                                                                : 'border-transparent hover:border-border/30 hover:bg-foreground/[0.03]'
                                                                        )}
                                                                        onClick={() => handleSelectionToggle(thread)}
                                                                    >
                                                                        <Checkbox
                                                                            checked={selectedThreadIds.has(thread.id)}
                                                                            onCheckedChange={() => handleSelectionToggle(thread)}
                                                                            onClick={e => e.stopPropagation()}
                                                                        />
                                                                        <div className="flex-1 text-left min-w-0">
                                                                            <div
                                                                                data-capture-redact=""
                                                                                className="truncate text-[12.5px] font-medium flex items-center gap-1.5 leading-snug tracking-[0.005em]"
                                                                            >
                                                                                {thread.isFavorited && (
                                                                                    <Star
                                                                                        size={11}
                                                                                        className="text-amber-500/50 fill-amber-500/50 flex-shrink-0"
                                                                                    />
                                                                                )}
                                                                                <span className="truncate">
                                                                                    {thread.title === 'New Chat' ? t('chat.newChat') : thread.title}
                                                                                </span>
                                                                                {isBranchMerged && <MergedThreadBadge title={mergedBadgeLabel} />}
                                                                            </div>
                                                                            <ThreadSplitPartnerLine threadId={thread.id} />
                                                                            {pendingApprovalCount > 0 && (
                                                                                <div
                                                                                    data-capture-redact=""
                                                                                    className="truncate text-[10px] mt-px text-primary/70 dark:text-primary/75"
                                                                                >
                                                                                    {pendingApprovalCount > 1
                                                                                        ? `${pendingApprovalCount} permission requests pending`
                                                                                        : 'Permission request pending'}
                                                                                </div>
                                                                            )}
                                                                            {pendingQuestionCount > 0 && (
                                                                                <div
                                                                                    data-capture-redact=""
                                                                                    className="truncate text-[10px] mt-px text-primary/70 dark:text-primary/75"
                                                                                >
                                                                                    {t('askUserQuestion.sidebarWaiting')}
                                                                                </div>
                                                                            )}
                                                                        </div>
                                                                    </div>
                                                                ) : (
                                                                    <>
                                                                        <Button
                                                                            variant="ghost"
                                                                            data-active={isActive || undefined}
                                                                            className={cn(
                                                                                // Hover fill comes from the ghost Button variant (now bg-muted/50);
                                                                                // selected rows add a slightly stronger bg-muted/60 at rest.
                                                                                'w-full justify-start h-auto py-[3px] px-2.5 overflow-hidden transition-all duration-200 rounded-lg border',
                                                                                collapsed && 'justify-center px-2 pr-2',
                                                                                isActive
                                                                                    ? 'border-transparent bg-muted/60 text-foreground'
                                                                                    : 'border-transparent text-sidebar-foreground/80'
                                                                            )}
                                                                            onClick={() => {
                                                                                if (editingThreadId !== thread.id) {
                                                                                    noteRenameClick(thread.id, isActive);
                                                                                    navigate(`/chat/${thread.id}`);
                                                                                }
                                                                            }}
                                                                            onDoubleClick={() => {
                                                                                if (
                                                                                    !collapsed &&
                                                                                    editingThreadId !== thread.id &&
                                                                                    allowsDoubleClickRename(thread.id)
                                                                                ) {
                                                                                    handleRenameClick(thread);
                                                                                }
                                                                            }}
                                                                            // Drag the row onto a conversation to @ this thread there
                                                                            // (not while its title is being edited: the drag would eat
                                                                            // the input's text selection).
                                                                            {...(editingThreadId === thread.id
                                                                                ? undefined
                                                                                : threadDragProps(
                                                                                      thread.id,
                                                                                      thread.title === 'New Chat' ? t('chat.newChat') : thread.title
                                                                                  ))}
                                                                        >
                                                                            {!collapsed && (
                                                                                <div className="flex-1 text-left min-w-0 pr-3">
                                                                                    <div
                                                                                        data-capture-redact=""
                                                                                        className="truncate text-[12.5px] font-medium flex items-center gap-1.5 leading-snug tracking-[0.005em]"
                                                                                    >
                                                                                        {thread.isFavorited && (
                                                                                            <Star
                                                                                                size={11}
                                                                                                className="text-amber-500/50 fill-amber-500/50 flex-shrink-0"
                                                                                            />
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
                                                                                                    setTimeout(() => {
                                                                                                        if (!editingThreadIdRef.current) return;
                                                                                                        const el = renameInputRef.current;
                                                                                                        // Still (re)focused: spurious blur from the virtualizer / context-menu focus dance.
                                                                                                        if (document.activeElement === el) return;
                                                                                                        // Focus never established yet: the setup effect will claim it; don't save or cancel.
                                                                                                        if (!isRenameFocusedRef.current) return;
                                                                                                        // A real unfocus after editing: save.
                                                                                                        void handleRenameSubmit();
                                                                                                    }, 150);
                                                                                                }}
                                                                                                onClick={e => e.stopPropagation()}
                                                                                                onMouseDown={e => e.stopPropagation()}
                                                                                                onPointerDown={e => e.stopPropagation()}
                                                                                                onContextMenu={e => e.stopPropagation()}
                                                                                                className="w-full bg-transparent border-none outline-none text-[12.5px] font-medium p-0 m-0 focus:ring-0"
                                                                                            />
                                                                                        ) : (
                                                                                            <ThreadTitle
                                                                                                title={
                                                                                                    thread.title === 'New Chat'
                                                                                                        ? t('chat.newChat')
                                                                                                        : thread.title
                                                                                                }
                                                                                                isGenerating={generatingTitleThreadIds.has(thread.id)}
                                                                                                newTitle={titleGeneratedMap.get(thread.id)}
                                                                                                onAnimationComplete={() => clearTitleGenerated(thread.id)}
                                                                                            />
                                                                                        )}
                                                                                        {isBranchMerged && <MergedThreadBadge title={mergedBadgeLabel} />}
                                                                                    </div>
                                                                                    <div className="text-[10px] text-muted-foreground/55 mt-px flex items-center gap-1 tracking-[0.01em]">
                                                                                        <span className="truncate">
                                                                                            {relativeTime && (
                                                                                                <span title={timeDetails}>
                                                                                                    {chronology?.lastUserMessageAt
                                                                                                        ? `${t('conversationTime.lastConversation', { defaultValue: 'Last conversation' })}: `
                                                                                                        : `${t('conversationTime.lastActivity', { defaultValue: 'Last activity' })}: `}
                                                                                                    {relativeTime}
                                                                                                </span>
                                                                                            )}
                                                                                        </span>
                                                                                        <DiffStatsBadge threadId={thread.id} />
                                                                                    </div>
                                                                                    <ThreadSplitPartnerLine threadId={thread.id} />
                                                                                    {pendingApprovalCount > 0 && (
                                                                                        <div
                                                                                            data-capture-redact=""
                                                                                            className="truncate text-[10px] mt-px text-primary/70 dark:text-primary/75 tracking-[0.01em]"
                                                                                        >
                                                                                            {pendingApprovalCount > 1
                                                                                                ? `${pendingApprovalCount} permission requests pending`
                                                                                                : 'Permission request pending'}
                                                                                        </div>
                                                                                    )}
                                                                                    {pendingQuestionCount > 0 && (
                                                                                        <div
                                                                                            data-capture-redact=""
                                                                                            className="truncate text-[10px] mt-px text-primary/70 dark:text-primary/75 tracking-[0.01em]"
                                                                                        >
                                                                                            {t('askUserQuestion.sidebarWaiting')}
                                                                                        </div>
                                                                                    )}
                                                                                </div>
                                                                            )}
                                                                        </Button>
                                                                        {!collapsed &&
                                                                            (thread.isGenerating ? (
                                                                                <WorkingIndicator className="absolute right-2.5 top-1/2 -translate-y-1/2" />
                                                                            ) : (
                                                                                <>
                                                                                    {isUnread && (
                                                                                        <span
                                                                                            className="absolute right-2.5 top-1/2 -translate-y-1/2 w-1.5 h-1.5 rounded-full bg-sky-400/70 group-hover:opacity-0 transition-opacity"
                                                                                            title={t('sidebar.unreadCompletion')}
                                                                                        />
                                                                                    )}
                                                                                    <ThreadRowEndButton
                                                                                        threadId={thread.id}
                                                                                        className="right-1.5"
                                                                                        iconSize={13}
                                                                                        onDelete={() => handleThreadDelete(thread, isActive)}
                                                                                    />
                                                                                </>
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
                                                            <ContextMenuItem onClick={() => copyThreadId(thread.id, t('common.copied'))} className="gap-2">
                                                                <Copy size={14} />
                                                                {t('sidebar.contextMenu.copyId')}
                                                            </ContextMenuItem>
                                                            <ShareWithTeamMenuItem thread={thread} />
                                                            <ContextMenuItem onClick={() => handleFavoriteToggle(thread)} className="gap-2">
                                                                <Star size={14} className={thread.isFavorited ? 'text-amber-500/50 fill-amber-500/50' : ''} />
                                                                {thread.isFavorited ? t('sidebar.contextMenu.unfavorite') : t('sidebar.contextMenu.favorite')}
                                                            </ContextMenuItem>
                                                            {thread.isFavorited && (
                                                                <ContextMenuItem onClick={() => handleFavoritePinToggle(thread)} className="gap-2">
                                                                    <Star
                                                                        size={14}
                                                                        className={
                                                                            thread.isFavoritePinned ? 'text-amber-500 fill-amber-500' : 'text-muted-foreground'
                                                                        }
                                                                    />
                                                                    {thread.isFavoritePinned
                                                                        ? t('sidebar.contextMenu.unpinFavorite')
                                                                        : t('sidebar.contextMenu.pinFavorite')}
                                                                </ContextMenuItem>
                                                            )}
                                                            {thread.sidebarPinSlot || pinnedThreads.length < 3 ? (
                                                                <ContextMenuItem
                                                                    disabled={pinUpdatingThreadIds.has(thread.id)}
                                                                    onClick={() => handleSidebarPinClick(thread)}
                                                                    className="gap-2"
                                                                >
                                                                    <Pin size={14} className={thread.sidebarPinSlot ? 'fill-current text-primary' : ''} />
                                                                    {thread.sidebarPinSlot ? t('sidebar.pinned.unpin') : t('sidebar.pinned.pin')}
                                                                </ContextMenuItem>
                                                            ) : (
                                                                <ContextMenuSub>
                                                                    <ContextMenuSubTrigger className="gap-2">
                                                                        <Pin size={14} />
                                                                        {t('sidebar.pinned.pin')}
                                                                    </ContextMenuSubTrigger>
                                                                    <ContextMenuSubContent className="w-64">
                                                                        {pinnedThreads.map(pinnedThread => (
                                                                            <ContextMenuItem
                                                                                key={pinnedThread.id}
                                                                                className="gap-2"
                                                                                onClick={() => void updateSidebarPin(thread, pinnedThread.sidebarPinSlot ?? 1)}
                                                                            >
                                                                                <span className="w-4 shrink-0 text-center text-[10px] tabular-nums text-muted-foreground">
                                                                                    {pinnedThread.sidebarPinSlot}
                                                                                </span>
                                                                                <span className="min-w-0 flex-1">
                                                                                    <span className="block truncate text-xs font-medium">
                                                                                        {pinnedThread.title === 'New Chat'
                                                                                            ? t('chat.newChat')
                                                                                            : pinnedThread.title}
                                                                                    </span>
                                                                                    <span className="block truncate text-[10px] text-muted-foreground">
                                                                                        {getWorkspaceDisplayName(
                                                                                            pinnedThread.workspaceId
                                                                                                ? (workspaceById.get(pinnedThread.workspaceId) ?? null)
                                                                                                : null
                                                                                        )}
                                                                                    </span>
                                                                                </span>
                                                                            </ContextMenuItem>
                                                                        ))}
                                                                    </ContextMenuSubContent>
                                                                </ContextMenuSub>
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
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </div>
                        {isWin98Theme && !collapsed && (
                            <div className="win98-status-bar">
                                <span className="win98-status-cell grow">{projectSummary.projectCount} projects</span>
                                <span className="win98-status-cell">{projectSummary.threadCount.toLocaleString()} threads</span>
                            </div>
                        )}
                    </div>
                    <div
                        className={cn(
                            'pointer-events-none absolute bottom-0 left-0 right-0 h-8 bg-gradient-to-t from-background dark:from-sidebar to-transparent z-20 transition-opacity duration-300',
                            canScrollDown ? 'opacity-80' : 'opacity-0'
                        )}
                    />
                </div>

                {!collapsed && (
                    <div className="px-2.5 pt-2.5 pb-2.5 flex items-center justify-between border-t border-border/20 dark:border-white/[0.06]">
                        <Button
                            ref={moreButtonRef}
                            variant="ghost"
                            size="icon"
                            data-state={isMoreMenuOpen ? 'open' : undefined}
                            className="rounded-lg data-[state=open]:bg-primary/15 dark:data-[state=open]:bg-primary/25"
                            onMouseEnter={openMoreMenu}
                            onMouseLeave={() => window.moreMenu?.scheduleClose()}
                            onClick={openMoreMenu}
                        >
                            <MoreHorizontal size={14} />
                        </Button>

                        <SettingsWindowChip className="ml-1" />

                        {/* Update Badge */}
                        {hasUpdate && (
                            <button
                                onClick={() => setIsUpdaterOpen(true)}
                                className={cn(
                                    'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap px-2.5 py-1 rounded-full text-[11px] font-medium tracking-[0.01em]',
                                    'bg-foreground/[0.05] hover:bg-foreground/[0.08]',
                                    'text-muted-foreground/80 hover:text-foreground',
                                    'transition-all duration-200'
                                )}
                                title={t('updater.updateAvailable')}
                            >
                                <ArrowUpCircle size={12} />
                                <span>{t(updateStatus?.status === 'update-downloaded' ? 'updater.badgeRestart' : 'updater.badge')}</span>
                            </button>
                        )}

                        {/* 结晶区 dock */}
                        <CrystalDock className="ml-auto mr-1" />

                        {/* Plugin Updates Badge */}
                        <PluginUpdatesBadge
                            compact={hasUpdate && actualWidth < 300}
                            className="rounded-full px-2.5 text-[11px] font-medium tracking-[0.01em] bg-foreground/[0.05] hover:bg-foreground/[0.08] text-muted-foreground/80 hover:text-foreground"
                        />
                    </div>
                )}

                {!collapsed && (
                    <div
                        className={cn(
                            'absolute top-0 right-0 w-1 h-full cursor-col-resize bg-transparent hover:bg-border/50 transition-colors duration-200 z-20',
                            isResizing && 'bg-border/70'
                        )}
                        title={onResetWidth ? t('layout.dividerHint') : undefined}
                        onMouseDown={handleMouseDown}
                        onDoubleClick={onResetWidth}
                    />
                )}

                {/* Updater Dialog */}
                <UpdaterDialog open={isUpdaterOpen} onOpenChange={setIsUpdaterOpen} />
                <ProjectCardDialog
                    workspace={cardWorkspace ? (listedWorkspaces.find(w => w.id === cardWorkspace.id) ?? cardWorkspace) : null}
                    threads={threads.filter(th => th.workspaceId === cardWorkspace?.id)}
                    open={!!cardWorkspace}
                    onClose={() => setCardWorkspace(null)}
                />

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

                <AlertDialog open={!!deleteConfirmWorkspace} onOpenChange={open => !open && setDeleteConfirmWorkspace(null)}>
                    <AlertDialogContent>
                        <AlertDialogHeader>
                            <AlertDialogTitle>
                                {t('workspace.deleteKeepThreads.title', {
                                    name: deleteConfirmWorkspace ? getWorkspaceDisplayName(deleteConfirmWorkspace.workspace) : '',
                                })}
                            </AlertDialogTitle>
                            <AlertDialogDescription>
                                {deleteConfirmWorkspace?.threadCount
                                    ? t('workspace.deleteKeepThreads.descriptionWithThreads', { count: deleteConfirmWorkspace.threadCount })
                                    : t('workspace.deleteKeepThreads.description')}
                            </AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                            <AlertDialogAction
                                onClick={handleDeleteWorkspaceConfirm}
                                className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            >
                                {t('workspace.deleteKeepThreads.confirm')}
                            </AlertDialogAction>
                        </AlertDialogFooter>
                    </AlertDialogContent>
                </AlertDialog>

                {/* Batch delete confirmation dialog */}
                <AlertDialog open={batchDeleteConfirm} onOpenChange={open => !open && setBatchDeleteConfirm(false)}>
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
        </>
    );
}
