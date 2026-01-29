import * as React from 'react';
import { useNavigate, useLocation } from 'react-router-dom';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import {
    ChevronDown,
    ChevronRight,
    Cog,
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
    ImageIcon,
    Music,
    ArrowUpCircle,
    CheckSquare,
    Square,
    X,
} from 'lucide-react';
import { PromptAppsMenuItems } from '@/components/prompt-apps/PromptAppsMenu';
import { usePromptAppsContext } from '@/contexts/PromptAppsContext';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n, useSettings, useThreads } from '@/hooks';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { UpdaterDialog } from '@/components/UpdaterDialog';
import type { AutoUpdateStatusPayload } from '@/types';
import type { ChatThread } from '@/lib/newChatThreads';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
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
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { LABEL_COLORS } from '@/types/threadLabel';
import useSWR from 'swr';
import { threadLabelsApiClient } from '@/services/threadLabelsApiClient';
import type { ThreadLabel } from '@/types/threadLabel';
import type { GTDStatus, ChatThreadMetadata } from '@/types/chat';
import { useVirtualizer } from '@tanstack/react-virtual';

interface GTDSidebarProps {
    className?: string;
    collapsed?: boolean;
    onToggle?: () => void;
    width?: number;
    onWidthChange?: (width: number) => void;
    onResizingChange?: (isResizing: boolean) => void;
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

    const handleClick = (e: React.MouseEvent) => {
        if (isSelectionMode) {
            onSelectionToggle(e);
        } else {
            onSelect();
        }
    };

