import { memo, useCallback, useState, useRef } from 'react';
import i18n from '@/lib/i18n';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { Loader2, Wand2 } from 'lucide-react';
import { cn } from '@/lib/utils';

interface GitCommitSectionProps {
    workspaceId: string;
    hasStaged: boolean;
    onCommit: () => void;
}

export const GitCommitSection = memo(function GitCommitSection({ workspaceId, hasStaged, onCommit }: GitCommitSectionProps) {
    const [message, setMessage] = useState('');
    const [isCommitting, setIsCommitting] = useState(false);
    const [isGenerating, setIsGenerating] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const textareaRef = useRef<HTMLTextAreaElement>(null);

    const handleCommit = useCallback(async () => {
        if (!message.trim() || !hasStaged) return;

        setIsCommitting(true);
        setError(null);

        try {
            await workspaceApiClient.createCommit(workspaceId, message.trim());
            setMessage('');
            onCommit();
        } catch (err) {
            console.error('Failed to commit:', err);
            setError(err instanceof Error ? err.message : i18n.t('artifactsUi.failedCreateCommit'));
        } finally {
            setIsCommitting(false);
        }
    }, [workspaceId, message, hasStaged, onCommit]);

    const handleGenerateMessage = useCallback(async () => {
        if (!hasStaged || isGenerating) return;

        setIsGenerating(true);
        setError(null);

        try {
            const result = await workspaceApiClient.generateCommitMessage(workspaceId);
            setMessage(result.message);
            // Focus the textarea after generating
            textareaRef.current?.focus();
        } catch (err) {
            console.error('Failed to generate commit message:', err);
            setError(err instanceof Error ? err.message : i18n.t('artifactsUi.failedGenerateCommitMessage'));
        } finally {
            setIsGenerating(false);
        }
    }, [workspaceId, hasStaged, isGenerating]);

    // Handle keyboard shortcut (Cmd+Enter or Ctrl+Enter)
    const handleKeyDown = useCallback(
        (e: React.KeyboardEvent) => {
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                e.preventDefault();
                handleCommit();
            }
        },
        [handleCommit]
    );

    const canCommit = message.trim().length > 0 && hasStaged && !isCommitting;

    return (
        <div className="space-y-2">
            <div className="relative">
                <Textarea
                    ref={textareaRef}
                    placeholder={i18n.t('artifactsUi.commitMessagePlaceholder')}
                    value={message}
                    onChange={e => setMessage(e.target.value)}
                    onKeyDown={handleKeyDown}
                    className={cn('min-h-[72px] resize-none text-sm pr-9', 'focus-visible:ring-1 focus-visible:ring-ring')}
                    disabled={isCommitting || isGenerating}
                />
                {/* Magic wand button */}
                <button
                    type="button"
                    className="absolute top-2 right-2 text-muted-foreground hover:text-foreground disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
                    onClick={handleGenerateMessage}
                    disabled={!hasStaged || isGenerating || isCommitting}
                    title={i18n.t('artifactsUi.generateCommitMessage')}
                >
                    {isGenerating ? <Loader2 className="size-4 animate-spin" /> : <Wand2 className="size-4" />}
                </button>
            </div>

            {error && <p className="text-xs text-destructive">{error}</p>}

            <Button className="w-full" size="sm" onClick={handleCommit} disabled={!canCommit}>
                {isCommitting ? (
                    <>
                        <Loader2 className="size-3.5 mr-1.5 animate-spin" />
                        {i18n.t('artifactsUi.committing')}
                    </>
                ) : (
                    <>
                        {i18n.t('artifactsUi.commit')}
                        <kbd className="ml-2 pointer-events-none inline-flex h-5 select-none items-center gap-1 rounded border bg-muted px-1.5 font-mono text-[10px] font-medium text-muted-foreground">
                            <span className="text-xs">⌘</span>↵
                        </kbd>
                    </>
                )}
            </Button>

            {!hasStaged && message.trim().length > 0 && <p className="text-xs text-muted-foreground text-center">{i18n.t('artifactsUi.stageToCommit')}</p>}
        </div>
    );
});
