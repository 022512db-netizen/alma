import { useState, useEffect, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { Input } from '@/components/ui/input';
import { Badge } from '@/components/ui/badge';
import { FolderIcon, Trash2Icon, PencilIcon, CheckIcon, XIcon, PlusIcon, FolderOpenIcon, AlertCircleIcon, StarIcon, GitBranchIcon } from 'lucide-react';
import { useI18n, useSettings } from '@/hooks';
import { workspaceApiClient, type Workspace } from '@/services';

export function WorkspaceSettings() {
    const { t } = useI18n();
    const { settings, updateSettings } = useSettings();
    const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
    const [isLoading, setIsLoading] = useState(true);
    const [showTemporary, setShowTemporary] = useState(false);
    const [editingId, setEditingId] = useState<string | null>(null);
    const [editingName, setEditingName] = useState('');
    const [deleteError, setDeleteError] = useState<string | null>(null);
    const [gitRepoStatus, setGitRepoStatus] = useState<Record<string, boolean>>({});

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
                                    <FolderOpenIcon size={20} className="flex-shrink-0 text-muted-foreground" />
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
                                                <p className="text-xs text-muted-foreground truncate">{workspace.path}</p>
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
                                            <Button
                                                size="icon"
                                                variant="ghost"
                                                className="h-8 w-8"
                                                onClick={() => handleOpenInFinder(workspace.path)}
                                                title={t('workspace.openInFinder')}
                                            >
                                                <FolderOpenIcon size={16} />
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
        </div>
    );
}