    return (
        <ContextMenu>
            <ContextMenuTrigger asChild>
                <div className="group relative px-2">
                    <Button
                        variant="ghost"
                        className={cn(
                            'w-full justify-start gap-2 h-8 px-2 font-normal relative',
                            isActive && !isSelectionMode && 'bg-muted',
                            isHighlighted && 'ring-2 ring-primary/50',
                            isSelectionMode && isSelected && 'bg-primary/20'
                        )}
                        onClick={handleClick}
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
                        <div className="flex-1 min-w-0 text-left">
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
                                    onBlur={() => {
                                        setTimeout(() => {
                                            if (isRenameFocusedRef.current && document.activeElement !== renameInputRef.current) {
                                                onRenameSubmit();
                                            }
                                        }, 100);
                                    }}
                                    onClick={e => e.stopPropagation()}
                                    onMouseDown={e => e.stopPropagation()}
                                    className="w-full bg-transparent border-none outline-none text-sm p-0 m-0 focus:ring-0"
                                />
                            ) : (
                                <ThreadTitle
                                    title={thread.title}
                                    isGenerating={isGeneratingTitle}
                                    newTitle={newTitle}
                                    onAnimationComplete={onTitleAnimationComplete}
                                />
                            )}
                        </div>
                    </Button>
                    {thread.isGenerating && (
                        <span className="absolute right-3 top-1/2 -translate-y-1/2 w-1.5 h-1.5 rounded-full bg-muted-foreground/60 animate-pulse" />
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

export function GTDSidebar({ className, collapsed = false, width, onWidthChange, onResizingChange, minWidth = 200, maxWidth = 400 }: GTDSidebarProps) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const location = useLocation();
    const { settings, updateSettings } = useSettings();
    const { threads, highlightedThread, deleteThread, generatingTitleThreadIds, titleGeneratedMap, clearTitleGenerated, mutate } = useThreads();
    const { openManager, openRunner } = usePromptAppsContext();
    const [isResizing, setIsResizing] = useState(false);
    const [startX, setStartX] = useState(0);
    const [startWidth, setStartWidth] = useState(0);
    const [isSettingsClicked, setIsSettingsClicked] = useState(false);
    const [isMoreMenuOpen, setIsMoreMenuOpen] = useState(false);
    const moreMenuCloseTimerRef = useRef<number | null>(null);
    const sidebarRef = useRef<HTMLDivElement>(null);
    const scrollContainerRef = useRef<HTMLDivElement>(null);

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

    // "Show more" states per section
    const [expandedSections, setExpandedSections] = useState<Set<string>>(new Set());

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

    // Label creation dialog state
    const [labelDialogOpen, setLabelDialogOpen] = useState(false);
    const [newLabelName, setNewLabelName] = useState('');
    const [newLabelColor, setNewLabelColor] = useState<string>(LABEL_COLORS[0]);

    // Label editing state
    const [editingLabel, setEditingLabel] = useState<ThreadLabel | null>(null);
    const [editLabelName, setEditLabelName] = useState('');
    const [editLabelColor, setEditLabelColor] = useState<string>(LABEL_COLORS[0]);
    const [deleteLabelConfirm, setDeleteLabelConfirm] = useState<ThreadLabel | null>(null);

    // Fetch thread labels
    const { data: labels = [], mutate: mutateLabels } = useSWR<ThreadLabel[]>('thread-labels', () => threadLabelsApiClient.getThreadLabels(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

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

    const hasUpdate = updateStatus?.status === 'update-available' || updateStatus?.status === 'update-downloaded';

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
                favorites.push(thread);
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

        return { favorites, byStatus, byLabel };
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
        if (categorizedThreads.favorites.length > 0) {
            items.push({
                type: 'collapsible-header',
                title: t('sidebar.gtd.favorites'),
                icon: Star,
                count: categorizedThreads.favorites.length,
                isOpen: favoritesOpen,
                sectionKey: 'favorites',
                iconColor: 'text-amber-500/50',
            });
            if (favoritesOpen) {
                addThreadsForSection(categorizedThreads.favorites, 'favorites');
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
    const rowVirtualizer = useVirtualizer({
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

    // Label creation handler
    const handleCreateLabel = useCallback(async () => {
        if (!newLabelName.trim()) return;

        try {
            await threadLabelsApiClient.createThreadLabel({
                name: newLabelName.trim(),
                color: newLabelColor,
            });
            await mutateLabels();
            setLabelDialogOpen(false);
            setNewLabelName('');
            setNewLabelColor(LABEL_COLORS[0]);
        } catch (error) {
            console.error('Failed to create label:', error);
        }
    }, [newLabelName, newLabelColor, mutateLabels]);

    // Label edit handler
    const handleEditLabel = useCallback((label: ThreadLabel) => {
        setEditingLabel(label);
        setEditLabelName(label.name);
        setEditLabelColor(label.color);
    }, []);

    // Label update handler
    const handleUpdateLabel = useCallback(async () => {
        if (!editingLabel || !editLabelName.trim()) return;

        try {
            await threadLabelsApiClient.updateThreadLabel(editingLabel.id, {
                name: editLabelName.trim(),
                color: editLabelColor,
            });
            await mutateLabels();
            setEditingLabel(null);
            setEditLabelName('');
            setEditLabelColor(LABEL_COLORS[0]);
        } catch (error) {
            console.error('Failed to update label:', error);
        }
    }, [editingLabel, editLabelName, editLabelColor, mutateLabels]);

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
                            <span className="flex-1 text-left">{item.title}</span>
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
            t,
            isSelectionMode,
            selectedThreadIds,
            handleSelectionToggle,
            handleBatchStatusChange,
            handleBatchLabelToggle,
            handleEditLabel,
        ]
    );

    // Collapsed state - render minimal content
    if (collapsed) {
        return (
            <div
                ref={sidebarRef}
                className={cn(
                    'm-2.5 bg-background dark:bg-sidebar shadow-lg flex flex-col relative overflow-hidden',
                    isMac ? 'rounded-[18px]' : 'rounded-md',
                    'h-[calc(100vh-1.25rem)]',
                    'border border-white/30 dark:border-white/20',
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
                'm-2.5 bg-background dark:bg-sidebar shadow-lg flex flex-col relative overflow-hidden',
                isMac ? 'rounded-[18px]' : 'rounded-md',
                'h-[calc(100vh-1.25rem)]',
                'border border-white/30 dark:border-white/20',
                isMac &&
                    'before:absolute before:inset-0 before:rounded-[18px] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none dark:before:hidden',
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
            <div className="h-12 flex items-center bg-transparent relative z-10" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}></div>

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
                    <Popover
                        open={isMoreMenuOpen}
                        onOpenChange={open => {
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

            {/* Resize handle */}
            <div
                className={cn(
                    'absolute top-0 right-0 w-1 h-full cursor-col-resize bg-transparent hover:bg-border/50 transition-colors z-20',
                    isResizing && 'bg-border'
                )}
                onMouseDown={handleMouseDown}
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

            {/* Label creation dialog */}
            <Dialog open={labelDialogOpen} onOpenChange={setLabelDialogOpen}>
                <DialogContent className="sm:max-w-[400px]">
                    <DialogHeader>
                        <DialogTitle className="flex items-center gap-2">
                            <div className="w-4 h-4 rounded-full shrink-0" style={{ backgroundColor: newLabelColor }} />
                            {t('sidebar.gtd.addLabel')}
                        </DialogTitle>
                        <DialogDescription>{t('sidebar.gtd.addLabelDesc')}</DialogDescription>
                    </DialogHeader>
                    <div className="space-y-5 py-2 px-6">
                        <div>
                            <label className="block text-sm font-medium mb-2">{t('sidebar.gtd.labelName')}</label>
                            <Input
                                value={newLabelName}
                                onChange={e => setNewLabelName(e.target.value)}
                                placeholder={t('sidebar.gtd.labelNamePlaceholder')}
                                onKeyDown={e => {
                                    if (e.key === 'Enter' && newLabelName.trim()) {
                                        handleCreateLabel();
                                    }
                                }}
                                autoFocus
                            />
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-3">{t('sidebar.gtd.labelColor')}</label>
                            <div className="grid grid-cols-5 gap-3">
                                {LABEL_COLORS.map(color => (
                                    <button
                                        key={color}
                                        onClick={() => setNewLabelColor(color)}
                                        className={cn(
                                            'w-10 h-10 rounded-full transition-all border-2 shadow-sm',
                                            newLabelColor === color
                                                ? 'border-foreground scale-110 shadow-md'
                                                : 'border-transparent hover:scale-105 hover:shadow-md'
                                        )}
                                        style={{ backgroundColor: color }}
                                    />
                                ))}
                            </div>
                        </div>
                    </div>
                    <DialogFooter className="gap-2 sm:gap-0">
                        <Button variant="outline" onClick={() => setLabelDialogOpen(false)}>
                            {t('common.cancel')}
                        </Button>
                        <Button onClick={handleCreateLabel} disabled={!newLabelName.trim()}>
                            {t('common.create')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* Label edit dialog */}
            <Dialog open={!!editingLabel} onOpenChange={open => !open && setEditingLabel(null)}>
                <DialogContent className="sm:max-w-[400px]">
                    <DialogHeader>
                        <DialogTitle className="flex items-center gap-2">
                            <div className="w-4 h-4 rounded-full shrink-0" style={{ backgroundColor: editLabelColor }} />
                            {t('sidebar.gtd.editLabel')}
                        </DialogTitle>
                        <DialogDescription>{t('sidebar.gtd.editLabelDesc')}</DialogDescription>
                    </DialogHeader>
                    <div className="space-y-5 py-2 px-6">
                        <div>
                            <label className="block text-sm font-medium mb-2">{t('sidebar.gtd.labelName')}</label>
                            <Input
                                value={editLabelName}
                                onChange={e => setEditLabelName(e.target.value)}
                                placeholder={t('sidebar.gtd.labelNamePlaceholder')}
                                onKeyDown={e => {
                                    if (e.key === 'Enter' && editLabelName.trim()) {
                                        handleUpdateLabel();
                                    }
                                }}
                                autoFocus
                            />
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-3">{t('sidebar.gtd.labelColor')}</label>
                            <div className="grid grid-cols-5 gap-3">
                                {LABEL_COLORS.map(color => (
                                    <button
                                        key={color}
                                        onClick={() => setEditLabelColor(color)}
                                        className={cn(
                                            'w-10 h-10 rounded-full transition-all border-2 shadow-sm',
                                            editLabelColor === color
                                                ? 'border-foreground scale-110 shadow-md'
                                                : 'border-transparent hover:scale-105 hover:shadow-md'
                                        )}
                                        style={{ backgroundColor: color }}
                                    />
                                ))}
                            </div>
                        </div>
                    </div>
                    <DialogFooter className="gap-2 sm:gap-0">
                        <Button variant="outline" onClick={() => setEditingLabel(null)}>
                            {t('common.cancel')}
                        </Button>
                        <Button onClick={handleUpdateLabel} disabled={!editLabelName.trim()}>
                            {t('common.save')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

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
