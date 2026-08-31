import { useState, useEffect, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { Input } from '@/components/ui/input';
import { Badge } from '@/components/ui/badge';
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
            const err = error as Error & { data?: { threadCount?: number } };
            if (err.message === 'Cannot delete the default workspace') {
                setDeleteError(t('workspace.deleteDefaultForbidden'));
            } else if (err.message === 'Cannot delete workspace with associated threads' && err.data?.threadCount) {
                setDeleteError(t('workspace.deleteHasThreads', { count: err.data.threadCount }));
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
            <Card className="p-6">
                <div className="flex items-center justify-between mb-4">
                    <div>
                        <h3 className="text-lg font-medium">{t('workspace.title')}</h3>
                        <p className="text-sm text-muted-foreground mt-1">{t('workspace.defaultWorkspaceDescription')}</p>
                    </div>
                    <div className="flex items-center gap-4">
                        <label className="flex items-center gap-2 text-sm">
                            <Switch checked={showTemporary} onCheckedChange={setShowTemporary} />
                            <span>{t('workspace.showTemporary')}</span>
                        </label>
                        <Button variant="outline" size="sm" onClick={handleAddWorkspace}>
                            <PlusIcon size={16} className="mr-1" />
                            {t('workspace.addWorkspace')}
                        </Button>
                        <Button variant="outline" size="sm" onClick={() => setRemotePickerOpen(true)}>
                            <ServerIcon size={16} className="mr-1" />
                            {t('workspace.remote.selectRemoteFolder')}
                        </Button>
                    </div>
                </div>

                {deleteError && (
                    <div className="mb-4 p-3 rounded-lg border border-red-200 dark:border-red-800 bg-red-50 dark:bg-red-950/30 flex items-start gap-2">
                        <AlertCircleIcon size={16} className="flex-shrink-0 mt-0.5 text-red-600 dark:text-red-400" />
                        <div className="flex-1">
                            <p className="text-sm text-red-600 dark:text-red-400">{deleteError}</p>
                        </div>
                        <Button
                            size="icon"
                            variant="ghost"
                            className="h-6 w-6 text-red-600 dark:text-red-400 hover:text-red-700 dark:hover:text-red-300"
                            onClick={() => setDeleteError(null)}
                        >
                            <XIcon size={14} />
                        </Button>
                    </div>
                )}

                {isLoading ? (
                    <div className="text-center py-8 text-muted-foreground">{t('common.loading')}</div>
                ) : filteredWorkspaces.length === 0 ? (
                    <div className="text-center py-8 text-muted-foreground">
                        <FolderIcon size={48} className="mx-auto mb-2 opacity-50" />
                        <p>{t('workspace.noWorkspaces')}</p>
                    </div>
                ) : (
                    <div className="space-y-2">
                        {filteredWorkspaces.map(workspace => {
                            const isGitRepo = gitRepoStatus[workspace.id] ?? false;
                            const isWorktree = workspace.isWorktree ?? false;

                            return (
                                <div key={workspace.id} className="flex items-center gap-3 p-3 rounded-lg border bg-card hover:bg-muted transition-colors">
                                    {workspace.remoteHostId ? (
                                        <ServerIcon size={20} className="flex-shrink-0 text-muted-foreground" />
                                    ) : (
                                        <FolderOpenIcon size={20} className="flex-shrink-0 text-muted-foreground" />
                                    )}
                                    <div className="flex-1 min-w-0">
                                        {editingId === workspace.id ? (
                                            <div className="flex items-center gap-2">
                                                <Input
                                                    value={editingName}
                                                    onChange={e => setEditingName(e.target.value)}
                                                    className="h-8"
                                                    autoFocus
                                                    onKeyDown={e => {
                                                        if (e.key === 'Enter') handleSaveEdit(workspace.id);
                                                        if (e.key === 'Escape') handleCancelEdit();
                                                    }}
                                                />
                                                <Button size="icon" variant="ghost" className="h-8 w-8" onClick={() => handleSaveEdit(workspace.id)}>
                                                    <CheckIcon size={16} />
                                                </Button>
                                                <Button size="icon" variant="ghost" className="h-8 w-8" onClick={handleCancelEdit}>
                                                    <XIcon size={16} />
                                                </Button>
                                            </div>
                                        ) : (
                                            <>
                                                <div className="flex items-center gap-2 flex-wrap">
                                                    <span className="font-medium truncate">{workspace.name}</span>
                                                    {defaultWorkspaceId === workspace.id && (
                                                        <span className="text-xs px-1.5 py-0.5 rounded bg-primary/10 text-primary flex items-center gap-1">
                                                            <StarIcon size={10} className="fill-current" />
                                                            {t('workspace.isDefault')}
                                                        </span>
                                                    )}
                                                    {workspace.isTemporary && (
                                                        <span className="text-xs px-1.5 py-0.5 rounded bg-muted text-muted-foreground">
                                                            {t('workspace.temporary')}
                                                        </span>
                                                    )}
                                                    {isWorktree && workspace.worktreeBranch && (
                                                        <Badge variant="secondary" className="text-xs">
                                                            <GitBranchIcon size={10} className="mr-1" />
                                                            {workspace.worktreeBranch}
                                                        </Badge>
                                                    )}
                                                    {isGitRepo && !isWorktree && (
                                                        <Badge variant="outline" className="text-xs text-muted-foreground">
                                                            <GitBranchIcon size={10} className="mr-1" />
                                                            Git
                                                        </Badge>
                                                    )}
                                                </div>
                                                <p className="text-xs text-muted-foreground truncate">
                                                    {workspace.remoteHostId
                                                        ? `${remoteHosts.find(h => h.id === workspace.remoteHostId)?.name ?? 'remote'}:${workspace.path}`
                                                        : workspace.path}
                                                </p>
                                            </>
                                        )}
                                    </div>

                                    {editingId !== workspace.id && (
                                        <div className="flex items-center gap-1">
                                            {/* Auto Worktree toggle for git repos */}
                                            {isGitRepo && !isWorktree && (
                                                <>
                                                    <label
                                                        className="flex items-center gap-1.5 mr-2 text-xs text-muted-foreground"
                                                        title={t('workspace.autoWorktreeDescription')}
                                                    >
                                                        <Switch
                                                            checked={workspace.autoWorktree ?? false}
                                                            onCheckedChange={() => handleToggleAutoWorktree(workspace)}
                                                            className="scale-75"
                                                        />
                                                        <span>{t('workspace.autoWorktree')}</span>
                                                    </label>
                                                    {workspace.autoWorktree && (
                                                        <Input
                                                            className="h-6 w-28 text-xs mr-2"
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
                                                </>
                                            )}
                                            {workspace.isTemporary && (
                                                <label className="flex items-center gap-1.5 mr-2 text-xs text-muted-foreground">
                                                    <Switch
                                                        checked={workspace.showInList}
                                                        onCheckedChange={() => handleToggleShowInList(workspace)}
                                                        className="scale-75"
                                                    />
                                                    <span>{t('workspace.showInList')}</span>
                                                </label>
                                            )}
                                            <Button
                                                size="icon"
                                                variant="ghost"
                                                className={`h-8 w-8 ${defaultWorkspaceId === workspace.id ? 'text-primary' : 'text-muted-foreground hover:text-primary'}`}
                                                onClick={() => handleSetDefaultWorkspace(defaultWorkspaceId === workspace.id ? undefined : workspace.id)}
                                                title={defaultWorkspaceId === workspace.id ? t('workspace.clearDefault') : t('workspace.setAsDefault')}
                                            >
                                                <StarIcon size={16} className={defaultWorkspaceId === workspace.id ? 'fill-current' : ''} />
                                            </Button>
                                            {!workspace.remoteHostId && (
                                                <Button
                                                    size="icon"
                                                    variant="ghost"
                                                    className="h-8 w-8"
                                                    onClick={() => handleOpenInFinder(workspace.path)}
                                                    title={platform === 'darwin' ? t('workspace.openInFinder') : t('workspace.openInExplorer')}
                                                >
                                                    <FolderOpenIcon size={16} />
                                                </Button>
                                            )}
                                            <Button
                                                size="icon"
                                                variant="ghost"
                                                className="h-8 w-8"
                                                onClick={() => setPinsDialogWorkspace(workspace)}
                                                title={t('workspace.pins.buttonTitle')}
                                            >
                                                <PinIcon size={16} />
                                            </Button>
                                            <Button
                                                size="icon"
                                                variant="ghost"
                                                className="h-8 w-8"
                                                onClick={() => handleStartEdit(workspace)}
                                                title={t('common.edit')}
                                            >
                                                <PencilIcon size={16} />
                                            </Button>
                                            <Button
                                                size="icon"
                                                variant="ghost"
                                                className="h-8 w-8 text-muted-foreground hover:text-destructive"
                                                onClick={() => handleDeleteWorkspace(workspace.id)}
                                                title={t('common.delete')}
                                            >
                                                <Trash2Icon size={16} />
                                            </Button>
                                        </div>
                                    )}
                                </div>
                            );
                        })}
                    </div>
                )}
            </Card>

            <Card className="p-6">
                <div className="mb-4">
                    <h3 className="text-lg font-medium flex items-center gap-2">
                        <ServerIcon size={18} />
                        {t('workspace.remote.hostsTitle')}
                    </h3>
                    <p className="text-sm text-muted-foreground mt-1">{t('workspace.remote.hostsDescription')}</p>
                </div>

                <div className="mb-4">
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
                            className="h-9 max-w-sm font-mono text-sm"
                        />
                        <Button size="sm" className="h-9" onClick={handleAddHost} disabled={!newHostTarget.trim() || isAddingHost}>
                            {isAddingHost ? <Loader2Icon size={14} className="mr-1.5 animate-spin" /> : <PlusIcon size={14} className="mr-1.5" />}
                            {t('workspace.remote.connect')}
                        </Button>
                    </div>
                    {addHostError && <p className="mt-2 text-xs text-destructive">{addHostError}</p>}
                </div>

                {remoteHosts.length === 0 ? (
                    <div className="text-center py-6 text-muted-foreground">
                        <ServerIcon size={40} className="mx-auto mb-2 opacity-50" />
                        <p className="text-sm">{t('workspace.remote.noHosts')}</p>
                    </div>
                ) : (
                    <div className="space-y-2">
                        {remoteHosts.map(host => {
                            const testResult = hostTestResults[host.id];
                            const status = testResult ? (testResult.ok ? 'connected' : 'error') : (host.status?.state ?? 'unknown');
                            return (
                                <div
                                    key={host.id}
                                    id={host.id}
                                    className="flex items-center gap-3 p-3 rounded-lg border bg-card hover:bg-muted transition-colors"
                                >
                                    <span
                                        className={cn(
                                            'size-2 flex-shrink-0 rounded-full',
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
                                    <div className="flex-1 min-w-0">
                                        <div className="flex items-center gap-2">
                                            <span className="font-medium truncate">{host.name}</span>
                                            {host.source === 'ssh_config' && (
                                                <Badge variant="outline" className="text-xs text-muted-foreground">
                                                    ssh config
                                                </Badge>
                                            )}
                                            {(host.workspaceCount ?? 0) > 0 && (
                                                <span className="text-xs text-muted-foreground">
                                                    {t('workspace.remote.projectCount', { count: host.workspaceCount })}
                                                </span>
                                            )}
                                        </div>
                                        <p className="text-xs text-muted-foreground truncate">
                                            {host.sshTarget}
                                            {testResult?.ok && typeof testResult.latencyMs === 'number' && ` · ${testResult.latencyMs}ms`}
                                            {testResult && !testResult.ok && testResult.error && ` · ${testResult.error}`}
                                            {!testResult && host.status?.state === 'error' && host.status.error && ` · ${host.status.error}`}
                                        </p>
                                    </div>
                                    <Button
                                        size="sm"
                                        variant="outline"
                                        className="h-8"
                                        disabled={testingHostId === host.id}
                                        onClick={() => handleTestHost(host)}
                                    >
                                        {testingHostId === host.id ? (
                                            <>
                                                <Loader2Icon size={14} className="mr-1.5 animate-spin" />
                                                {t('workspace.remote.testing')}
                                            </>
                                        ) : (
                                            t('workspace.remote.test')
                                        )}
                                    </Button>
                                    <Button
                                        size="icon"
                                        variant="ghost"
                                        className="h-8 w-8 text-muted-foreground hover:text-destructive"
                                        onClick={() => handleDeleteHost(host)}
                                        title={t('common.delete')}
                                    >
                                        <Trash2Icon size={16} />
                                    </Button>
                                </div>
                            );
                        })}
                    </div>
                )}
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
