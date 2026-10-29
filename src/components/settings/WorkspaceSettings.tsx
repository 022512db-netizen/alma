import { useState, useEffect, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { Input } from '@/components/ui/input';
import {
    FolderIcon,
    Trash2Icon,
    PencilIcon,
    PinIcon,
    CheckIcon,
    XIcon,
    PlusIcon,
    FolderOpenIcon,
    AlertCircleIcon,
    StarIcon,
    GitBranchIcon,
    ServerIcon,
    Loader2Icon,
} from 'lucide-react';
import { useI18n, useSettings } from '@/hooks';
import { RemoteFolderPicker } from '@/components/RemoteFolderPicker';
import { WorkspacePinsDialog } from '@/components/references/WorkspacePinsDialog';
import { workspaceApiClient, type Workspace, type RemoteHost } from '@/services';
import { cn } from '@/lib/utils';
import { usePlatformContext } from '@/contexts/usePlatformContext';

export function WorkspaceSettings() {
    const { t } = useI18n();
    const { platform } = usePlatformContext();
    const { settings, updateSettings } = useSettings();
    const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
    const [isLoading, setIsLoading] = useState(true);
    const [showTemporary, setShowTemporary] = useState(false);
    const [editingId, setEditingId] = useState<string | null>(null);
    const [editingName, setEditingName] = useState('');
    const [deleteError, setDeleteError] = useState<string | null>(null);
    const [gitRepoStatus, setGitRepoStatus] = useState<Record<string, boolean>>({});
    const [remoteHosts, setRemoteHosts] = useState<RemoteHost[]>([]);
    const [remotePickerOpen, setRemotePickerOpen] = useState(false);
    const [pinsDialogWorkspace, setPinsDialogWorkspace] = useState<Workspace | null>(null);
    const [newHostTarget, setNewHostTarget] = useState('');
    const [isAddingHost, setIsAddingHost] = useState(false);
    const [addHostError, setAddHostError] = useState<string | null>(null);
    const [testingHostId, setTestingHostId] = useState<string | null>(null);
    const [hostTestResults, setHostTestResults] = useState<Record<string, { ok: boolean; latencyMs?: number; error?: string }>>({});

    const defaultWorkspaceId = settings?.general?.defaultWorkspaceId;

    const loadWorkspaces = useCallback(async () => {
        try {
            setIsLoading(true);
            const list = await workspaceApiClient.getWorkspaces({ includeHiddenTemporary: showTemporary });
            setWorkspaces(list);

            // Check which workspaces are git repos (in parallel)
            const gitStatusPromises = list
                .filter(w => !w.isWorktree) // Only check non-worktree workspaces
                .map(async workspace => {
                    try {
                        const result = await workspaceApiClient.isGitRepo(workspace.id);
                        return { id: workspace.id, isGitRepo: result.isGitRepo };
                    } catch {
                        return { id: workspace.id, isGitRepo: false };
                    }
                });

            const gitStatuses = await Promise.all(gitStatusPromises);
            const statusMap = gitStatuses.reduce(
                (acc, { id, isGitRepo }) => {
                    acc[id] = isGitRepo;
                    return acc;
                },
                {} as Record<string, boolean>
            );
            setGitRepoStatus(statusMap);
        } catch (error) {
            console.error('Failed to load workspaces:', error);
        } finally {
            setIsLoading(false);
        }
    }, [showTemporary]);

    useEffect(() => {
        loadWorkspaces();
    }, [loadWorkspaces]);

    const loadRemoteHosts = useCallback(async () => {
        try {
            setRemoteHosts(await workspaceApiClient.getRemoteHosts());
        } catch (error) {
            console.error('Failed to load remote hosts:', error);
        }
    }, []);

    useEffect(() => {
        loadRemoteHosts();
    }, [loadRemoteHosts]);

    const handleAddHost = async () => {
        const target = newHostTarget.trim();
        if (!target || isAddingHost) return;
        setIsAddingHost(true);
        setAddHostError(null);
        try {
            await workspaceApiClient.createRemoteHost({ sshTarget: target });
            setNewHostTarget('');
            await loadRemoteHosts();
        } catch (err) {
            // A duplicate target returns the existing host — that's success here.
            const data = (err as Error & { data?: { host?: RemoteHost } }).data;
            if (data?.host) {
                setNewHostTarget('');
                await loadRemoteHosts();
            } else {
                setAddHostError(err instanceof Error ? err.message : String(err));
            }
        } finally {
            setIsAddingHost(false);
        }
    };

    const handleTestHost = async (host: RemoteHost) => {
        setTestingHostId(host.id);
        try {
            const result = await workspaceApiClient.testRemoteHost(host.id);
            setHostTestResults(prev => ({ ...prev, [host.id]: result }));
        } catch (error) {
            setHostTestResults(prev => ({ ...prev, [host.id]: { ok: false, error: error instanceof Error ? error.message : String(error) } }));
        } finally {
            setTestingHostId(null);
        }
    };

    const handleDeleteHost = async (host: RemoteHost) => {
        if (!confirm(t('workspace.remote.deleteHostConfirm'))) return;
        setDeleteError(null);
        try {
            await workspaceApiClient.deleteRemoteHost(host.id);
            setRemoteHosts(prev => prev.filter(h => h.id !== host.id));
        } catch (error) {
            const err = error as Error & { data?: { workspaceCount?: number } };
            setDeleteError(err.data?.workspaceCount ? t('workspace.remote.deleteHostHasProjects') : err.message);
        }
    };

    const handleAddWorkspace = async () => {
        if (typeof window === 'undefined' || !window.selectDirectory) {
            console.error('selectDirectory not available');
            return;
        }

        try {
            const selectedPath = await window.selectDirectory();
            if (!selectedPath) return;

            const newWorkspace = await workspaceApiClient.createWorkspace({
                path: selectedPath,
                name: selectedPath.split('/').pop() || selectedPath,
            });
            // Optimistic update: add to top of list without full reload
            setWorkspaces(prev => [newWorkspace, ...prev]);
            // Check if it's a git repo
            workspaceApiClient.isGitRepo(newWorkspace.id).then(result => {
                setGitRepoStatus(prev => ({ ...prev, [newWorkspace.id]: result.isGitRepo }));
            });
        } catch (error) {
            console.error('Failed to add workspace:', error);
        }
    };

    const handleDeleteWorkspace = async (id: string) => {
        if (!confirm(t('workspace.deleteConfirm'))) return;

        setDeleteError(null);
        // Store for potential rollback
        const deletedWorkspace = workspaces.find(w => w.id === id);
        // Optimistic update: remove from list immediately
        setWorkspaces(prev => prev.filter(w => w.id !== id));

        try {
            await workspaceApiClient.deleteWorkspace(id);
        } catch (error) {
            console.error('Failed to delete workspace:', error);
            // Rollback on error
            if (deletedWorkspace) {
                setWorkspaces(prev => [...prev, deletedWorkspace]);
            }
            if (error instanceof Error && error.message === 'Cannot delete the default workspace') {
                setDeleteError(t('workspace.deleteDefaultForbidden'));
            } else {
                const message = error instanceof Error ? error.message : t('common.unknown');
                setDeleteError(message);
            }
        }
    };

    const handleStartEdit = (workspace: Workspace) => {
        setEditingId(workspace.id);
        setEditingName(workspace.name);
    };

    const handleCancelEdit = () => {
        setEditingId(null);
        setEditingName('');
    };

    const handleSaveEdit = async (id: string) => {
        if (!editingName.trim()) return;

        const newName = editingName.trim();
        const oldName = workspaces.find(w => w.id === id)?.name;

        // Optimistic update
        setWorkspaces(prev => prev.map(w => (w.id === id ? { ...w, name: newName } : w)));
        setEditingId(null);
        setEditingName('');

        try {
            await workspaceApiClient.updateWorkspace(id, { name: newName });
        } catch (error) {
            // Rollback on error
            if (oldName) {
                setWorkspaces(prev => prev.map(w => (w.id === id ? { ...w, name: oldName } : w)));
            }
            console.error('Failed to update workspace:', error);
        }
    };

    const handleToggleShowInList = async (workspace: Workspace) => {
        const newValue = !workspace.showInList;
        // Optimistic update
        setWorkspaces(prev => prev.map(w => (w.id === workspace.id ? { ...w, showInList: newValue } : w)));
        try {
            await workspaceApiClient.updateWorkspace(workspace.id, { showInList: newValue });
        } catch (error) {
            // Revert on error
            setWorkspaces(prev => prev.map(w => (w.id === workspace.id ? { ...w, showInList: !newValue } : w)));
            console.error('Failed to update workspace:', error);
        }
    };

    const handleToggleAutoWorktree = async (workspace: Workspace) => {
        const newValue = !workspace.autoWorktree;
        // Optimistic update
        setWorkspaces(prev => prev.map(w => (w.id === workspace.id ? { ...w, autoWorktree: newValue } : w)));
        try {
            await workspaceApiClient.updateWorkspace(workspace.id, { autoWorktree: newValue });
        } catch (error) {
            // Revert on error
            setWorkspaces(prev => prev.map(w => (w.id === workspace.id ? { ...w, autoWorktree: !newValue } : w)));
            console.error('Failed to update workspace:', error);
        }
    };

    const handleUpdateAutoWorktreeBaseBranch = async (workspace: Workspace, value: string) => {
        const newValue = value.trim() || null;
        // Optimistic update
        setWorkspaces(prev => prev.map(w => (w.id === workspace.id ? { ...w, autoWorktreeBaseBranch: newValue } : w)));
        try {
            await workspaceApiClient.updateWorkspace(workspace.id, { autoWorktreeBaseBranch: newValue });
        } catch (error) {
            // Revert on error
            setWorkspaces(prev => prev.map(w => (w.id === workspace.id ? { ...w, autoWorktreeBaseBranch: workspace.autoWorktreeBaseBranch } : w)));
            console.error('Failed to update workspace:', error);
        }
    };

    const handleOpenInFinder = (path: string) => {
        if (window.systemFile?.openExternal) {
            window.systemFile.openExternal(`file://${path}`);
        }
    };

    const handleSetDefaultWorkspace = async (workspaceId: string | undefined) => {
        if (!settings) return;
        try {
            await updateSettings({
                general: {
                    ...settings.general,
                    defaultWorkspaceId: workspaceId,
                },
            });
        } catch (error) {
            console.error('Failed to set default workspace:', error);
        }
    };

    const filteredWorkspaces = showTemporary ? workspaces : workspaces.filter(w => !w.isTemporary);

    return (
        <div className="space-y-6">
            <Card className="gap-4 p-6">
                <div className="flex items-start justify-between gap-4">
                    <div className="min-w-0">
                        <h3 className="text-lg font-medium">{t('workspace.title')}</h3>
                        <p className="mt-1 text-sm text-muted-foreground">{t('workspace.listDescription')}</p>
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                        <Button variant="outline" size="sm" onClick={() => setRemotePickerOpen(true)}>
                            <ServerIcon size={14} />
                            {t('workspace.remote.selectRemoteFolder')}
                        </Button>
                        <Button size="sm" onClick={handleAddWorkspace}>
                            <PlusIcon size={14} />
                            {t('workspace.addWorkspace')}
                        </Button>
                    </div>
                </div>

                {deleteError && (
                    <div className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2">
                        <AlertCircleIcon size={14} className="mt-0.5 shrink-0 text-destructive" />
                        <p className="flex-1 text-left text-sm text-destructive">{deleteError}</p>
                        <Button size="icon-xs" variant="ghost" className="text-destructive" onClick={() => setDeleteError(null)}>
                            <XIcon size={14} />
                        </Button>
                    </div>
                )}

                {isLoading && filteredWorkspaces.length === 0 ? (
                    <div className="flex items-center gap-2 rounded-md border border-dashed border-border px-3 py-2.5 text-xs text-muted-foreground">
                        <Loader2Icon size={14} className="animate-spin" />
                        {t('common.loading')}
                    </div>
                ) : filteredWorkspaces.length === 0 ? (
                    <div className="flex items-center gap-3 rounded-md border border-dashed border-border px-3 py-2.5">
                        <FolderIcon size={16} className="shrink-0 text-muted-foreground/70" />
                        <span className="flex-1 text-left text-xs text-muted-foreground">{t('workspace.noWorkspaces')}</span>
                    </div>
                ) : (
                    <div className="divide-y divide-border overflow-hidden rounded-md border border-border">
                        {filteredWorkspaces.map(workspace => {
                            const isGitRepo = gitRepoStatus[workspace.id] ?? false;
                            const isWorktree = workspace.isWorktree ?? false;
                            const isDefault = defaultWorkspaceId === workspace.id;
                            const isEditing = editingId === workspace.id;

                            return (
                                <div key={workspace.id} className="group flex items-center gap-3 px-3 py-2.5 transition-colors hover:bg-muted/50">
                                    {workspace.remoteHostId ? (
                                        <ServerIcon size={16} className="shrink-0 text-muted-foreground" />
                                    ) : (
                                        <FolderIcon size={16} className="shrink-0 text-muted-foreground" />
                                    )}
                                    <div className="min-w-0 flex-1 text-left">
                                        {isEditing ? (
                                            <div className="flex items-center gap-1">
                                                <Input
                                                    value={editingName}
                                                    onChange={e => setEditingName(e.target.value)}
                                                    className="h-7 text-sm"
                                                    autoFocus
                                                    onKeyDown={e => {
                                                        if (e.key === 'Enter') handleSaveEdit(workspace.id);
                                                        if (e.key === 'Escape') handleCancelEdit();
                                                    }}
                                                />
                                                <Button size="icon-sm" variant="ghost" onClick={() => handleSaveEdit(workspace.id)}>
                                                    <CheckIcon size={14} />
                                                </Button>
                                                <Button size="icon-sm" variant="ghost" onClick={handleCancelEdit}>
                                                    <XIcon size={14} />
                                                </Button>
                                            </div>
                                        ) : (
                                            <>
                                                <div className="flex min-w-0 items-center gap-1.5">
                                                    <span className="truncate text-sm font-medium">{workspace.name}</span>
                                                    {isDefault && (
                                                        <span className="flex shrink-0 items-center gap-1 rounded bg-primary/10 px-1.5 py-px text-[11px] text-primary">
                                                            <StarIcon size={10} className="fill-current" />
                                                            {t('workspace.isDefault')}
                                                        </span>
                                                    )}
                                                    {workspace.isTemporary && (
                                                        <span className="shrink-0 rounded bg-muted px-1.5 py-px text-[11px] text-muted-foreground">
                                                            {t('workspace.temporary')}
                                                        </span>
                                                    )}
                                                    {isWorktree && workspace.worktreeBranch && (
                                                        <span className="flex shrink-0 items-center gap-1 rounded bg-muted px-1.5 py-px text-[11px] text-muted-foreground">
                                                            <GitBranchIcon size={10} />
                                                            {workspace.worktreeBranch}
                                                        </span>
                                                    )}
                                                </div>
                                                <p className="truncate font-mono text-[11px] text-muted-foreground" title={workspace.path}>
                                                    {workspace.remoteHostId
                                                        ? `${remoteHosts.find(h => h.id === workspace.remoteHostId)?.name ?? 'remote'}:${workspace.path}`
                                                        : workspace.path}
                                                </p>
                                            </>
                                        )}
                                    </div>

                                    {!isEditing && (
                                        <div className="flex shrink-0 items-center gap-3">
                                            {isGitRepo && !isWorktree && (
                                                <div className="flex items-center gap-2">
                                                    <label
                                                        className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground"
                                                        title={t('workspace.autoWorktreeDescription')}
                                                    >
                                                        <GitBranchIcon size={12} />
                                                        <span>{t('workspace.autoWorktree')}</span>
                                                        <Switch
                                                            checked={workspace.autoWorktree ?? false}
                                                            onCheckedChange={() => handleToggleAutoWorktree(workspace)}
                                                        />
                                                    </label>
                                                    {workspace.autoWorktree && (
                                                        <Input
                                                            className="h-7 w-28 font-mono text-xs"
                                                            placeholder={t('workspace.autoWorktreeBaseBranch', 'Base Branch')}
                                                            title={t(
                                                                'workspace.autoWorktreeBaseBranchDescription',
                                                                'Optional. e.g. "develop" or "feat/abc". If left empty, the remote default branch will be used.'
                                                            )}
                                                            defaultValue={workspace.autoWorktreeBaseBranch ?? ''}
                                                            onBlur={e => handleUpdateAutoWorktreeBaseBranch(workspace, e.target.value)}
                                                            onKeyDown={e => {
                                                                if (e.key === 'Enter') {
                                                                    (e.target as HTMLInputElement).blur();
                                                                }
                                                            }}
                                                        />
                                                    )}
                                                </div>
                                            )}
                                            {workspace.isTemporary && (
                                                <label className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground">
                                                    <span>{t('workspace.showInList')}</span>
                                                    <Switch checked={workspace.showInList} onCheckedChange={() => handleToggleShowInList(workspace)} />
                                                </label>
                                            )}
                                            {/* Row actions stay out of the way until the row is hovered or focused; the Default badge marks the starred one. */}
                                            <div className="flex items-center gap-0.5 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100">
                                                <Button
                                                    size="icon-sm"
                                                    variant="ghost"
                                                    className={cn(isDefault ? 'text-primary' : 'text-muted-foreground hover:text-primary')}
                                                    onClick={() => handleSetDefaultWorkspace(isDefault ? undefined : workspace.id)}
                                                    title={isDefault ? t('workspace.clearDefault') : t('workspace.setAsDefault')}
                                                >
                                                    <StarIcon size={14} className={isDefault ? 'fill-current' : ''} />
                                                </Button>
                                                {!workspace.remoteHostId && (
                                                    <Button
                                                        size="icon-sm"
                                                        variant="ghost"
                                                        className="text-muted-foreground"
                                                        onClick={() => handleOpenInFinder(workspace.path)}
                                                        title={platform === 'darwin' ? t('workspace.openInFinder') : t('workspace.openInExplorer')}
                                                    >
                                                        <FolderOpenIcon size={14} />
                                                    </Button>
                                                )}
                                                <Button
                                                    size="icon-sm"
                                                    variant="ghost"
                                                    className="text-muted-foreground"
                                                    onClick={() => setPinsDialogWorkspace(workspace)}
                                                    title={t('workspace.pins.buttonTitle')}
                                                >
                                                    <PinIcon size={14} />
                                                </Button>
                                                <Button
                                                    size="icon-sm"
                                                    variant="ghost"
                                                    className="text-muted-foreground"
                                                    onClick={() => handleStartEdit(workspace)}
                                                    title={t('common.edit')}
                                                >
                                                    <PencilIcon size={14} />
                                                </Button>
                                                <Button
                                                    size="icon-sm"
                                                    variant="ghost"
                                                    className="text-muted-foreground hover:text-destructive"
                                                    onClick={() => handleDeleteWorkspace(workspace.id)}
                                                    title={t('common.delete')}
                                                >
                                                    <Trash2Icon size={14} />
                                                </Button>
                                            </div>
                                        </div>
                                    )}
                                </div>
                            );
                        })}
                    </div>
                )}

                <label className="flex cursor-pointer items-center gap-2 self-start text-xs text-muted-foreground">
                    <Switch checked={showTemporary} onCheckedChange={setShowTemporary} />
                    <span>{t('workspace.showTemporary')}</span>
                </label>
            </Card>

            <Card className="gap-4 p-6">
                <div>
                    <h3 className="text-lg font-medium">{t('workspace.remote.hostsTitle')}</h3>
                    <p className="mt-1 text-sm text-muted-foreground">{t('workspace.remote.hostsDescription')}</p>
                </div>

                {remoteHosts.length === 0 ? (
                    <div className="flex items-center gap-3 rounded-md border border-dashed border-border px-3 py-2.5">
                        <ServerIcon size={16} className="shrink-0 text-muted-foreground/70" />
                        <span className="flex-1 text-left text-xs text-muted-foreground">{t('workspace.remote.noHosts')}</span>
                    </div>
                ) : (
                    <div className="divide-y divide-border overflow-hidden rounded-md border border-border">
                        {remoteHosts.map(host => {
                            const testResult = hostTestResults[host.id];
                            const status = testResult ? (testResult.ok ? 'connected' : 'error') : (host.status?.state ?? 'unknown');
                            return (
                                <div key={host.id} id={host.id} className="group flex items-center gap-3 px-3 py-2.5 transition-colors hover:bg-muted/50">
                                    <span
                                        className={cn(
                                            'size-2 shrink-0 rounded-full',
                                            status === 'connected' && 'bg-emerald-500',
                                            status === 'error' && 'bg-destructive',
                                            status === 'unknown' && 'bg-muted-foreground/40'
                                        )}
                                        title={
                                            status === 'connected'
                                                ? t('workspace.remote.connected')
                                                : status === 'error'
                                                  ? t('workspace.remote.connectionFailed')
                                                  : t('workspace.remote.notChecked')
                                        }
                                    />
                                    <div className="min-w-0 flex-1 text-left">
                                        <div className="flex min-w-0 items-center gap-1.5">
                                            <span className="truncate text-sm font-medium">{host.name}</span>
                                            {host.source === 'ssh_config' && (
                                                <span className="shrink-0 rounded bg-muted px-1.5 py-px text-[11px] text-muted-foreground">ssh config</span>
                                            )}
                                            {(host.workspaceCount ?? 0) > 0 && (
                                                <span className="shrink-0 text-xs text-muted-foreground">
                                                    {t('workspace.remote.projectCount', { count: host.workspaceCount })}
                                                </span>
                                            )}
                                        </div>
                                        <p className="truncate font-mono text-[11px] text-muted-foreground">
                                            {host.sshTarget}
                                            {testResult?.ok && typeof testResult.latencyMs === 'number' && ` · ${testResult.latencyMs}ms`}
                                            {testResult && !testResult.ok && testResult.error && ` · ${testResult.error}`}
                                            {!testResult && host.status?.state === 'error' && host.status.error && ` · ${host.status.error}`}
                                        </p>
                                    </div>
                                    <div className="flex shrink-0 items-center gap-1">
                                        <Button size="sm" variant="outline" disabled={testingHostId === host.id} onClick={() => handleTestHost(host)}>
                                            {testingHostId === host.id ? (
                                                <>
                                                    <Loader2Icon size={14} className="animate-spin" />
                                                    {t('workspace.remote.testing')}
                                                </>
                                            ) : (
                                                t('workspace.remote.test')
                                            )}
                                        </Button>
                                        <Button
                                            size="icon-sm"
                                            variant="ghost"
                                            className="text-muted-foreground opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 hover:text-destructive"
                                            onClick={() => handleDeleteHost(host)}
                                            title={t('common.delete')}
                                        >
                                            <Trash2Icon size={14} />
                                        </Button>
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                )}

                <div>
                    <div className="flex items-center gap-2">
                        <Input
                            value={newHostTarget}
                            onChange={e => setNewHostTarget(e.target.value)}
                            onKeyDown={e => {
                                if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                                    e.preventDefault();
                                    handleAddHost();
                                }
                            }}
                            placeholder="user@host"
                            spellCheck={false}
                            className="h-8 max-w-xs font-mono text-sm"
                        />
                        <Button size="sm" variant="outline" onClick={handleAddHost} disabled={!newHostTarget.trim() || isAddingHost}>
                            {isAddingHost ? <Loader2Icon size={14} className="animate-spin" /> : <PlusIcon size={14} />}
                            {t('workspace.remote.connect')}
                        </Button>
                    </div>
                    {addHostError && <p className="mt-2 text-xs text-destructive">{addHostError}</p>}
                </div>
            </Card>

            <RemoteFolderPicker
                open={remotePickerOpen}
                onOpenChange={setRemotePickerOpen}
                onSelect={() => {
                    loadWorkspaces();
                    loadRemoteHosts();
                }}
            />

            <WorkspacePinsDialog
                workspaceId={pinsDialogWorkspace?.id ?? null}
                workspaceName={pinsDialogWorkspace?.name ?? ''}
                open={pinsDialogWorkspace !== null}
                onOpenChange={isOpen => {
                    if (!isOpen) setPinsDialogWorkspace(null);
                }}
            />
        </div>
    );
}
