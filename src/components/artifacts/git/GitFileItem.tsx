import { memo, useCallback, useState } from 'react';
import { GitFileChange, statusColors, statusIcons } from '@/types/git';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { RotateCcw, Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';

interface GitFileItemProps {
    file: GitFileChange;
    onStage?: (path: string) => Promise<void>;
    onUnstage?: (path: string) => Promise<void>;
    onDiscard?: (path: string) => Promise<void>;
    isLoading?: boolean;
}

export const GitFileItem = memo(function GitFileItem({ file, onStage, onUnstage, onDiscard, isLoading }: GitFileItemProps) {
    const [isHovered, setIsHovered] = useState(false);
    const [isDiscarding, setIsDiscarding] = useState(false);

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

            <div className="flex-1 min-w-0 flex items-center gap-1.5">
                <span className={cn('font-mono text-xs font-medium', statusColors[file.status])}>{statusIcons[file.status]}</span>
                <span className="text-sm truncate" title={file.path}>
                    {fileName}
                </span>
                {directory && (
                    <span className="text-xs text-muted-foreground truncate" title={directory}>
                        {directory}
                    </span>
                )}
            </div>

            {/* Discard button - only show for unstaged, non-untracked files */}
            {!file.staged && file.status !== 'untracked' && isHovered && onDiscard && (
                <Button
                    variant="ghost"
                    size="sm"
                    className="h-5 w-5 p-0 opacity-70 hover:opacity-100"
                    onClick={handleDiscard}
                    disabled={isDiscarding}
                    title="Discard changes"
                >
                    {isDiscarding ? <Loader2 className="size-3 animate-spin" /> : <RotateCcw className="size-3" />}
                </Button>
            )}
        </div>
    );
});
