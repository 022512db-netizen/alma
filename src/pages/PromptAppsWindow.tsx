import { useState, useCallback } from 'react';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Switch } from '@/components/ui/switch';
import { useI18n } from '@/hooks';
import { usePromptApps } from '@/hooks/usePromptApps';
import { Plus, Pencil, Trash2, History, GripVertical, Play, X } from 'lucide-react';
import type { PromptApp } from '@/types/prompt-app';
import { PromptAppEditor } from '@/components/prompt-apps/PromptAppEditor';
import { PromptAppRunner } from '@/components/prompt-apps/PromptAppRunner';
import { ExecutionHistory } from '@/components/prompt-apps/ExecutionHistory';

export function PromptAppsWindow() {
    const { t } = useI18n();
    const { promptApps, isLoading, updatePromptApp, deletePromptApp } = usePromptApps();
    const [editingApp, setEditingApp] = useState<PromptApp | null>(null);
    const [isEditorOpen, setIsEditorOpen] = useState(false);
    const [historyApp, setHistoryApp] = useState<PromptApp | null>(null);
    const [isHistoryOpen, setIsHistoryOpen] = useState(false);
    const [runningApp, setRunningApp] = useState<PromptApp | null>(null);
    const [isRunnerOpen, setIsRunnerOpen] = useState(false);

    const handleCreateNew = useCallback(() => {
        setEditingApp(null);
        setIsEditorOpen(true);
    }, []);

    const handleEdit = useCallback((app: PromptApp) => {
        setEditingApp(app);
        setIsEditorOpen(true);
    }, []);

    const handleDelete = useCallback(
        async (app: PromptApp) => {
            if (!confirm(t('promptApps.deleteConfirm') || 'Are you sure you want to delete this prompt app?')) {
                return;
            }
            await deletePromptApp(app.id);
        },
        [deletePromptApp, t]
    );

    const handleToggleEnabled = useCallback(
        async (app: PromptApp, enabled: boolean) => {
            await updatePromptApp(app.id, { enabled });
        },
        [updatePromptApp]
    );

    const handleViewHistory = useCallback((app: PromptApp) => {
        setHistoryApp(app);
        setIsHistoryOpen(true);
    }, []);

    const handleRunApp = useCallback((app: PromptApp) => {
        setRunningApp(app);
        setIsRunnerOpen(true);
    }, []);

    const handleEditorClose = useCallback(() => {
        setIsEditorOpen(false);
        setEditingApp(null);
    }, []);

    const handleHistoryClose = useCallback(() => {
        setIsHistoryOpen(false);
        setHistoryApp(null);
    }, []);

    const handleRunnerClose = useCallback(() => {
        setIsRunnerOpen(false);
        setRunningApp(null);
    }, []);

    const sortedApps = [...promptApps].sort((a, b) => a.sortOrder - b.sortOrder);

    return (
        <div className="h-screen flex flex-col bg-background">
            {/* Title bar drag region */}
            <div className="flex items-center justify-between px-6 py-4 border-b border-border" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                <div className="flex items-center gap-3">
                    <h1 className="text-lg font-semibold">{t('promptApps.title') || 'Prompt Apps'}</h1>
                </div>
                <div className="flex items-center gap-2">
                    <Button onClick={handleCreateNew} size="sm" className="gap-1" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        <Plus size={16} />
                        {t('promptApps.create') || 'New'}
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon"
                        onClick={() => window.promptAppsWindow?.close()}
                        className="text-muted-foreground hover:text-foreground"
                        style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                    >
                        <X className="w-4 h-4" />
                    </Button>
                </div>
            </div>

            {/* Content */}
            <div className="flex-1 overflow-y-auto p-4">
                {isLoading ? (
                    <div className="flex items-center justify-center py-8 text-muted-foreground">{t('common.loading') || 'Loading...'}</div>
                ) : sortedApps.length === 0 ? (
                    <div className="text-center py-12 text-muted-foreground">
                        <p className="text-lg mb-2">{t('promptApps.empty') || 'No prompt apps yet'}</p>
                        <p className="text-sm">{t('promptApps.emptyHint') || 'Create a prompt app to get started'}</p>
                    </div>
                ) : (
                    <div className="space-y-2 max-w-3xl mx-auto">
                        {sortedApps.map(app => (
                            <Card key={app.id} className="p-3 flex items-center gap-3 group hover:bg-muted/50 transition-colors">
                                <div className="cursor-grab text-muted-foreground/50 hover:text-muted-foreground">
                                    <GripVertical size={16} />
                                </div>

                                <div className="text-2xl w-8 h-8 flex items-center justify-center">{app.icon || '📝'}</div>

                                <div className="flex-1 min-w-0">
                                    <div className="font-medium truncate">{app.name}</div>
                                    {app.description && <div className="text-sm text-muted-foreground truncate">{app.description}</div>}
                                </div>

                                <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100 transition-opacity">
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        onClick={() => handleRunApp(app)}
                                        title={t('promptApps.run') || 'Run'}
                                        className="text-primary"
                                    >
                                        <Play size={16} />
                                    </Button>
                                    <Button variant="ghost" size="sm" onClick={() => handleViewHistory(app)} title={t('promptApps.history.title') || 'History'}>
                                        <History size={16} />
                                    </Button>
                                    <Button variant="ghost" size="sm" onClick={() => handleEdit(app)} title={t('common.edit') || 'Edit'}>
                                        <Pencil size={16} />
                                    </Button>
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        onClick={() => handleDelete(app)}
                                        className="text-destructive hover:text-destructive"
                                        title={t('common.delete') || 'Delete'}
                                    >
                                        <Trash2 size={16} />
                                    </Button>
                                </div>

                                <Switch checked={app.enabled} onCheckedChange={enabled => handleToggleEnabled(app, enabled)} />
                            </Card>
                        ))}
                    </div>
                )}
            </div>

            {/* Dialogs */}
            <PromptAppEditor open={isEditorOpen} onOpenChange={handleEditorClose} promptApp={editingApp} />

            {historyApp && <ExecutionHistory open={isHistoryOpen} onOpenChange={handleHistoryClose} promptApp={historyApp} />}

            {runningApp && <PromptAppRunner open={isRunnerOpen} onOpenChange={handleRunnerClose} promptApp={runningApp} />}
        </div>
    );
}
