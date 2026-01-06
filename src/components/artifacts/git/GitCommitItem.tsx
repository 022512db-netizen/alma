import { memo } from 'react';
import { GitCommit } from '@/types/git';
import { formatDistanceToNow } from 'date-fns';
import { cn } from '@/lib/utils';

interface GitCommitItemProps {
    commit: GitCommit;
    isSelected?: boolean;
    onClick?: () => void;
}

export const GitCommitItem = memo(function GitCommitItem({ commit, isSelected, onClick }: GitCommitItemProps) {
    const timeAgo = formatDistanceToNow(new Date(commit.date), { addSuffix: true });

    return (
        <button
            className={cn(
                'group w-full text-left py-1.5 px-2 rounded-sm transition-colors overflow-hidden',
                isSelected ? 'bg-primary/10' : 'hover:bg-muted/50'
            )}
            onClick={onClick}
        >
            <div className="flex items-start gap-2 min-w-0">
                {/* Commit hash */}
                <code className="text-xs font-mono text-primary/80 flex-shrink-0">{commit.shortHash}</code>

                {/* Message */}
                <div className="flex-1 min-w-0 overflow-hidden">
                    <p className="text-sm truncate" title={commit.message}>
                        {commit.message}
                    </p>
                    <p className="text-xs text-muted-foreground truncate">
                        <span className="font-medium">{commit.author}</span>
                        <span className="mx-1">·</span>
                        <span>{timeAgo}</span>
                    </p>
                </div>
            </div>
        </button>
    );
});
