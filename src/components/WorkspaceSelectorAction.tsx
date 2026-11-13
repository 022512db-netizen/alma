import { useState, useEffect, useCallback, useMemo, useRef, memo } from 'react';
import { Folder, FolderOpenIcon, FolderXIcon, PlusIcon, RefreshCwIcon, CheckIcon, Blocks, GitBranchIcon, SearchIcon, ServerIcon } from 'lucide-react';
import { toast } from 'sonner';

import { Action } from '@/components/ai-elements/actions';
import { RemoteFolderPicker } from '@/components/RemoteFolderPicker';
import { Button } from '@/components/ui/button';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useI18n } from '@/hooks';
import { newChatThreadManager } from '@/lib/newChatThreads';
import { cn } from '@/lib/utils';
import { workspaceDisplayName } from '@/lib/workspaceDisplay';
import { workspaceApiClient, type Workspace, type RemoteHostStatus, type BroadcastMessage } from '@/services';

type WorkspaceSelectorActionProps = {
    currentWorkspaceId?: string | null;
    threadHasMessages: boolean;
    onWorkspaceChange: (workspaceId: string | null) => void;
    disabled?: boolean;
    enableArtifacts?: boolean;
    onArtifactsChange?: (value: boolean) => void;
    /** Per-thread worktree choice; null/undefined follows the workspace's autoWorktree setting */
    useWorktree?: boolean | null;
    onUseWorktreeChange?: (value: boolean) => void;
};

