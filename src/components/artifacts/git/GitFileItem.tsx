import { memo, useCallback, useState } from 'react';
import i18n from '@/lib/i18n';
import { GitFileChange, statusColors, statusIcons } from '@/types/git';
import { Checkbox } from '@/components/ui/checkbox';
import { RotateCcw, Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';

interface GitFileItemProps {
    file: GitFileChange;
    onStage?: (path: string) => Promise<void>;
    onUnstage?: (path: string) => Promise<void>;
    onDiscard?: (path: string) => Promise<void>;
    onClick?: (path: string, staged: boolean) => void;
    isLoading?: boolean;
}

export const GitFileItem = memo(function GitFileItem({ file, onStage, onUnstage, onDiscard, onClick, isLoading }: GitFileItemProps) {
    const [isHovered, setIsHovered] = useState(false);
    const [isDiscarding, setIsDiscarding] = useState(false);

    const handleClick = useCallback(() => {
        onClick?.(file.path, file.staged);
    }, [onClick, file.path, file.staged]);

    const handleToggle = useCallback(async () => {
        if (file.staged && onUnstage) {
            await onUnstage(file.path);
        } else if (!file.staged && onStage) {
            await onStage(file.path);
        }
    }, [file, onStage, onUnstage]);

    const handleDiscard = useCallback(async () => {
        if (!onDiscard) return;
        setIsDiscarding(true);
        try {
            await onDiscard(file.path);
        } finally {
            setIsDiscarding(false);
        }
    }, [file.path, onDiscard]);

    // Get the filename from the path
    const fileName = file.path.split('/').pop() ?? file.path;
    const directory = file.path.split('/').slice(0, -1).join('/');

    return (
        <div
            className={cn('group flex items-center gap-2 py-1 px-2 rounded-sm', 'hover:bg-muted/50 transition-colors', isLoading && 'opacity-50')}
            onMouseEnter={() => setIsHovered(true)}
            onMouseLeave={() => setIsHovered(false)}
        >
            <Checkbox checked={file.staged} onCheckedChange={handleToggle} disabled={isLoading} className="size-3.5" />

            <button
                type="button"
                className="flex-1 min-w-0 flex items-center gap-1.5 text-left cursor-pointer hover:text-foreground transition-colors"
                onClick={handleClick}
                title={file.path}
            >
                <span className={cn('font-mono text-xs font-medium', statusColors[file.status])}>{statusIcons[file.status]}</span>
                <span className="text-sm truncate">{fileName}</span>
                {directory && <span className="text-xs text-muted-foreground truncate">{directory}</span>}
            </button>

            {/* Discard button - only show for unstaged, non-untracked files */}
            {!file.staged && file.status !== 'untracked' && onDiscard && (
                <button
                    type="button"
                    className={cn(
                        'size-5 shrink-0 rounded-sm inline-flex items-center justify-center text-muted-foreground transition-opacity',
                        'opacity-0 hover:opacity-100 hover:bg-muted',
                        isHovered && 'opacity-70'
                    )}
                    onClick={handleDiscard}
                    disabled={isDiscarding}
                    title={i18n.t('artifactsUi.discardChanges')}
                    aria-label={i18n.t('artifactsUi.discardChanges')}
                >
                    {isDiscarding ? <Loader2 className="size-3 animate-spin" /> : <RotateCcw className="size-3" />}
                </button>
            )}
        </div>
    );
});
