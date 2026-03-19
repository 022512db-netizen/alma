import { useCallback } from 'react';
import { useSafeNavigate } from '@/hooks/useSafeNavigate';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { useI18n } from '@/hooks';
import { usePromptAppExecutions } from '@/hooks/usePromptAppExecutions';
import { ExternalLink, RotateCcw, Trash2, Paperclip } from 'lucide-react';
import type { PromptApp, PromptAppExecution } from '@/types/prompt-app';

interface ExecutionHistoryProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    promptApp: PromptApp;
    onRerun?: (values: Record<string, unknown>) => void;
    onNavigateToChat?: () => void;
}

export function ExecutionHistory({ open, onOpenChange, promptApp, onRerun, onNavigateToChat }: ExecutionHistoryProps) {
    const { t } = useI18n();
    const navigate = useSafeNavigate();
    const { executions, isLoading, deleteExecution } = usePromptAppExecutions(promptApp?.id);

    const handleOpenThread = useCallback(
        (threadId: string) => {
            // Check if we're in a standalone window with IPC available
            if (window.promptAppRunner?.navigateToThread) {
                // Keep dialogs open in standalone window, just navigate main window
                window.promptAppRunner.navigateToThread(threadId);
            } else {
                // In dialog mode, close everything and navigate
                onOpenChange(false);
                onNavigateToChat?.();
                if (navigate) {
                    navigate(`/chat/${threadId}`);
                }
            }
        },
        [navigate, onOpenChange, onNavigateToChat]
    );

    const handleRerun = useCallback(
        (execution: PromptAppExecution) => {
            if (onRerun) {
                onRerun(execution.inputValues);
            }
        },
        [onRerun]
    );

    const handleDelete = useCallback(
        async (executionId: string) => {
            if (!confirm(t('promptApps.history.deleteConfirm') || 'Delete this execution record?')) {
                return;
            }
            await deleteExecution(executionId);
        },
        [deleteExecution, t]
    );

    const formatDate = (dateString: string) => {
        const date = new Date(dateString);
        return date.toLocaleString(undefined, {
            year: 'numeric',
            month: 'short',
            day: 'numeric',
            hour: '2-digit',
            minute: '2-digit',
        });
    };

    const formatInputValues = (values: Record<string, unknown>) => {
        const entries = Object.entries(values).filter(([, v]) => v !== '' && v !== null && v !== undefined);
        if (entries.length === 0) return '';
        return entries
            .map(([key, value]) => {
                const displayValue = typeof value === 'boolean' ? (value ? 'Yes' : 'No') : String(value);
                const truncated = displayValue.length > 30 ? displayValue.slice(0, 30) + '...' : displayValue;
                return `${key}: ${truncated}`;
            })
            .join(', ');
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-xl max-h-[80vh] overflow-hidden flex flex-col">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2">
                        <span className="text-xl">{promptApp?.icon || '📝'}</span>
                        <span>
                            {promptApp?.name} - {t('promptApps.history.title') || 'History'}
                        </span>
                    </DialogTitle>
                </DialogHeader>

                <OverflowContainer className="flex-1 min-h-0">
                    {isLoading ? (
                        <div className="flex items-center justify-center py-8 text-muted-foreground">{t('common.loading') || 'Loading...'}</div>
                    ) : executions.length === 0 ? (
                        <div className="text-center py-12 text-muted-foreground">
                            <p>{t('promptApps.history.empty') || 'No execution history yet'}</p>
                            <p className="text-sm mt-1">{t('promptApps.history.emptyHint') || 'Run this app to create history'}</p>
                        </div>
                    ) : (
                        <div className="space-y-3 p-1">
                            {executions.map(execution => (
                                <div key={execution.id} className="border rounded-lg p-3 space-y-2 hover:bg-muted/30 transition-colors">
                                    <div className="flex items-start justify-between gap-2">
                                        <div className="flex-1 min-w-0">
                                            <div className="text-sm font-medium">{formatDate(execution.createdAt)}</div>
                                            <div className="text-xs text-muted-foreground truncate">{formatInputValues(execution.inputValues)}</div>
                                            {execution.attachmentCount > 0 && (
                                                <div className="flex items-center gap-1 text-xs text-muted-foreground mt-1">
                                                    <Paperclip size={12} />
                                                    <span>
                                                        {execution.attachmentCount} {t('promptApps.history.attachments') || 'attachments'}
                                                    </span>
                                                </div>
                                            )}
                                        </div>
                                        <div className="flex items-center gap-1">
                                            {execution.threadId ? (
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    onClick={() => handleOpenThread(execution.threadId!)}
                                                    title={t('promptApps.history.openChat') || 'Open Chat'}
                                                >
                                                    <ExternalLink size={14} />
                                                </Button>
                                            ) : (
                                                <Button variant="ghost" size="sm" disabled title={t('promptApps.history.threadDeleted') || 'Thread deleted'}>
                                                    <ExternalLink size={14} className="opacity-30" />
                                                </Button>
                                            )}
                                            {onRerun && (
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    onClick={() => handleRerun(execution)}
                                                    title={t('promptApps.history.rerun') || 'Re-run with these values'}
                                                >
                                                    <RotateCcw size={14} />
                                                </Button>
                                            )}
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                onClick={() => handleDelete(execution.id)}
                                                className="text-destructive hover:text-destructive"
                                                title={t('common.delete') || 'Delete'}
                                            >
                                                <Trash2 size={14} />
                                            </Button>
                                        </div>
                                    </div>

                                    {/* Generated Prompt Preview */}
                                    <details className="text-xs">
                                        <summary className="cursor-pointer text-muted-foreground hover:text-foreground">
                                            {t('promptApps.history.showPrompt') || 'Show generated prompt'}
                                        </summary>
                                        <div className="mt-2 p-2 bg-muted/50 rounded text-xs font-mono whitespace-pre-wrap max-h-[100px] overflow-y-auto">
                                            {execution.generatedPrompt}
                                        </div>
                                    </details>
                                </div>
                            ))}
                        </div>
                    )}
                </OverflowContainer>
            </DialogContent>
        </Dialog>
    );
}