export const WorkspaceSelectorAction = memo(function WorkspaceSelectorAction({
    currentWorkspaceId,
    threadHasMessages,
    onWorkspaceChange,
    disabled,
    enableArtifacts = false,
    onArtifactsChange,
    useWorktree = null,
    onUseWorktreeChange,
}: WorkspaceSelectorActionProps) {
    const { t } = useI18n();
    const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
    const [currentWorkspace, setCurrentWorkspace] = useState<Workspace | null>(null);
    const [isLoading, setIsLoading] = useState(false);
    const [isRefreshing, setIsRefreshing] = useState(false);
    const [isOpen, setIsOpen] = useState(false);
    const [searchQuery, setSearchQuery] = useState('');
    const [remotePickerOpen, setRemotePickerOpen] = useState(false);
    const [remoteHostNames, setRemoteHostNames] = useState<Record<string, string>>({});
    const [remoteHostStatuses, setRemoteHostStatuses] = useState<Record<string, RemoteHostStatus>>({});
    const [isReconnecting, setIsReconnecting] = useState(false);

    // Load workspaces (backend already excludes worktrees by default)
    const loadWorkspaces = useCallback(async () => {
        try {
            const list = await workspaceApiClient.getWorkspaces();
            setWorkspaces(list);
            // Remote projects render a host badge + status — resolve only when needed.
            if (list.some(w => w.remoteHostId)) {
                try {
                    const hosts = await workspaceApiClient.getRemoteHosts();
                    setRemoteHostNames(Object.fromEntries(hosts.map(h => [h.id, h.name])));
                    setRemoteHostStatuses(Object.fromEntries(hosts.filter(h => h.status).map(h => [h.id, h.status!])));
                } catch {
                    /* badge falls back to a bare server icon */
                }
            }
        } catch (error) {
            console.error('Failed to load workspaces:', error);
        }
    }, []);

    // Live connect/disconnect transitions pushed by the server on every exec.
    useEffect(() => {
        return newChatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type !== 'remote_host_status') return;
            const { hostId, status } = message.data as { hostId: string; status: RemoteHostStatus };
            if (hostId) setRemoteHostStatuses(prev => ({ ...prev, [hostId]: status }));
        });
    }, []);

    const handleReconnect = useCallback(async (hostId: string) => {
        setIsReconnecting(true);
        try {
            const result = await workspaceApiClient.testRemoteHost(hostId);
            setRemoteHostStatuses(prev => ({
                ...prev,
                [hostId]: { state: result.ok ? 'connected' : 'error', checkedAt: new Date().toISOString(), latencyMs: result.latencyMs, error: result.error },
            }));
        } catch {
            /* the status broadcast reflects the failure either way */
        } finally {
            setIsReconnecting(false);
        }
    }, []);

    // Refresh workspaces with loading indicator
    const handleRefresh = useCallback(async () => {
        setIsRefreshing(true);
        try {
            await loadWorkspaces();
        } finally {
            setIsRefreshing(false);
        }
    }, [loadWorkspaces]);

    // Load current workspace details
    useEffect(() => {
        if (currentWorkspaceId) {
            workspaceApiClient
                .getWorkspace(currentWorkspaceId)
                .then(setCurrentWorkspace)
                .catch(err => {
                    console.error('Failed to load current workspace:', err);
                    setCurrentWorkspace(null);
                });
        } else {
            setCurrentWorkspace(null);
        }
    }, [currentWorkspaceId]);

    // Load workspaces on mount and when selector opens
    useEffect(() => {
        loadWorkspaces();
    }, [loadWorkspaces]);

    // Refresh workspaces when selector opens; always start unfiltered
    useEffect(() => {
        if (isOpen) {
            loadWorkspaces();
            setSearchQuery('');
        }
    }, [isOpen, loadWorkspaces]);

    const filteredWorkspaces = useMemo(() => {
        const query = searchQuery.trim().toLowerCase();
        if (!query) return workspaces;
        return workspaces.filter(workspace => workspace.name.toLowerCase().includes(query) || workspace.path.toLowerCase().includes(query));
    }, [workspaces, searchQuery]);

    // Center the selected project in the list when the popover opens (or the
    // list arrives after opening) — otherwise a selection far down the list
    // is invisible until the user scrolls.
    const listRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!isOpen || !currentWorkspaceId) return;
        const raf = requestAnimationFrame(() => {
            const container = listRef.current;
            const selected = container?.querySelector<HTMLElement>('[data-selected="true"]');
            if (!container || !selected) return;
            // offsetTop is relative to the container (it's `relative`) and immune
            // to the popover's entry-animation transform, unlike client rects.
            container.scrollTop = Math.max(0, selected.offsetTop - (container.clientHeight - selected.offsetHeight) / 2);
        });
        return () => cancelAnimationFrame(raf);
    }, [isOpen, currentWorkspaceId, workspaces]);

    const handleSelectDirectory = useCallback(async () => {
        if (typeof window === 'undefined' || !window.selectDirectory) {
            console.error('selectDirectory not available');
            return;
        }

        try {
            setIsLoading(true);
            const selectedPath = await window.selectDirectory();
            if (!selectedPath) return;

            // Create or find workspace
            try {
                const workspace = await workspaceApiClient.createWorkspace({
                    path: selectedPath,
                    name: selectedPath.split('/').pop() || selectedPath,
                });
                onWorkspaceChange(workspace.id);
                setIsOpen(false);
                await loadWorkspaces();
            } catch (error: unknown) {
                // If workspace already exists, use it
                if (error instanceof Error && error.message.includes('already exists')) {
                    const existingWorkspaces = await workspaceApiClient.getWorkspaces();
                    const existing = existingWorkspaces.find(w => w.path === selectedPath);
                    if (existing) {
                        onWorkspaceChange(existing.id);
                        setIsOpen(false);
                    }
                } else {
                    throw error;
                }
            }
        } catch (error) {
            console.error('Failed to select directory:', error);
            toast.error(error instanceof Error ? error.message : String(error));
        } finally {
            setIsLoading(false);
        }
    }, [onWorkspaceChange, loadWorkspaces]);

    const handleSelectWorkspace = useCallback(
        (workspaceId: string) => {
            onWorkspaceChange(workspaceId);
            setIsOpen(false);
        },
        [onWorkspaceChange]
    );

    const handleClearWorkspace = useCallback(() => {
        onWorkspaceChange(null);
        setIsOpen(false);
    }, [onWorkspaceChange]);

    // The Default workspace is the resting state — it gets no inline label so
    // the trigger only grows a name when the user deliberately picked one.
    const isDefaultWorkspace = currentWorkspace?.name === 'Default';

    // Disconnect signal for the current workspace's remote host (quiet amber
    // dot on the trigger; the panel offers the Reconnect action).
    const currentHostId = currentWorkspace?.remoteHostId ?? null;
    const currentHostStatus = currentHostId ? remoteHostStatuses[currentHostId] : undefined;
    const currentHostDisconnected = !!currentHostId && currentHostStatus?.state === 'error';

    // If thread has messages and has a workspace, show locked state with tooltip
    if (threadHasMessages && currentWorkspace) {
        return (
            <>
                <Tooltip>
                    <TooltipTrigger asChild>
                        <div>
                            <Action disabled label={t('workspace.locked')} className="composer-action text-foreground/85 opacity-60">
                                {currentWorkspace.remoteHostId ? <ServerIcon className="size-4" /> : <Folder className="size-4" />}
                                {!isDefaultWorkspace && (
                                    <span data-toolbar-label="workspace" className="max-w-24 truncate text-[11px] font-medium leading-[1.3]">
                                        {workspaceDisplayName(currentWorkspace)}
                                    </span>
                                )}
                                {currentHostDisconnected && <span className="size-1.5 flex-shrink-0 rounded-full bg-amber-500" />}
                            </Action>
                        </div>
                    </TooltipTrigger>
                    <TooltipContent side="top" className="max-w-[300px]">
                        {enableArtifacts ? (
                            <>
                                <p className="text-sm flex items-center gap-1">
                                    <Blocks className="size-3.5" />
                                    {t('workspace.artifacts.enabled')}
                                </p>
                                <p className="text-xs text-muted-foreground mt-1 pt-1 border-t">{t('workspace.cannotChange')}</p>
                            </>
                        ) : (
                            <>
                                <p className="font-medium">{workspaceDisplayName(currentWorkspace)}</p>
                                <p className="text-xs text-muted-foreground truncate">{currentWorkspace.path}</p>
                                {currentWorkspace.isTemporary && <p className="text-xs text-muted-foreground mt-1">({t('workspace.temporary')})</p>}
                                {currentHostDisconnected && (
                                    <p className="text-xs text-amber-500 mt-1">
                                        {t('workspace.remote.disconnected')}
                                        {currentHostStatus?.error ? ` — ${currentHostStatus.error}` : ''}
                                    </p>
                                )}
                                <p className="text-xs text-muted-foreground mt-1 pt-1 border-t">{t('workspace.cannotChange')}</p>
                            </>
                        )}
                    </TooltipContent>
                </Tooltip>
                {currentHostDisconnected && currentHostId && (
                    <Action
                        label={isReconnecting ? t('workspace.remote.reconnecting') : t('workspace.remote.reconnect')}
                        disabled={isReconnecting}
                        onClick={() => handleReconnect(currentHostId)}
                        className="composer-action text-amber-500"
                    >
                        <RefreshCwIcon className={cn('size-3.5', isReconnecting && 'animate-spin')} />
                    </Action>
                )}
            </>
        );
    }

    const hasWorkspace = !!currentWorkspaceId && !!currentWorkspace;

    const isActive = hasWorkspace || enableArtifacts;

    // Effective worktree state: explicit per-thread choice, else the workspace default
    const worktreeEnabled = useWorktree ?? currentWorkspace?.autoWorktree ?? false;

    // Show selector for threads without messages
    return (
        <>
            <HoverCard open={isOpen} onOpenChange={setIsOpen} openDelay={80} closeDelay={120}>
                <HoverCardTrigger asChild>
                    <div>
                        <Action
                            label={t('workspace.selectWorkspace')}
                            disabled={disabled || isLoading}
                            className={cn('composer-action', isActive ? 'text-foreground/85' : 'text-muted-foreground')}
                        >
                            {currentWorkspace?.remoteHostId ? <ServerIcon className="size-4" /> : <Folder className="size-4" />}
                            {hasWorkspace && currentWorkspace && !isDefaultWorkspace && (
                                <span data-toolbar-label="workspace" className="max-w-24 truncate text-[11px] font-medium leading-[1.3]">
                                    {workspaceDisplayName(currentWorkspace)}
                                </span>
                            )}
                            {currentHostDisconnected && <span className="size-1.5 flex-shrink-0 rounded-full bg-amber-500" />}
                        </Action>
                    </div>
                </HoverCardTrigger>
                <HoverCardContent
                    side="top"
                    align="start"
                    sideOffset={10}
                    collisionPadding={16}
                    avoidCollisions
                    className="flex w-72 max-h-[var(--radix-hover-card-content-available-height)] flex-col overflow-hidden p-0"
                >
                    <div className="shrink-0 border-b px-4 py-3">
                        <div className="flex items-center justify-between">
                            <p className="text-sm font-medium leading-tight text-foreground">{t('workspace.title')}</p>
                            <Button variant="ghost" size="icon" type="button" className="size-7" onClick={handleRefresh} disabled={isRefreshing}>
                                <RefreshCwIcon className={cn('size-4', isRefreshing && 'animate-spin')} />
                            </Button>
                        </div>
                        <p className="mt-1 text-xs text-muted-foreground leading-snug">{t('workspace.info')}</p>
                        <div className="relative mt-2">
                            <SearchIcon className="absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                            <Input
                                value={searchQuery}
                                onChange={e => setSearchQuery(e.target.value)}
                                onKeyDown={e => {
                                    if (e.key === 'Enter' && filteredWorkspaces.length > 0) {
                                        e.preventDefault();
                                        handleSelectWorkspace(filteredWorkspaces[0].id);
                                    }
                                }}
                                placeholder={t('workspace.searchProjects')}
                                className="h-8 pl-8 text-sm"
                            />
                        </div>
                    </div>

                    {/* Scrollable middle: workspace list. min-h-0 lets flex-1
                    actually shrink below the children's intrinsic size so the
                    popover never overflows the viewport — header / footer stay
                    pinned, the list takes whatever's left. */}
                    {currentHostDisconnected && currentHostId && (
                        <div className="flex shrink-0 items-center gap-2 border-b border-amber-500/20 bg-amber-500/5 px-4 py-2">
                            <span className="size-1.5 flex-shrink-0 rounded-full bg-amber-500" />
                            <span className="min-w-0 flex-1 truncate text-left text-xs text-amber-600 dark:text-amber-400" title={currentHostStatus?.error}>
                                {t('workspace.remote.disconnected')}
                            </span>
                            <Button
                                variant="ghost"
                                size="sm"
                                type="button"
                                className="h-6 px-2 text-xs text-amber-600 hover:text-amber-500 dark:text-amber-400"
                                disabled={isReconnecting}
                                onClick={() => handleReconnect(currentHostId)}
                            >
                                <RefreshCwIcon className={cn('mr-1 size-3', isReconnecting && 'animate-spin')} />
                                {isReconnecting ? t('workspace.remote.reconnecting') : t('workspace.remote.reconnect')}
                            </Button>
                        </div>
                    )}

                    <div ref={listRef} className="relative min-h-0 flex-1 space-y-1 overflow-y-auto px-3 pt-3 pb-1">
                        {!searchQuery.trim() && (
                            <div
                                className={cn(
                                    'flex items-center gap-2 px-2 py-1.5 rounded-md cursor-pointer transition-colors',
                                    'hover:bg-muted/50',
                                    !currentWorkspaceId && 'bg-muted/60'
                                )}
                                onClick={handleClearWorkspace}
                            >
                                <FolderXIcon className={cn('size-4 flex-shrink-0', !currentWorkspaceId ? 'text-primary' : 'text-muted-foreground')} />
                                <div className="flex flex-col items-start overflow-hidden flex-1">
                                    <span className={cn('truncate w-full text-sm', !currentWorkspaceId && 'font-medium text-primary')}>
                                        {t('workspace.noWorkspace')}
                                    </span>
                                    <span className="text-xs text-muted-foreground truncate w-full">{t('workspace.noWorkspaceDescription')}</span>
                                </div>
                                {!currentWorkspaceId && <CheckIcon className="size-4 text-primary flex-shrink-0" />}
                            </div>
                        )}

                        {searchQuery.trim() && filteredWorkspaces.length === 0 && (
                            <p className="px-2 py-3 text-center text-xs text-muted-foreground">{t('workspace.searchNoResults')}</p>
                        )}

                        {filteredWorkspaces.map(workspace => {
                            const isSelected = workspace.id === currentWorkspaceId;
                            return (
                                <div
                                    key={workspace.id}
                                    data-selected={isSelected || undefined}
                                    className={cn(
                                        'flex items-center gap-2 px-2 py-1.5 rounded-md cursor-pointer transition-colors',
                                        'hover:bg-muted/50',
                                        isSelected && 'bg-muted/60'
                                    )}
                                    onClick={() => handleSelectWorkspace(workspace.id)}
                                >
                                    {workspace.remoteHostId ? (
                                        <ServerIcon className={cn('size-4 flex-shrink-0', isSelected ? 'text-primary' : 'text-muted-foreground')} />
                                    ) : (
                                        <FolderOpenIcon className={cn('size-4 flex-shrink-0', isSelected ? 'text-primary' : 'text-muted-foreground')} />
                                    )}
                                    <div className="flex flex-col items-start overflow-hidden flex-1">
                                        <span className={cn('truncate w-full text-sm', isSelected && 'font-medium text-primary')}>
                                            {workspaceDisplayName(workspace)}
                                            {workspace.isTemporary && <span className="ml-1 text-xs text-muted-foreground">({t('workspace.temporary')})</span>}
                                        </span>
                                        <span className="text-xs text-muted-foreground truncate w-full">
                                            {workspace.remoteHostId
                                                ? `${remoteHostNames[workspace.remoteHostId] ?? 'remote'}:${workspace.path}`
                                                : workspace.path}
                                        </span>
                                    </div>
                                    {isSelected && <CheckIcon className="size-4 text-primary flex-shrink-0" />}
                                </div>
                            );
                        })}
                    </div>

                    {/* Fixed footer: Select Directory / Remote Folder + Artifacts toggle */}
                    <div className="shrink-0 space-y-1.5 border-t px-3 py-3">
                        <Button variant="outline" size="sm" className="w-full justify-start" onClick={handleSelectDirectory} disabled={isLoading}>
                            <PlusIcon size={14} className="mr-2" />
                            {t('workspace.selectDirectory')}
                        </Button>
                        <Button
                            variant="outline"
                            size="sm"
                            className="w-full justify-start"
                            onClick={() => {
                                setIsOpen(false);
                                setRemotePickerOpen(true);
                            }}
                            disabled={isLoading}
                        >
                            <ServerIcon size={14} className="mr-2" />
                            {t('workspace.remote.selectRemoteFolder')}
                        </Button>
                    </div>

                    {onUseWorktreeChange && !currentWorkspace?.isWorktree && !enableArtifacts && (
                        <div className="shrink-0 border-t px-4 py-3">
                            <div className="flex items-center justify-between">
                                <div className="flex items-center gap-2">
                                    <GitBranchIcon className={cn('size-4', hasWorkspace && worktreeEnabled ? 'text-primary' : 'text-muted-foreground')} />
                                    <div>
                                        <p className={cn('text-sm font-medium leading-tight', hasWorkspace && worktreeEnabled && 'text-primary')}>
                                            {t('workspace.worktree.title')}
                                        </p>
                                        <p className="text-xs text-muted-foreground leading-snug">
                                            {hasWorkspace ? t('workspace.worktree.description') : t('workspace.worktree.needsProject')}
                                        </p>
                                    </div>
                                </div>
                                <Switch checked={hasWorkspace && worktreeEnabled} onCheckedChange={onUseWorktreeChange} disabled={!hasWorkspace} />
                            </div>
                        </div>
                    )}

                    {/* Artifacts mode targets no-project chats (it brings its own dedicated
                    directory); keep the row visible while enabled so it can be turned off. */}
                    {onArtifactsChange && (!hasWorkspace || enableArtifacts) && (
                        <div className="shrink-0 border-t px-4 py-3">
                            <div className="flex items-center justify-between">
                                <div className="flex items-center gap-2">
                                    <Blocks className={cn('size-4', enableArtifacts ? 'text-primary' : 'text-muted-foreground')} />
                                    <div>
                                        <p className={cn('text-sm font-medium leading-tight', enableArtifacts && 'text-primary')}>
                                            {t('workspace.artifacts.title')}
                                        </p>
                                        <p className="text-xs text-muted-foreground leading-snug">{t('workspace.artifacts.description')}</p>
                                    </div>
                                </div>
                                <Switch checked={enableArtifacts} onCheckedChange={onArtifactsChange} />
                            </div>
                        </div>
                    )}
                </HoverCardContent>
            </HoverCard>
            <RemoteFolderPicker
                open={remotePickerOpen}
                onOpenChange={setRemotePickerOpen}
                onSelect={workspaceId => {
                    onWorkspaceChange(workspaceId);
                    loadWorkspaces();
                }}
            />
        </>
    );
});
