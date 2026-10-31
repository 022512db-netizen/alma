import * as React from 'react';
import { SidebarSideToggle } from '@/components/herdr/SidebarSideToggle';
import { useNavigate, useLocation } from 'react-router-dom';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { threadDragProps } from '@/lib/references/dragDrop';
import { ThreadSplitPartnerLine } from '@/components/ThreadSplitPartnerLine';
import {
    ChevronDown,
    ChevronRight,
    Inbox,
    CheckCircle2,
    Clock,
    Archive,
    Star,
    Tag,
    MoreHorizontal,
    Pencil,
    Trash2,
    ListTodo,
    ArrowUpCircle,
    CheckSquare,
    Square,
    X,
    Compass,
    Copy,
} from 'lucide-react';
import { WorkingIndicator } from '@/components/WorkingIndicator';
import { usePromptAppsContext } from '@/contexts/PromptAppsContext';
import { useI18n, useSettings, useThreads } from '@/hooks';
import { isRealRenameBlur, useDoubleClickRenameGuard, useRenameOutsidePress } from '@/hooks/useInlineRename';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { useUnreadThreads } from '@/contexts/useUnreadThreads';
import { UpdaterDialog } from '@/components/UpdaterDialog';
import { isUpdateBadgeVisible, useSkippedUpdateVersion } from '@/lib/updateBadgeSkip';
import { PluginUpdatesBadge } from '@/components/PluginUpdatesBadge';
import { CrystalDock } from '@/components/crystal/CrystalDock';
import type { AutoUpdateStatusPayload } from '@/types';
import type { ChatThread } from '@/lib/newChatThreads';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { toast } from 'sonner';
import { copyThreadId } from '@/lib/copyThreadId';
import { threadBriefApiClient } from '@/services';
import { ThreadTitle } from './ThreadTitle';
import {
    ContextMenu,
    ContextMenuContent,
    ContextMenuItem,
    ContextMenuSeparator,
    ContextMenuTrigger,
    ContextMenuSub,
    ContextMenuSubTrigger,
    ContextMenuSubContent,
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
import { LabelDialog } from '@/components/LabelDialog';
import useSWR from 'swr';
import { threadLabelsApiClient } from '@/services/threadLabelsApiClient';
import { settingsSyncClient } from '@/lib/settingsSync';
import type { ThreadLabel } from '@/types/threadLabel';
import type { GTDStatus, ChatThreadMetadata } from '@/types/chat';
import { useSelfHealingVirtualizer } from '@/hooks/useSelfHealingVirtualizer';

interface GTDSidebarProps {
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

// Virtual item types for flattened list
type VirtualItem =
    | { type: 'section-header'; title: string; key: string }
    | {
          type: 'collapsible-header';
          title: string;
          icon: React.ElementType;
          count: number;
          isOpen: boolean;
          sectionKey: string;
          iconColor?: string;
          labelColor?: string;
      }
    | { type: 'thread'; thread: ChatThread; key: string; flatIndex: number }
    | { type: 'show-more'; sectionKey: string; remaining: number; isExpanded: boolean; key: string };

// Item heights for virtualization
const SECTION_HEADER_HEIGHT = 28;
const COLLAPSIBLE_HEADER_HEIGHT = 32;
const THREAD_HEIGHT = 36;
const SHOW_MORE_HEIGHT = 28;

// Maximum threads to show per section before "Show more"
const MAX_THREADS_PER_SECTION = 20;

/** Sections showing all their threads, kept across remounts for the session. */
let sessionExpandedSections = new Set<string>();

// GTD Status configuration
const GTD_STATUSES: { id: GTDStatus; icon: React.ElementType; labelKey: string }[] = [
    { id: 'inbox', icon: Inbox, labelKey: 'sidebar.gtd.inbox' },
    { id: 'todo', icon: ListTodo, labelKey: 'sidebar.gtd.todo' },
    { id: 'in_progress', icon: Clock, labelKey: 'sidebar.gtd.inProgress' },
    { id: 'done', icon: CheckCircle2, labelKey: 'sidebar.gtd.done' },
    { id: 'archived', icon: Archive, labelKey: 'sidebar.gtd.archived' },
];

// Memoized thread item component for performance
interface ThreadItemProps {
    thread: ChatThread;
    isActive: boolean;
    isHighlighted: boolean;
    isEditing: boolean;
    editingTitle: string;
    onEditingTitleChange: (title: string) => void;
    onSelect: () => void;
    onRenameClick: () => void;
    onRenameSubmit: () => void;
    onRenameCancel: () => void;
    onFavoriteToggle: () => void;
    onStatusChange: (status: GTDStatus) => void;
    onLabelToggle: (labelId: string) => void;
    onDeleteClick: () => void;
    onEnterSelectionMode: () => void;
    labels: ThreadLabel[];
    isGeneratingTitle: boolean;
    isUnread: boolean;
    newTitle?: string;
    onTitleAnimationComplete: () => void;
    t: (key: string) => string;
    // Selection mode props
    isSelectionMode: boolean;
    isSelected: boolean;
    onSelectionToggle: (e: React.MouseEvent) => void;
    selectedCount: number;
    onBatchStatusChange: (status: GTDStatus) => void;
    onBatchLabelToggle: (labelId: string) => void;
    onBatchDeleteClick: () => void;
    /** Ask Alma to read this conversation now — the explicit history backfill. */
    onSummarize: () => void;
    onBatchSummarize: () => void;
}

const ThreadItem = React.memo(function ThreadItem({
    thread,
    isActive,
    isHighlighted,
    isEditing,
    editingTitle,
    onEditingTitleChange,
    onSelect,
    onRenameClick,
    onRenameSubmit,
    onRenameCancel,
    onFavoriteToggle,
    onStatusChange,
    onLabelToggle,
    onDeleteClick,
    onEnterSelectionMode,
    labels,
    isGeneratingTitle,
    isUnread,
    newTitle,
    onTitleAnimationComplete,
    t,
    isSelectionMode,
    isSelected,
    onSelectionToggle,
    selectedCount,
    onBatchStatusChange,
    onBatchLabelToggle,
    onBatchDeleteClick,
    onSummarize,
    onBatchSummarize,
}: ThreadItemProps) {
    const renameInputRef = useRef<HTMLInputElement>(null);
    const isRenameFocusedRef = useRef(false);
    const metadata = thread.metadata as ChatThreadMetadata | undefined;
    const threadLabelIds = metadata?.labelIds || [];
    const currentStatus = metadata?.gtdStatus || 'inbox';

    useEffect(() => {
        if (isEditing) {
            const timer = setTimeout(() => {
                renameInputRef.current?.focus();
                renameInputRef.current?.select();
                isRenameFocusedRef.current = true;
            }, 100);
            return () => clearTimeout(timer);
        } else {
            isRenameFocusedRef.current = false;
        }
    }, [isEditing]);

    useRenameOutsidePress(isEditing, renameInputRef, onRenameSubmit);
    const { noteClick: noteRenameClick, allowsRename: allowsDoubleClickRename } = useDoubleClickRenameGuard();

    const handleClick = (e: React.MouseEvent) => {
        if (isSelectionMode) {
            onSelectionToggle(e);
        } else {
            noteRenameClick(thread.id, isActive);
            onSelect();
        }
    };

    return (
        <ContextMenu
            modal={false}
            onOpenChange={open => {
                // Prevent context menu from opening while rename input is active
                // to avoid Radix focus management stealing focus from the input
                if (open && isEditing) {
                    return;
                }
            }}
        >
            <ContextMenuTrigger asChild disabled={isEditing}>
                <div className="group relative px-2">
                    <Button
                        variant="ghost"
                        className={cn(
                            'w-full justify-start gap-2 h-auto min-h-8 py-1.5 px-2 font-normal relative',
                            isActive && !isSelectionMode && 'bg-muted',
                            isHighlighted && 'ring-2 ring-primary/50',
                            isSelectionMode && isSelected && 'bg-primary/20'
                        )}
                        onClick={handleClick}
                        onDoubleClick={() => {
                            if (!isSelectionMode && !isEditing && allowsDoubleClickRename(thread.id)) {
                                onRenameClick();
                            }
                        }}
                        // Drag the row onto a conversation to @ this thread there
                        // (not while its title is being edited: the drag would eat
                        // the input's text selection).
                        {...(isEditing || isSelectionMode
                            ? undefined
                            : threadDragProps(thread.id, thread.title === 'New Chat' ? t('chat.newChat') : thread.title))}
                    >
                        {isSelectionMode ? (
                            isSelected ? (
                                <CheckSquare size={14} className="text-primary shrink-0" />
                            ) : (
                                <Square size={14} className="text-muted-foreground shrink-0" />
                            )
                        ) : (
                            thread.isFavorited && <Star size={12} className="text-amber-500/50 fill-amber-500/50 shrink-0" />
                        )}
                        {/* Tagged 待办 by Alma, not by the user — hover says why,
                            in the user's own words, so the tag is never a mystery. */}
                        {!isSelectionMode && metadata?.autoTodo && currentStatus === 'todo' && (
                            <span className="shrink-0" title={`${t('sidebar.gtd.autoTagged')}: ${metadata.autoTodo.what}`}>
                                <ListTodo size={12} className="text-primary/50" />
                            </span>
                        )}
                        <div data-capture-redact="" className="flex-1 min-w-0 text-left">
                            {isEditing ? (
                                <input
                                    ref={renameInputRef}
                                    type="text"
                                    value={editingTitle}
                                    onChange={e => onEditingTitleChange(e.target.value)}
                                    onKeyDown={e => {
                                        e.stopPropagation();
                                        if (e.key === 'Enter') {
                                            e.preventDefault();
                                            onRenameSubmit();
                                        } else if (e.key === 'Escape') {
                                            e.preventDefault();
                                            onRenameCancel();
                                        }
                                    }}
                                    onBlur={e => {
                                        const blurred = e.currentTarget;
                                        setTimeout(() => {
                                            if (!isEditing) return;
                                            if (document.activeElement === renameInputRef.current) return;
                                            // A re-render remounted the input: move focus to the new one.
                                            if (!isRealRenameBlur(blurred, renameInputRef)) {
                                                renameInputRef.current?.focus();
                                                return;
                                            }
                                            if (isRenameFocusedRef.current) {
                                                onRenameSubmit();
                                            }
                                        }, 150);
                                    }}
                                    onClick={e => e.stopPropagation()}
                                    onMouseDown={e => e.stopPropagation()}
                                    onPointerDown={e => e.stopPropagation()}
                                    onContextMenu={e => e.stopPropagation()}
                                    className="w-full bg-transparent border-none outline-none text-sm p-0 m-0 focus:ring-0"
                                />
                            ) : (
                                <ThreadTitle
                                    title={thread.title === 'New Chat' ? t('chat.newChat') : thread.title}
                                    isGenerating={isGeneratingTitle}
                                    newTitle={newTitle}
                                    onAnimationComplete={onTitleAnimationComplete}
                                />
                            )}
                            {!isEditing && <ThreadSplitPartnerLine threadId={thread.id} />}
                        </div>
                    </Button>
                    {thread.isGenerating ? (
                        <WorkingIndicator className="absolute right-3 top-1/2 -translate-y-1/2" />
                    ) : (
                        isUnread && (
                            <span
                                className="absolute right-3 top-1/2 -translate-y-1/2 w-1.5 h-1.5 rounded-full bg-sky-400/70"
                                title={t('sidebar.unreadCompletion')}
                            />
                        )
                    )}
                </div>
            </ContextMenuTrigger>
            <ContextMenuContent className="w-56">
                {isSelectionMode && isSelected && selectedCount > 0 ? (
                    // Batch operations menu when in selection mode with selected items
                    <>
                        <ContextMenuSub>
                            <ContextMenuSubTrigger className="gap-2">
                                <ListTodo size={14} />
                                {t('sidebar.gtd.moveToStatus')}
                            </ContextMenuSubTrigger>
                            <ContextMenuSubContent>
                                {GTD_STATUSES.map(status => {
                                    const Icon = status.icon;
                                    return (
                                        <ContextMenuItem key={status.id} onClick={() => onBatchStatusChange(status.id)} className="gap-2">
                                            <Icon size={14} />
                                            {t(status.labelKey)}
                                        </ContextMenuItem>
                                    );
                                })}
                            </ContextMenuSubContent>
                        </ContextMenuSub>
                        {labels.length > 0 && (
                            <ContextMenuSub>
                                <ContextMenuSubTrigger className="gap-2">
                                    <Tag size={14} />
                                    {t('sidebar.gtd.toggleLabel')}
                                </ContextMenuSubTrigger>
                                <ContextMenuSubContent>
                                    {labels.map(label => (
                                        <ContextMenuItem key={label.id} onClick={() => onBatchLabelToggle(label.id)} className="gap-2">
                                            <div className="w-3 h-3 rounded-full shrink-0" style={{ backgroundColor: label.color }} />
                                            {label.name}
                                        </ContextMenuItem>
                                    ))}
                                </ContextMenuSubContent>
                            </ContextMenuSub>
                        )}
                        <ContextMenuSeparator />
                        <ContextMenuItem onClick={onBatchSummarize} className="gap-2">
                            <Compass size={14} />
                            {t('sidebar.gtd.summarizeSelected')}
                        </ContextMenuItem>
                        <ContextMenuSeparator />
                        <ContextMenuItem onClick={onBatchDeleteClick} className="gap-2 text-destructive focus:text-destructive">
                            <Trash2 size={14} />
                            {t('sidebar.gtd.deleteSelected')}
                        </ContextMenuItem>
                    </>
                ) : (
                    // Single item menu
                    <>
                        {!isSelectionMode && (
                            <>
                                <ContextMenuItem onClick={onEnterSelectionMode} className="gap-2">
                                    <CheckSquare size={14} />
                                    {t('sidebar.gtd.selectMode')}
                                </ContextMenuItem>
                                <ContextMenuSeparator />
                            </>
                        )}
                        <ContextMenuItem onClick={onRenameClick} className="gap-2">
                            <Pencil size={14} />
                            {t('sidebar.contextMenu.rename')}
                        </ContextMenuItem>
                        <ContextMenuItem onClick={() => copyThreadId(thread.id, t('common.copied'))} className="gap-2">
                            <Copy size={14} />
                            {t('sidebar.contextMenu.copyId')}
                        </ContextMenuItem>
                        <ShareWithTeamMenuItem thread={thread} />
                        <ContextMenuItem onClick={onFavoriteToggle} className="gap-2">
                            <Star size={14} className={thread.isFavorited ? 'text-amber-500/50 fill-amber-500/50' : ''} />
                            {thread.isFavorited ? t('sidebar.contextMenu.unfavorite') : t('sidebar.contextMenu.favorite')}
                        </ContextMenuItem>
                        <ContextMenuSeparator />
                        <ContextMenuSub>
                            <ContextMenuSubTrigger className="gap-2">
                                <ListTodo size={14} />
                                {t('sidebar.gtd.setStatus')}
                            </ContextMenuSubTrigger>
                            <ContextMenuSubContent>
                                {GTD_STATUSES.map(status => {
                                    const Icon = status.icon;
                                    const isStatusSelected = currentStatus === status.id;
                                    return (
                                        <ContextMenuItem key={status.id} onClick={() => onStatusChange(status.id)} className="gap-2">
                                            <Icon size={14} className={isStatusSelected ? 'text-primary' : ''} />
                                            {t(status.labelKey)}
                                            {isStatusSelected && <CheckCircle2 size={12} className="ml-auto text-primary" />}
                                        </ContextMenuItem>
                                    );
                                })}
                            </ContextMenuSubContent>
                        </ContextMenuSub>
                        {labels.length > 0 && (
                            <ContextMenuSub>
                                <ContextMenuSubTrigger className="gap-2">
                                    <Tag size={14} />
                                    {t('sidebar.gtd.setLabels')}
                                </ContextMenuSubTrigger>
                                <ContextMenuSubContent>
                                    {labels.map(label => {
                                        const hasLabel = threadLabelIds.includes(label.id);
                                        return (
                                            <ContextMenuItem key={label.id} onClick={() => onLabelToggle(label.id)} className="gap-2">
                                                <div className="w-3 h-3 rounded-full shrink-0" style={{ backgroundColor: label.color }} />
                                                {label.name}
                                                {hasLabel && <CheckCircle2 size={12} className="ml-auto text-primary" />}
                                            </ContextMenuItem>
                                        );
                                    })}
                                </ContextMenuSubContent>
                            </ContextMenuSub>
                        )}
                        <ContextMenuSeparator />
                        <ContextMenuItem onClick={onSummarize} className="gap-2">
                            <Compass size={14} />
                            {t('sidebar.gtd.summarize')}
                        </ContextMenuItem>
                        <ContextMenuSeparator />
                        <ContextMenuItem onClick={onDeleteClick} className="gap-2 text-destructive focus:text-destructive">
                            <Trash2 size={14} />
                            {t('sidebar.contextMenu.delete')}
                        </ContextMenuItem>
                    </>
                )}
            </ContextMenuContent>
        </ContextMenu>
    );
});

export function GTDSidebar({
    className,
    collapsed = false,
    width,
    onWidthChange,
    onResizingChange,
    onResetWidth,
    minWidth = 200,
    maxWidth = 400,
}: GTDSidebarProps) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const location = useLocation();
    const { settings, updateSettings } = useSettings();
    const [showExternalThreads, setShowExternalThreads] = useState(() => localStorage.getItem('alma-show-external-threads') === 'true');
    const { threads, highlightedThread, deleteThread, generatingTitleThreadIds, titleGeneratedMap, clearTitleGenerated, mutate } =
        useThreads(showExternalThreads);
    const { openManager } = usePromptAppsContext();
    const { unreadIds } = useUnreadThreads();
    const [isResizing, setIsResizing] = useState(false);
    const [startX, setStartX] = useState(0);
    const [startWidth, setStartWidth] = useState(0);
    const moreButtonRef = useRef<HTMLButtonElement>(null);
    const [isMoreMenuOpen, setIsMoreMenuOpen] = useState(false);
    const sidebarRef = useRef<HTMLDivElement>(null);
    const scrollContainerRef = useRef<HTMLDivElement>(null);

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

    // Collapsible section states - read from settings with defaults (collapsed = false)
    const gtdSections = settings?.ui?.gtdSidebarSections;
    const favoritesOpen = gtdSections?.favorites ?? false;
    const statusSections: Record<GTDStatus, boolean> = useMemo(
        () => ({
            inbox: gtdSections?.inbox ?? false,
            todo: gtdSections?.todo ?? false,
            in_progress: gtdSections?.in_progress ?? false,
            done: gtdSections?.done ?? false,
            archived: gtdSections?.archived ?? false,
        }),
        [gtdSections?.inbox, gtdSections?.todo, gtdSections?.in_progress, gtdSections?.done, gtdSections?.archived]
    );
    const labelSections = useMemo(() => gtdSections?.labels ?? {}, [gtdSections?.labels]);

    // "Show more" states per section, kept across the remount a trip to herdr causes
    const [expandedSections, setExpandedSections] = useState<Set<string>>(() => sessionExpandedSections);

    // Inline rename state
    const [editingThreadId, setEditingThreadId] = useState<string | null>(null);
    const [editingTitle, setEditingTitle] = useState('');

    // Platform detection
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

    // Sticky header state
    const [stickyHeaderIndex, setStickyHeaderIndex] = useState<number | null>(null);

    // Label dialog state
    const [labelDialogOpen, setLabelDialogOpen] = useState(false);
    const [editingLabel, setEditingLabel] = useState<ThreadLabel | null>(null);
    const [deleteLabelConfirm, setDeleteLabelConfirm] = useState<ThreadLabel | null>(null);

    // Fetch thread labels
    const { data: labels = [], mutate: mutateLabels } = useSWR<ThreadLabel[]>('thread-labels', () => threadLabelsApiClient.getThreadLabels(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    // Listen for labels sync from other windows (e.g., Settings window)
    useEffect(() => {
        const unsubscribe = settingsSyncClient.addSettingsListener(message => {
            if (message.type === 'labels_updated') {
                mutateLabels();
            }
        });
        return unsubscribe;
    }, [mutateLabels]);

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

    // Auto-expand section when a thread is highlighted (e.g., after clicking "New Chat")
    useEffect(() => {
        if (!highlightedThread || !settings) return;

        const thread = threads.find(t => t.id === highlightedThread);
        if (!thread) return;

        const metadata = thread.metadata as ChatThreadMetadata | undefined;
        const status = metadata?.gtdStatus || 'inbox';

        // Check if the status section is collapsed
        const currentSections = settings.ui?.gtdSidebarSections ?? {};
        const isStatusCollapsed = !(currentSections[status as keyof typeof currentSections] ?? false);

        if (isStatusCollapsed) {
            // Auto-expand the section containing the highlighted thread
            void updateSettings({
                ui: {
                    ...settings.ui,
                    gtdSidebarSections: {
                        ...currentSections,
                        [status]: true,
                    },
                },
            });
        }
    }, [highlightedThread, threads, settings, updateSettings]);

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

    // Categorize threads
    const categorizedThreads = useMemo(() => {
        const pinnedFavorites: ChatThread[] = [];
        const favorites: ChatThread[] = [];
        const byStatus: Record<GTDStatus, ChatThread[]> = {
            inbox: [],
            todo: [],
            in_progress: [],
            done: [],
            archived: [],
        };
        const byLabel: Record<string, ChatThread[]> = {};

        // Initialize label buckets
        labels.forEach(label => {
            byLabel[label.id] = [];
        });

        threads.forEach(thread => {
            // Add to favorites if flagged
            if (thread.isFavorited) {
                if (thread.isFavoritePinned) {
                    pinnedFavorites.push(thread);
                } else {
                    favorites.push(thread);
                }
            }

            // Add to status bucket
            const metadata = thread.metadata as ChatThreadMetadata | undefined;
            const status = metadata?.gtdStatus || 'inbox';
            byStatus[status].push(thread);

            // Add to label buckets
            const labelIds = metadata?.labelIds || [];
            labelIds.forEach(labelId => {
                if (byLabel[labelId]) {
                    byLabel[labelId].push(thread);
                }
            });
        });

        pinnedFavorites.sort((a, b) => {
            const aOrder = a.favoritePinnedOrder ?? 0;
            const bOrder = b.favoritePinnedOrder ?? 0;
            if (aOrder !== bOrder) return bOrder - aOrder;
            const timeDiff = new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime();
            if (timeDiff !== 0) return timeDiff;
            return a.id.localeCompare(b.id);
        });

        favorites.sort((a, b) => {
            const timeDiff = new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime();
            if (timeDiff !== 0) return timeDiff;
            return a.id.localeCompare(b.id);
        });

        return { pinnedFavorites, favorites, byStatus, byLabel };
    }, [threads, labels]);

    // Build flattened virtual items list with flat index for threads
    const { virtualItems, flatThreadList } = useMemo(() => {
        const items: VirtualItem[] = [];
        const flatThreads: ChatThread[] = [];

        // Helper to add threads for a section
        const addThreadsForSection = (threadsList: ChatThread[], sectionKey: string) => {
            const isExpanded = expandedSections.has(sectionKey);
            const displayCount = isExpanded ? threadsList.length : Math.min(MAX_THREADS_PER_SECTION, threadsList.length);

            for (let i = 0; i < displayCount; i++) {
                const flatIndex = flatThreads.length;
                flatThreads.push(threadsList[i]);
                items.push({ type: 'thread', thread: threadsList[i], key: `${sectionKey}-thread-${threadsList[i].id}`, flatIndex });
            }

            if (threadsList.length > MAX_THREADS_PER_SECTION) {
                items.push({
                    type: 'show-more',
                    sectionKey,
                    remaining: threadsList.length - MAX_THREADS_PER_SECTION,
                    isExpanded,
                    key: `${sectionKey}-show-more`,
                });
            }
        };

        // Favorites section
        const allFavoritesCount = categorizedThreads.pinnedFavorites.length + categorizedThreads.favorites.length;
        if (allFavoritesCount > 0) {
            items.push({
                type: 'collapsible-header',
                title: t('sidebar.gtd.favorites'),
                icon: Star,
                count: allFavoritesCount,
                isOpen: favoritesOpen,
                sectionKey: 'favorites',
                iconColor: 'text-amber-500/50',
            });
            if (favoritesOpen) {
                if (categorizedThreads.pinnedFavorites.length > 0) {
                    addThreadsForSection(categorizedThreads.pinnedFavorites, 'favorites-pinned');
                }
                if (categorizedThreads.favorites.length > 0) {
                    addThreadsForSection(categorizedThreads.favorites, 'favorites');
                }
            }
        }

        // Status section header
        items.push({ type: 'section-header', title: t('sidebar.gtd.status'), key: 'status-section-header' });

        // Each status
        GTD_STATUSES.forEach(status => {
            const threadsList = categorizedThreads.byStatus[status.id];
            if (threadsList.length > 0) {
                items.push({
                    type: 'collapsible-header',
                    title: t(status.labelKey),
                    icon: status.icon,
                    count: threadsList.length,
                    isOpen: statusSections[status.id],
                    sectionKey: `status-${status.id}`,
                });
                if (statusSections[status.id]) {
                    addThreadsForSection(threadsList, `status-${status.id}`);
                }
            }
        });

        // Labels section - always show header so users can right-click to add labels
        items.push({ type: 'section-header', title: t('sidebar.gtd.labels'), key: 'labels-section-header' });

        labels.forEach(label => {
            const threadsList = categorizedThreads.byLabel[label.id] || [];
            const isOpen = labelSections[label.id] ?? false;
            items.push({
                type: 'collapsible-header',
                title: label.name,
                icon: Tag,
                count: threadsList.length,
                isOpen,
                sectionKey: `label-${label.id}`,
                labelColor: label.color,
            });
            if (isOpen && threadsList.length > 0) {
                addThreadsForSection(threadsList, `label-${label.id}`);
            }
        });

        return { virtualItems: items, flatThreadList: flatThreads };
    }, [categorizedThreads, favoritesOpen, statusSections, labelSections, expandedSections, labels, t]);

    // Virtualizer
    const rowVirtualizer = useSelfHealingVirtualizer({
        count: virtualItems.length,
        getScrollElement: () => scrollContainerRef.current,
        estimateSize: index => {
            const item = virtualItems[index];
            switch (item.type) {
                case 'section-header':
                    return SECTION_HEADER_HEIGHT;
                case 'collapsible-header':
                    return COLLAPSIBLE_HEADER_HEIGHT;
                case 'thread':
                    return THREAD_HEIGHT;
                case 'show-more':
                    return SHOW_MORE_HEIGHT;
                default:
                    return THREAD_HEIGHT;
            }
        },
        overscan: 10,
        getItemKey: index => {
            const item = virtualItems[index];
            if (item.type === 'collapsible-header') return item.sectionKey;
            return item.key;
        },
    });

    // Update sticky header on scroll
    useEffect(() => {
        const scrollElement = scrollContainerRef.current;
        if (!scrollElement) return;

        const handleScroll = () => {
            const scrollTop = scrollElement.scrollTop;

            // Find the header that should be sticky
            // Walk through items and find the last header that's above the current scroll position
            let lastHeaderIndex: number | null = null;
            let cumulativeHeight = 0;

            for (let i = 0; i < virtualItems.length; i++) {
                const item = virtualItems[i];
                const itemHeight =
                    item.type === 'section-header'
                        ? SECTION_HEADER_HEIGHT
                        : item.type === 'collapsible-header'
                          ? COLLAPSIBLE_HEADER_HEIGHT
                          : item.type === 'thread'
                            ? THREAD_HEIGHT
                            : SHOW_MORE_HEIGHT;

                if (cumulativeHeight > scrollTop + itemHeight) {
                    // This item is below the viewport top, stop here
                    break;
                }

                if (item.type === 'section-header' || item.type === 'collapsible-header') {
                    // Only show sticky if this header has scrolled past the top
                    if (cumulativeHeight < scrollTop) {
                        lastHeaderIndex = i;
                    }
                }

                cumulativeHeight += itemHeight;
            }

            setStickyHeaderIndex(lastHeaderIndex);
        };

        scrollElement.addEventListener('scroll', handleScroll, { passive: true });
        return () => scrollElement.removeEventListener('scroll', handleScroll);
    }, [virtualItems]);

    // Section toggle handlers - persist to settings
    const toggleSection = useCallback(
        (sectionKey: string) => {
            if (!settings) return;

            const currentSections = settings.ui?.gtdSidebarSections ?? {};

            if (sectionKey === 'favorites') {
                void updateSettings({
                    ui: {
                        ...settings.ui,
                        gtdSidebarSections: {
                            ...currentSections,
                            favorites: !favoritesOpen,
                        },
                    },
                });
            } else if (sectionKey.startsWith('status-')) {
                const statusId = sectionKey.replace('status-', '') as GTDStatus;
                void updateSettings({
                    ui: {
                        ...settings.ui,
                        gtdSidebarSections: {
                            ...currentSections,
                            [statusId]: !statusSections[statusId],
                        },
                    },
                });
            } else if (sectionKey.startsWith('label-')) {
                const labelId = sectionKey.replace('label-', '');
                const currentLabelState = labelSections[labelId] ?? false;
                void updateSettings({
                    ui: {
                        ...settings.ui,
                        gtdSidebarSections: {
                            ...currentSections,
                            labels: {
                                ...currentSections.labels,
                                [labelId]: !currentLabelState,
                            },
                        },
                    },
                });
            }
        },
        [settings, updateSettings, favoritesOpen, statusSections, labelSections]
    );

    // Toggle "show more" for a section
    const toggleExpandSection = useCallback((sectionKey: string) => {
        setExpandedSections(prev => {
            const next = new Set(prev);
            if (next.has(sectionKey)) {
                next.delete(sectionKey);
            } else {
                next.add(sectionKey);
            }
            sessionExpandedSections = next;
            return next;
        });
    }, []);

    // Thread handlers
    const handleThreadSelect = useCallback(
        (thread: ChatThread) => {
            if (editingThreadId === thread.id) return;
            navigate(`/chat/${thread.id}`);
        },
        [editingThreadId, navigate]
    );

    const handleThreadDelete = async (thread: ChatThread, isActive: boolean) => {
        try {
            await deleteThread(thread.id);
            if (isActive) {
                navigate('/');
            }
        } catch (error) {
            console.error('Failed to delete thread:', error);
        }
    };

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
            return;
        }

        try {
            await chatThreadManager.updateThread(editingThreadId, { title: editingTitle.trim() });
            mutate();
        } catch (error) {
            console.error('Failed to rename thread:', error);
        }
        setEditingThreadId(null);
    }, [editingThreadId, editingTitle, mutate]);

    const handleRenameCancel = useCallback(() => {
        setEditingThreadId(null);
        setEditingTitle('');
    }, []);

    const handleFavoriteToggle = useCallback(
        async (thread: ChatThread) => {
            try {
                await chatThreadManager.updateThread(thread.id, {
                    isFavorited: !thread.isFavorited,
                    skipUpdatedAt: true,
                });
                mutate();
            } catch (error) {
                console.error('Failed to toggle favorite:', error);
            }
        },
        [mutate]
    );

    const handleStatusChange = useCallback(
        async (thread: ChatThread, newStatus: GTDStatus) => {
            try {
                const currentMetadata = (thread.metadata as ChatThreadMetadata) || {};
                await chatThreadManager.updateThread(thread.id, {
                    metadata: {
                        ...currentMetadata,
                        gtdStatus: newStatus,
                    },
                    skipUpdatedAt: true,
                });
                mutate();
            } catch (error) {
                console.error('Failed to change status:', error);
            }
        },
        [mutate]
    );

    const handleLabelToggle = useCallback(
        async (thread: ChatThread, labelId: string) => {
            try {
                const currentMetadata = (thread.metadata as ChatThreadMetadata) || {};
                const currentLabelIds = currentMetadata.labelIds || [];
                const hasLabel = currentLabelIds.includes(labelId);

                const newLabelIds = hasLabel ? currentLabelIds.filter(id => id !== labelId) : [...currentLabelIds, labelId];

                await chatThreadManager.updateThread(thread.id, {
                    metadata: {
                        ...currentMetadata,
                        labelIds: newLabelIds,
                    },
                    skipUpdatedAt: true,
                });
                mutate();
            } catch (error) {
                console.error('Failed to toggle label:', error);
            }
        },
        [mutate]
    );

    // Selection mode handlers
    const enterSelectionMode = useCallback(
        (threadId?: string) => {
            setIsSelectionMode(true);
            if (threadId) {
                setSelectedThreadIds(new Set([threadId]));
                // Find flat index for this thread
                const index = flatThreadList.findIndex(t => t.id === threadId);
                if (index !== -1) {
                    setLastSelectedIndex(index);
                }
            }
        },
        [flatThreadList]
    );

    const exitSelectionMode = useCallback(() => {
        setIsSelectionMode(false);
        setSelectedThreadIds(new Set());
        setLastSelectedIndex(null);
    }, []);

    const handleSelectionToggle = useCallback(
        (thread: ChatThread, flatIndex: number, e: React.MouseEvent) => {
            setSelectedThreadIds(prev => {
                const next = new Set(prev);

                if (e.shiftKey && lastSelectedIndex !== null) {
                    // Shift+click: select range
                    const start = Math.min(lastSelectedIndex, flatIndex);
                    const end = Math.max(lastSelectedIndex, flatIndex);
                    for (let i = start; i <= end; i++) {
                        if (flatThreadList[i]) {
                            next.add(flatThreadList[i].id);
                        }
                    }
                } else {
                    // Regular click: toggle selection
                    if (next.has(thread.id)) {
                        next.delete(thread.id);
                    } else {
                        next.add(thread.id);
                    }
                }

                return next;
            });
            setLastSelectedIndex(flatIndex);
        },
        [lastSelectedIndex, flatThreadList]
    );

    const selectAll = useCallback(() => {
        setSelectedThreadIds(new Set(flatThreadList.map(t => t.id)));
    }, [flatThreadList]);

    const deselectAll = useCallback(() => {
        setSelectedThreadIds(new Set());
    }, []);

    // Batch operations
    const handleBatchDelete = useCallback(async () => {
        const currentPath = location.pathname;
        const activeThreadId = currentPath.startsWith('/chat/') ? currentPath.replace('/chat/', '') : null;

        try {
            for (const threadId of selectedThreadIds) {
                await deleteThread(threadId);
            }

            if (activeThreadId && selectedThreadIds.has(activeThreadId)) {
                navigate('/');
            }

            exitSelectionMode();
        } catch (error) {
            console.error('Failed to batch delete threads:', error);
        }
        setBatchDeleteConfirm(false);
    }, [selectedThreadIds, deleteThread, navigate, location.pathname, exitSelectionMode]);

    const handleBatchStatusChange = useCallback(
        async (newStatus: GTDStatus) => {
            try {
                for (const threadId of selectedThreadIds) {
                    const thread = threads.find(t => t.id === threadId);
                    if (thread) {
                        const currentMetadata = (thread.metadata as ChatThreadMetadata) || {};
                        await chatThreadManager.updateThread(threadId, {
                            metadata: {
                                ...currentMetadata,
                                gtdStatus: newStatus,
                            },
                            skipUpdatedAt: true,
                        });
                    }
                }
                mutate();
                exitSelectionMode();
            } catch (error) {
                console.error('Failed to batch change status:', error);
            }
        },
        [selectedThreadIds, threads, mutate, exitSelectionMode]
    );

    /**
     * Explicit history backfill: the user pointing at conversations Alma has
     * never read. The automatic path deliberately ignores threads older than
     * the feature, so this is the only way they enter the pipeline — and it is
     * always the user's choice, never a sweep.
     */
    const handleSummarize = useCallback(
        async (threadIds: string[]) => {
            if (!threadIds.length) return;
            try {
                const result = await threadBriefApiClient.backfill(threadIds);
                toast.message(t('sidebar.gtd.summarizeQueued'), {
                    description: result.skipped.length ? `${result.queued.length} / ${threadIds.length}` : undefined,
                });
            } catch (error) {
                console.error('Failed to queue thread summaries:', error);
            }
            exitSelectionMode();
        },
        [t, exitSelectionMode]
    );

    const handleBatchLabelToggle = useCallback(
        async (labelId: string) => {
            try {
                for (const threadId of selectedThreadIds) {
                    const thread = threads.find(t => t.id === threadId);
                    if (thread) {
                        const currentMetadata = (thread.metadata as ChatThreadMetadata) || {};
                        const currentLabelIds = currentMetadata.labelIds || [];
                        const hasLabel = currentLabelIds.includes(labelId);
                        const newLabelIds = hasLabel ? currentLabelIds.filter(id => id !== labelId) : [...currentLabelIds, labelId];

                        await chatThreadManager.updateThread(threadId, {
                            metadata: {
                                ...currentMetadata,
                                labelIds: newLabelIds,
                            },
                            skipUpdatedAt: true,
                        });
                    }
                }
                mutate();
            } catch (error) {
                console.error('Failed to batch toggle label:', error);
            }
        },
        [selectedThreadIds, threads, mutate]
    );

    // Label save handler (create or update)
    const handleSaveLabel = useCallback(
        async (name: string, color: string) => {
            try {
                if (editingLabel) {
                    await threadLabelsApiClient.updateThreadLabel(editingLabel.id, { name, color });
                } else {
                    await threadLabelsApiClient.createThreadLabel({ name, color });
                }
                await mutateLabels();
                setLabelDialogOpen(false);
                setEditingLabel(null);
            } catch (error) {
                console.error('Failed to save label:', error);
            }
        },
        [editingLabel, mutateLabels]
    );

    // Open label dialog for editing
    const handleEditLabel = useCallback((label: ThreadLabel) => {
        setEditingLabel(label);
        setLabelDialogOpen(true);
    }, []);

    // Label delete handler
    const handleDeleteLabel = useCallback(async () => {
        if (!deleteLabelConfirm) return;

        try {
            await threadLabelsApiClient.deleteThreadLabel(deleteLabelConfirm.id);
            await mutateLabels();
            setDeleteLabelConfirm(null);
        } catch (error) {
            console.error('Failed to delete label:', error);
        }
    }, [deleteLabelConfirm, mutateLabels]);

    // Render a virtual item
    const renderVirtualItem = useCallback(
        (item: VirtualItem) => {
            switch (item.type) {
                case 'section-header':
                    // Add context menu for labels section
                    if (item.key === 'labels-section-header') {
                        return (
                            <ContextMenu>
                                <ContextMenuTrigger asChild>
                                    <div className="px-3 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground/60 cursor-default">
                                        {item.title}
                                    </div>
                                </ContextMenuTrigger>
                                <ContextMenuContent className="w-48">
                                    <ContextMenuItem onClick={() => setLabelDialogOpen(true)} className="gap-2">
                                        <Tag size={14} />
                                        {t('sidebar.gtd.addLabel')}
                                    </ContextMenuItem>
                                </ContextMenuContent>
                            </ContextMenu>
                        );
                    }
                    return <div className="px-3 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground/60">{item.title}</div>;

                case 'collapsible-header': {
                    const Icon = item.icon;
                    // User-created label names are private; the fixed GTD
                    // status sections (Inbox, Next, …) are not.
                    const isLabelHeader = item.sectionKey.startsWith('label-');
                    const headerButton = (
                        <button
                            className="flex items-center gap-2 w-full px-3 py-1.5 text-xs font-medium text-muted-foreground hover:text-foreground transition-colors"
                            onClick={() => toggleSection(item.sectionKey)}
                        >
                            {item.isOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                            {item.labelColor ? (
                                <div className="w-3 h-3 rounded-full shrink-0" style={{ backgroundColor: item.labelColor }} />
                            ) : (
                                <Icon size={14} className={item.iconColor} />
                            )}
                            <span data-capture-redact={isLabelHeader ? '' : undefined} className="flex-1 text-left">
                                {item.title}
                            </span>
                            <span className="text-[10px] tabular-nums">{item.count}</span>
                        </button>
                    );

                    // Add context menu for label headers
                    if (item.sectionKey.startsWith('label-')) {
                        const labelId = item.sectionKey.replace('label-', '');
                        const label = labels.find(l => l.id === labelId);
                        if (label) {
                            return (
                                <ContextMenu>
                                    <ContextMenuTrigger asChild>{headerButton}</ContextMenuTrigger>
                                    <ContextMenuContent className="w-48">
                                        <ContextMenuItem onClick={() => handleEditLabel(label)} className="gap-2">
                                            <Pencil size={14} />
                                            {t('sidebar.gtd.renameLabel')}
                                        </ContextMenuItem>
                                        <ContextMenuSeparator />
                                        <ContextMenuItem onClick={() => setDeleteLabelConfirm(label)} className="gap-2 text-destructive focus:text-destructive">
                                            <Trash2 size={14} />
                                            {t('sidebar.gtd.deleteLabel')}
                                        </ContextMenuItem>
                                    </ContextMenuContent>
                                </ContextMenu>
                            );
                        }
                    }

                    return headerButton;
                }

                case 'thread': {
                    const thread = item.thread;
                    const isActive = location.pathname === `/chat/${thread.id}`;
                    return (
                        <ThreadItem
                            thread={thread}
                            isActive={isActive}
                            isHighlighted={highlightedThread === thread.id}
                            isEditing={editingThreadId === thread.id}
                            editingTitle={editingTitle}
                            onEditingTitleChange={setEditingTitle}
                            onSelect={() => handleThreadSelect(thread)}
                            onRenameClick={() => handleRenameClick(thread)}
                            onRenameSubmit={handleRenameSubmit}
                            onRenameCancel={handleRenameCancel}
                            onFavoriteToggle={() => handleFavoriteToggle(thread)}
                            onStatusChange={status => handleStatusChange(thread, status)}
                            onLabelToggle={labelId => handleLabelToggle(thread, labelId)}
                            onDeleteClick={() => setDeleteConfirmThread({ thread, isActive })}
                            onEnterSelectionMode={() => enterSelectionMode(thread.id)}
                            labels={labels}
                            isGeneratingTitle={generatingTitleThreadIds.has(thread.id)}
                            isUnread={!thread.isGenerating && unreadIds.has(thread.id)}
                            newTitle={titleGeneratedMap.get(thread.id)}
                            onTitleAnimationComplete={() => clearTitleGenerated(thread.id)}
                            t={t}
                            isSelectionMode={isSelectionMode}
                            isSelected={selectedThreadIds.has(thread.id)}
                            onSelectionToggle={e => handleSelectionToggle(thread, item.flatIndex, e)}
                            selectedCount={selectedThreadIds.size}
                            onBatchStatusChange={handleBatchStatusChange}
                            onBatchLabelToggle={handleBatchLabelToggle}
                            onBatchDeleteClick={() => setBatchDeleteConfirm(true)}
                            onSummarize={() => void handleSummarize([thread.id])}
                            onBatchSummarize={() => void handleSummarize([...selectedThreadIds])}
                        />
                    );
                }

                case 'show-more':
                    return (
                        <button
                            className="w-full px-4 py-1.5 text-xs text-muted-foreground hover:text-foreground transition-colors text-center"
                            onClick={() => toggleExpandSection(item.sectionKey)}
                        >
                            {item.isExpanded ? t('sidebar.gtd.showLess') : t('sidebar.gtd.showMore', { count: item.remaining })}
                        </button>
                    );

                default:
                    return null;
            }
        },
        [
            toggleSection,
            toggleExpandSection,
            location.pathname,
            highlightedThread,
            editingThreadId,
            editingTitle,
            handleThreadSelect,
            handleRenameClick,
            handleRenameSubmit,
            handleRenameCancel,
            handleFavoriteToggle,
            handleStatusChange,
            handleLabelToggle,
            enterSelectionMode,
            labels,
            generatingTitleThreadIds,
            titleGeneratedMap,
            clearTitleGenerated,
            unreadIds,
            t,
            isSelectionMode,
            selectedThreadIds,
            handleSelectionToggle,
            handleBatchStatusChange,
            handleBatchLabelToggle,
            handleSummarize,
            handleEditLabel,
        ]
    );

    // Collapsed state - render minimal content
    if (collapsed) {
        return (
            <div
                ref={sidebarRef}
                className={cn(
                    'm-2.5 bg-background dark:bg-sidebar shadow-[0_8px_32px_-12px_rgba(15,23,42,0.35)] dark:shadow-[0_8px_32px_-12px_rgba(0,0,0,0.6)] flex flex-col relative overflow-hidden',
                    isMac ? 'rounded-[var(--window-card-radius)]' : 'rounded-md',
                    'h-[calc(100vh-1.25rem)]',
                    'border border-border/40 dark:border-white/[0.08]',
                    'opacity-0 pointer-events-none',
                    className
                )}
                style={{ width: actualWidth }}
            />
        );
    }

    return (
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
                className
            )}
            style={{
                width: actualWidth,
                transform: 'translateZ(0)',
                willChange: 'transform',
                backfaceVisibility: 'hidden',
            }}
        >
            {/* macOS drag area - same as Sidebar.tsx */}
            <div
                className="sidebar-titlebar-strip h-12 flex items-center bg-transparent relative z-10"
                onDoubleClick={e => {
                    const target = e.target as HTMLElement;
                    if (target.closest('button, input, textarea, select, a, [role="button"], [data-no-zoom]')) return;
                    window.windowControls?.maximize?.().catch(() => {});
                }}
                style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
            ></div>

            {/* Selection mode header */}
            {isSelectionMode && (
                <div className="px-3 py-2 border-b flex items-center justify-between bg-muted/50 relative z-10">
                    <div className="flex items-center gap-2">
                        <span className="text-xs font-medium">{t('sidebar.gtd.selected', { count: selectedThreadIds.size })}</span>
                        <button
                            className="text-xs text-primary hover:underline"
                            onClick={selectedThreadIds.size === flatThreadList.length ? deselectAll : selectAll}
                        >
                            {selectedThreadIds.size === flatThreadList.length ? t('sidebar.gtd.deselectAll') : t('sidebar.gtd.selectAll')}
                        </button>
                    </div>
                    <Button variant="ghost" size="icon" className="h-6 w-6" onClick={exitSelectionMode}>
                        <X size={14} />
                    </Button>
                </div>
            )}

            {/* Virtualized scrollable content with sticky header overlay */}
            <SidebarSideToggle />
            <div className="flex-1 flex flex-col relative z-10 min-h-0">
                {/* Sticky header overlay - absolutely positioned, doesn't affect layout */}
                {stickyHeaderIndex !== null && virtualItems[stickyHeaderIndex] && (
                    <div
                        className="absolute top-0 left-0 right-0 z-20 bg-background dark:bg-sidebar pointer-events-auto"
                        style={{
                            boxShadow: '0 1px 3px rgba(0,0,0,0.1)',
                        }}
                    >
                        {(() => {
                            const item = virtualItems[stickyHeaderIndex];
                            if (item.type === 'section-header') {
                                return (
                                    <div className="px-3 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground/60 bg-background dark:bg-sidebar">
                                        {item.title}
                                    </div>
                                );
                            } else if (item.type === 'collapsible-header') {
                                const Icon = item.icon;
                                return (
                                    <button
                                        className="flex items-center gap-2 w-full px-3 py-1.5 text-xs font-medium text-muted-foreground hover:text-foreground transition-colors bg-background dark:bg-sidebar"
                                        onClick={() => toggleSection(item.sectionKey)}
                                    >
                                        {item.isOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                                        {item.labelColor ? (
                                            <div className="w-3 h-3 rounded-full shrink-0" style={{ backgroundColor: item.labelColor }} />
                                        ) : (
                                            <Icon size={14} className={item.iconColor} />
                                        )}
                                        <span className="flex-1 text-left">{item.title}</span>
                                        <span className="text-[10px] tabular-nums">{item.count}</span>
                                    </button>
                                );
                            }
                            return null;
                        })()}
                    </div>
                )}
                <ContextMenu>
                    <ContextMenuTrigger asChild>
                        <div ref={scrollContainerRef} className="flex-1 overflow-y-auto overflow-x-hidden min-h-0">
                            <div
                                style={{
                                    height: Math.max(rowVirtualizer.getTotalSize(), 200),
                                    width: '100%',
                                    position: 'relative',
                                }}
                            >
                                {rowVirtualizer.getVirtualItems().map(virtualRow => {
                                    const item = virtualItems[virtualRow.index];
                                    return (
                                        <div
                                            key={virtualRow.key}
                                            data-index={virtualRow.index}
                                            ref={rowVirtualizer.measureElement}
                                            style={{
                                                position: 'absolute',
                                                top: 0,
                                                left: 0,
                                                width: '100%',
                                                transform: `translateY(${virtualRow.start}px)`,
                                            }}
                                        >
                                            {renderVirtualItem(item)}
                                        </div>
                                    );
                                })}
                            </div>
                        </div>
                    </ContextMenuTrigger>
                    <ContextMenuContent className="w-48">
                        <ContextMenuItem onClick={() => setLabelDialogOpen(true)} className="gap-2">
                            <Tag size={14} />
                            {t('sidebar.gtd.addLabel')}
                        </ContextMenuItem>
                    </ContextMenuContent>
                </ContextMenu>
            </div>

            {/* Selection mode action bar */}
            {isSelectionMode && selectedThreadIds.size > 0 && (
                <div className="p-2 border-t bg-muted/50 relative z-10">
                    <ContextMenu>
                        <ContextMenuTrigger asChild>
                            <Button variant="outline" size="sm" className="w-full justify-center gap-2">
                                <MoreHorizontal size={14} />
                                {t('sidebar.gtd.batchActions')}
                            </Button>
                        </ContextMenuTrigger>
                        <ContextMenuContent className="w-56">
                            <ContextMenuSub>
                                <ContextMenuSubTrigger className="gap-2">
                                    <ListTodo size={14} />
                                    {t('sidebar.gtd.moveToStatus')}
                                </ContextMenuSubTrigger>
                                <ContextMenuSubContent>
                                    {GTD_STATUSES.map(status => {
                                        const Icon = status.icon;
                                        return (
                                            <ContextMenuItem key={status.id} onClick={() => handleBatchStatusChange(status.id)} className="gap-2">
                                                <Icon size={14} />
                                                {t(status.labelKey)}
                                            </ContextMenuItem>
                                        );
                                    })}
                                </ContextMenuSubContent>
                            </ContextMenuSub>
                            {labels.length > 0 && (
                                <ContextMenuSub>
                                    <ContextMenuSubTrigger className="gap-2">
                                        <Tag size={14} />
                                        {t('sidebar.gtd.toggleLabel')}
                                    </ContextMenuSubTrigger>
                                    <ContextMenuSubContent>
                                        {labels.map(label => (
                                            <ContextMenuItem key={label.id} onClick={() => handleBatchLabelToggle(label.id)} className="gap-2">
                                                <div className="w-3 h-3 rounded-full shrink-0" style={{ backgroundColor: label.color }} />
                                                {label.name}
                                            </ContextMenuItem>
                                        ))}
                                    </ContextMenuSubContent>
                                </ContextMenuSub>
                            )}
                            <ContextMenuSeparator />
                            <ContextMenuItem onClick={() => setBatchDeleteConfirm(true)} className="gap-2 text-destructive focus:text-destructive">
                                <Trash2 size={14} />
                                {t('sidebar.gtd.deleteSelected', { count: selectedThreadIds.size })}
                            </ContextMenuItem>
                        </ContextMenuContent>
                    </ContextMenu>
                </div>
            )}

            {/* Footer - hide in selection mode */}
            {!isSelectionMode && (
                <div className="p-2 flex items-center justify-between relative z-10">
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

                    {/* Update Badge */}
                    {hasUpdate && (
                        <button
                            onClick={() => setIsUpdaterOpen(true)}
                            className={cn(
                                'flex shrink-0 items-center gap-1.5 whitespace-nowrap px-2 py-1 rounded-md text-xs',
                                'bg-primary/15 hover:bg-primary/25',
                                'text-primary hover:text-primary',
                                'transition-colors duration-150'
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
                    <PluginUpdatesBadge compact={hasUpdate && actualWidth < 300} />
                </div>
            )}

            {/* Resize handle */}
            <div
                className={cn(
                    'absolute top-0 right-0 w-1 h-full cursor-col-resize bg-transparent hover:bg-border/50 transition-colors z-20',
                    isResizing && 'bg-border'
                )}
                title={onResetWidth ? t('layout.dividerHint') : undefined}
                onMouseDown={handleMouseDown}
                onDoubleClick={onResetWidth}
            />

            {/* Delete confirmation dialog */}
            <AlertDialog open={!!deleteConfirmThread} onOpenChange={() => setDeleteConfirmThread(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('sidebar.deleteConfirm.title')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('sidebar.deleteConfirm.description')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            onClick={() => {
                                if (deleteConfirmThread) {
                                    void handleThreadDelete(deleteConfirmThread.thread, deleteConfirmThread.isActive);
                                }
                                setDeleteConfirmThread(null);
                            }}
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
                        <AlertDialogTitle>{t('sidebar.gtd.batchDeleteTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('sidebar.gtd.batchDeleteDesc', { count: selectedThreadIds.size })}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            onClick={handleBatchDelete}
                        >
                            {t('common.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>

            {/* Label dialog (create/edit) */}
            <LabelDialog
                open={labelDialogOpen}
                onOpenChange={open => {
                    setLabelDialogOpen(open);
                    if (!open) setEditingLabel(null);
                }}
                label={editingLabel}
                onSave={handleSaveLabel}
            />

            {/* Label delete confirmation dialog */}
            <AlertDialog open={!!deleteLabelConfirm} onOpenChange={open => !open && setDeleteLabelConfirm(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('sidebar.gtd.deleteLabelTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('sidebar.gtd.deleteLabelDesc')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            onClick={handleDeleteLabel}
                        >
                            {t('common.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>

            {/* Updater dialog */}
            <UpdaterDialog open={isUpdaterOpen} onOpenChange={setIsUpdaterOpen} />
        </div>
    );
}
