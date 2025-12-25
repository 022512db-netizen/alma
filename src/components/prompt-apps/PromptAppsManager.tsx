import { useState, useCallback, useRef, useEffect } from 'react';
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
import { cn } from '@/lib/utils';

interface PromptAppsManagerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function PromptAppsManager({ open, onOpenChange }: PromptAppsManagerProps) {
    const { t } = useI18n();
    const { promptApps, isLoading, updatePromptApp, deletePromptApp, reorderPromptApps } = usePromptApps();
    const [editingApp, setEditingApp] = useState<PromptApp | null>(null);
    const [isEditorOpen, setIsEditorOpen] = useState(false);
    const [historyApp, setHistoryApp] = useState<PromptApp | null>(null);
    const [isHistoryOpen, setIsHistoryOpen] = useState(false);
    const [draggedId, setDraggedId] = useState<string | null>(null);
    const [localApps, setLocalApps] = useState<PromptApp[]>([]);
    const isDraggingRef = useRef(false);
    const initialOrderRef = useRef<string[]>([]);

    // Sync local state with remote data (already sorted from hook)
    useEffect(() => {
        // Only sync if not currently dragging
        if (!isDraggingRef.current) {
            setLocalApps(promptApps);
        }
    }, [promptApps]);

    const handleCreateNew = useCallback(() => {
        onOpenChange(false); // Close manager first to prevent backdrop flicker
        setEditingApp(null);
        setIsEditorOpen(true);
    }, [onOpenChange]);

    const handleEdit = useCallback(
        (app: PromptApp) => {
            onOpenChange(false); // Close manager first to prevent backdrop flicker
            setEditingApp(app);
            setIsEditorOpen(true);
        },
        [onOpenChange]
    );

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
        onOpenChange(true); // Reopen manager after editor closes
    }, [onOpenChange]);

    const handleHistoryClose = useCallback(() => {
        setIsHistoryOpen(false);
        setHistoryApp(null);
    }, []);

    const handleDragStart = useCallback(
        (e: React.DragEvent, app: PromptApp) => {
            isDraggingRef.current = true;
            initialOrderRef.current = localApps.map(a => a.id);
            setDraggedId(app.id);
            e.dataTransfer.effectAllowed = 'move';
            e.dataTransfer.setData('text/plain', app.id);
        },
        [localApps]
    );

    const handleDragOver = useCallback(
        (e: React.DragEvent, targetIndex: number) => {
            e.preventDefault();
            e.dataTransfer.dropEffect = 'move';

            if (!draggedId) return;

            // Find current index of dragged item
            const currentIndex = localApps.findIndex(app => app.id === draggedId);
            if (currentIndex === -1 || currentIndex === targetIndex) return;

            // Move item in real-time
            setLocalApps(prev => {
                const newOrder = [...prev];
                const [removed] = newOrder.splice(currentIndex, 1);
                newOrder.splice(targetIndex, 0, removed);
                return newOrder;
            });
        },
        [draggedId, localApps]
    );

    const handleDrop = useCallback(
        (e: React.DragEvent) => {
            e.preventDefault();

            // Check if order changed
            const newOrder = localApps.map(app => app.id);
            const orderChanged = initialOrderRef.current.some((id, index) => newOrder[index] !== id);

            if (orderChanged) {
                // Save to server
                reorderPromptApps(newOrder);
            }

            isDraggingRef.current = false;
            initialOrderRef.current = [];
            setDraggedId(null);
        },
        [localApps, reorderPromptApps]
    );

    const handleDragEnd = useCallback(() => {
        // Check if order changed (in case drop wasn't on a valid target)
        const newOrder = localApps.map(app => app.id);
        const orderChanged = initialOrderRef.current.some((id, index) => newOrder[index] !== id);

        if (orderChanged) {
            reorderPromptApps(newOrder);
        }

        isDraggingRef.current = false;
        initialOrderRef.current = [];
        setDraggedId(null);
    }, [localApps, reorderPromptApps]);

    return (
        <>
            <Dialog open={open} onOpenChange={onOpenChange}>
                <DialogContent className="max-w-xl max-h-[80vh] overflow-hidden flex flex-col !p-0">
                    <DialogHeader className="px-5 pt-5 pb-3">
                        <DialogTitle className="flex items-center justify-between">
                            <span>{t('promptApps.title') || 'Prompt Apps'}</span>
                            <Button onClick={handleCreateNew} size="sm" className="gap-1">
                                <Plus size={16} />
                                {t('promptApps.create') || 'New App'}
                            </Button>
                        </DialogTitle>
                    </DialogHeader>

                    <div className="flex-1 overflow-y-auto px-5 pb-5">
                        {isLoading ? (
                            <div className="flex items-center justify-center py-8 text-muted-foreground">{t('common.loading') || 'Loading...'}</div>
                        ) : localApps.length === 0 ? (
                            <div className="text-center py-12 text-muted-foreground">
                                <p className="text-lg mb-2">{t('promptApps.empty') || 'No prompt apps yet'}</p>
                                <p className="text-sm">{t('promptApps.emptyHint') || 'Create a prompt app to get started'}</p>
                            </div>
                        ) : (
                            <div className="divide-y divide-border/50">
                                {localApps.map((app, index) => (
                                    <div
                                        key={app.id}
                                        draggable
                                        onDragStart={e => handleDragStart(e, app)}
                                        onDragOver={e => handleDragOver(e, index)}
                                        onDrop={handleDrop}
                                        onDragEnd={handleDragEnd}
                                        className={cn(
                                            'flex items-center gap-3 py-3 group hover:bg-muted/30 rounded-md transition-colors',
                                            draggedId === app.id && 'opacity-50 bg-muted/30'
                                        )}
                                    >
                                        <div className="cursor-grab active:cursor-grabbing text-muted-foreground/40 hover:text-muted-foreground transition-colors">
                                            <GripVertical size={16} />
                                        </div>

                                        <div className="text-xl w-7 h-7 flex items-center justify-center shrink-0">
                                            <TwemojiIcon emoji={app.icon || '📝'} />
                                        </div>

                                        <div className="flex-1 min-w-0">
                                            <div className="font-medium text-sm truncate">{app.name}</div>
                                            {app.description && <div className="text-xs text-muted-foreground truncate">{app.description}</div>}
                                        </div>

                                        <div className="flex items-center gap-0.5 opacity-0 group-hover:opacity-100 transition-opacity">
                                            <Button
                                                variant="ghost"
                                                size="icon"
                                                className="h-7 w-7"
                                                onClick={() => handleViewHistory(app)}
                                                title={t('promptApps.history.title') || 'History'}
                                            >
                                                <History size={14} />
                                            </Button>
                                            <Button
                                                variant="ghost"
                                                size="icon"
                                                className="h-7 w-7"
                                                onClick={() => handleEdit(app)}
                                                title={t('common.edit') || 'Edit'}
                                            >
                                                <Pencil size={14} />
                                            </Button>
                                            <Button
                                                variant="ghost"
                                                size="icon"
                                                className="h-7 w-7 text-destructive hover:text-destructive"
                                                onClick={() => handleDelete(app)}
                                                title={t('common.delete') || 'Delete'}
                                            >
                                                <Trash2 size={14} />
                                            </Button>
                                        </div>

                                        <Switch checked={app.enabled} onCheckedChange={enabled => handleToggleEnabled(app, enabled)} />
                                    </div>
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
