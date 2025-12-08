import { useState, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import { useI18n } from '@/hooks';
import { usePromptApps } from '@/hooks/usePromptApps';
import { Plus, Pencil, Trash2, History, GripVertical } from 'lucide-react';
import type { PromptApp } from '@/types/prompt-app';
import { PromptAppEditor } from './PromptAppEditor';
import { ExecutionHistory } from './ExecutionHistory';

interface PromptAppsManagerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function PromptAppsManager({ open, onOpenChange }: PromptAppsManagerProps) {
    const { t } = useI18n();
    const { promptApps, isLoading, updatePromptApp, deletePromptApp } = usePromptApps();
    const [editingApp, setEditingApp] = useState<PromptApp | null>(null);
    const [isEditorOpen, setIsEditorOpen] = useState(false);
    const [historyApp, setHistoryApp] = useState<PromptApp | null>(null);
    const [isHistoryOpen, setIsHistoryOpen] = useState(false);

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

    const handleEditorClose = useCallback(() => {
        setIsEditorOpen(false);
        setEditingApp(null);
    }, []);

    const handleHistoryClose = useCallback(() => {
        setIsHistoryOpen(false);
        setHistoryApp(null);
    }, []);

    const sortedApps = [...promptApps].sort((a, b) => a.sortOrder - b.sortOrder);

    return (
        <>
            <Dialog open={open} onOpenChange={onOpenChange}>
                <DialogContent className="max-w-2xl max-h-[80vh] overflow-hidden flex flex-col">
                    <DialogHeader>
                        <DialogTitle className="flex items-center justify-between">
                            <span>{t('promptApps.title') || 'Prompt Apps'}</span>
                            <Button onClick={handleCreateNew} size="sm" className="gap-1">
                                <Plus size={16} />
                                {t('promptApps.create') || 'New'}
                            </Button>
                        </DialogTitle>
                    </DialogHeader>

                    <div className="flex-1 overflow-y-auto p-1">
                        {isLoading ? (
                            <div className="flex items-center justify-center py-8 text-muted-foreground">{t('common.loading') || 'Loading...'}</div>
                        ) : sortedApps.length === 0 ? (
                            <div className="text-center py-12 text-muted-foreground">
                                <p className="text-lg mb-2">{t('promptApps.empty') || 'No prompt apps yet'}</p>
                                <p className="text-sm">{t('promptApps.emptyHint') || 'Create a prompt app to get started'}</p>
                            </div>
                        ) : (
                            <div className="space-y-2">
                                {sortedApps.map(app => (
                                    <Card key={app.id} className="!flex-row !gap-3 !py-3 px-3 items-center group hover:bg-muted/50 transition-colors">
                                        <div className="cursor-grab text-muted-foreground/50 hover:text-muted-foreground">
                                            <GripVertical size={16} />
                                        </div>

                                        <div className="text-2xl w-8 h-8 flex items-center justify-center shrink-0">
                                            <TwemojiIcon emoji={app.icon || '📝'} />
                                        </div>

                                        <div className="flex-1 min-w-0">
                                            <div className="font-medium truncate">{app.name}</div>
                                            {app.description && <div className="text-sm text-muted-foreground truncate">{app.description}</div>}
                                        </div>

                                        <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100 transition-opacity">
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                onClick={() => handleViewHistory(app)}
                                                title={t('promptApps.history.title') || 'History'}
                                            >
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
                </DialogContent>
            </Dialog>

            <PromptAppEditor open={isEditorOpen} onOpenChange={handleEditorClose} promptApp={editingApp} />

            {historyApp && <ExecutionHistory open={isHistoryOpen} onOpenChange={handleHistoryClose} promptApp={historyApp} />}
        </>
    );
}
