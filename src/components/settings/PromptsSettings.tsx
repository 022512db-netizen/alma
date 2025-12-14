import { useState } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog';
import { useI18n, usePrompts } from '@/hooks';
import { Plus, Pencil, Trash2, GripVertical } from 'lucide-react';
import type { Prompt } from '@/types/prompt';

export function PromptsSettings() {
    const { t } = useI18n();
    const { prompts, createPrompt, updatePrompt, deletePrompt, isLoading } = usePrompts();

    const [dialogOpen, setDialogOpen] = useState(false);
    const [editingPrompt, setEditingPrompt] = useState<Prompt | null>(null);
    const [name, setName] = useState('');
    const [content, setContent] = useState('');
    const [error, setError] = useState('');
    const [deleteConfirmId, setDeleteConfirmId] = useState<string | null>(null);

    const resetForm = () => {
        setName('');
        setContent('');
        setError('');
        setEditingPrompt(null);
    };

    const handleOpenDialog = (prompt?: Prompt) => {
        if (prompt) {
            setEditingPrompt(prompt);
            setName(prompt.name);
            setContent(prompt.content);
        } else {
            resetForm();
        }
        setDialogOpen(true);
    };

    const handleCloseDialog = () => {
        setDialogOpen(false);
        resetForm();
    };

    const handleSave = async () => {
        if (!name.trim()) {
            setError(t('settings.prompts.nameRequired'));
            return;
        }
        if (!content.trim()) {
            setError(t('settings.prompts.contentRequired'));
            return;
        }

        // Validate name format (only alphanumeric, hyphens, underscores)
        if (!/^[a-zA-Z0-9_-]+$/.test(name.trim())) {
            setError(t('settings.prompts.nameFormatError'));
            return;
        }

        try {
            if (editingPrompt) {
                await updatePrompt(editingPrompt.id, { name: name.trim(), content: content.trim() });
            } else {
                await createPrompt({ name: name.trim(), content: content.trim() });
            }
            handleCloseDialog();
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Failed to save prompt');
        }
    };

    const handleDelete = async (id: string) => {
        try {
            await deletePrompt(id);
            setDeleteConfirmId(null);
        } catch (err) {
            console.error('Failed to delete prompt:', err);
        }
    };

    if (isLoading) {
        return (
            <div className="flex items-center justify-center py-8">
                <div className="text-sm text-gray-500">{t('common.loading')}</div>
            </div>
        );
    }

    return (
        <div className="space-y-6">
            <Card className="p-6">
                <div className="flex items-center justify-between mb-4">
                    <div>
                        <h3 className="text-lg font-medium">{t('settings.prompts.title')}</h3>
                        <p className="text-xs text-gray-500 mt-1">{t('settings.prompts.description')}</p>
                    </div>
                    <Button onClick={() => handleOpenDialog()} size="sm" className="gap-1.5">
                        <Plus size={16} />
                        {t('settings.prompts.add')}
                    </Button>
                </div>

                {prompts.length === 0 ? (
                    <div className="text-center py-8 text-gray-500">
                        <p className="text-sm">{t('settings.prompts.noPrompts')}</p>
                        <p className="text-xs mt-1">{t('settings.prompts.addFirst')}</p>
                    </div>
                ) : (
                    <div className="space-y-2">
                        {prompts.map(prompt => (
                            <div
                                key={prompt.id}
                                className="flex items-start gap-3 p-3 rounded-lg border border-gray-200 dark:border-neutral-700 hover:bg-gray-50 dark:hover:bg-neutral-800/50 transition-colors"
                            >
                                <div className="flex-shrink-0 pt-0.5 text-gray-400 cursor-grab">
                                    <GripVertical size={16} />
                                </div>
                                <div className="flex-1 min-w-0">
                                    <div className="flex items-center gap-2">
                                        <span className="font-medium text-sm">{prompt.name}</span>
                                        <span className="text-xs text-gray-400 font-mono">/prompts:{prompt.name}</span>
                                    </div>
                                    <p className="text-xs text-gray-500 mt-1 line-clamp-2">{prompt.content}</p>
                                </div>
                                <div className="flex items-center gap-1 flex-shrink-0">
                                    <Button variant="ghost" size="sm" className="h-8 w-8 p-0" onClick={() => handleOpenDialog(prompt)}>
                                        <Pencil size={14} />
                                    </Button>
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        className="h-8 w-8 p-0 text-red-500 hover:text-red-600 hover:bg-red-50 dark:hover:bg-red-950/20"
                                        onClick={() => setDeleteConfirmId(prompt.id)}
                                    >
                                        <Trash2 size={14} />
                                    </Button>
                                </div>
                            </div>
                        ))}
                    </div>
                )}
            </Card>

            {/* Add/Edit Dialog */}
            <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>{editingPrompt ? t('settings.prompts.edit') : t('settings.prompts.add')}</DialogTitle>
                    </DialogHeader>
                    <div className="px-5 space-y-4">
                        <div>
                            <label className="block text-sm font-medium mb-1.5">{t('settings.prompts.name')}</label>
                            <Input
                                value={name}
                                onChange={e => {
                                    setName(e.target.value);
                                    setError('');
                                }}
                                placeholder={t('settings.prompts.namePlaceholder')}
                            />
                            <p className="text-xs text-gray-500 mt-1">{t('settings.prompts.nameHint')}</p>
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-1.5">{t('settings.prompts.content')}</label>
                            <Textarea
                                value={content}
                                onChange={e => {
                                    setContent(e.target.value);
                                    setError('');
                                }}
                                placeholder={t('settings.prompts.contentPlaceholder')}
                                rows={6}
                            />
                        </div>
                        {error && <p className="text-sm text-red-500">{error}</p>}
                    </div>
                    <DialogFooter>
                        <Button variant="ghost" onClick={handleCloseDialog}>
                            {t('common.cancel')}
                        </Button>
                        <Button onClick={handleSave}>{t('common.save')}</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* Delete Confirmation Dialog */}
            <Dialog open={!!deleteConfirmId} onOpenChange={open => !open && setDeleteConfirmId(null)}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>{t('settings.prompts.delete')}</DialogTitle>
                    </DialogHeader>
                    <div className="px-5 py-2">
                        <p className="text-sm text-gray-600 dark:text-gray-400">{t('settings.prompts.deleteConfirm')}</p>
                    </div>
                    <DialogFooter>
                        <Button variant="ghost" onClick={() => setDeleteConfirmId(null)}>
                            {t('common.cancel')}
                        </Button>
                        <Button variant="destructive" onClick={() => deleteConfirmId && handleDelete(deleteConfirmId)}>
                            {t('common.delete')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </div>
    );
}
