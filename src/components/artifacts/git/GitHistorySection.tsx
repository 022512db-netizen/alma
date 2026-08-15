import { memo, useState, useCallback, useEffect } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { GitCommit } from '@/types/git';
import { GitCommitItem } from './GitCommitItem';
import { Button } from '@/components/ui/button';
import { ChevronDown, ChevronRight, Loader2, History } from 'lucide-react';

interface GitHistorySectionProps {
    workspaceId: string;
    refreshTrigger?: number; // Increment this to trigger a refresh
    selectedCommitHash?: string | null;
    onSelectCommit?: (hash: string) => void;
}

const INITIAL_LIMIT = 10;
const LOAD_MORE_COUNT = 20;

export const GitHistorySection = memo(function GitHistorySection({ workspaceId, refreshTrigger, selectedCommitHash, onSelectCommit }: GitHistorySectionProps) {
    const [isOpen, setIsOpen] = useState(true);
    const [limit, setLimit] = useState(INITIAL_LIMIT);

    const { data, isLoading, mutate } = useSWR<{ commits: GitCommit[] }>(
        workspaceId ? ['git-log', workspaceId, limit] : null,
        () => workspaceApiClient.getGitLog(workspaceId, limit),
        {
            revalidateOnFocus: true,
            dedupingInterval: 2000,
            refreshInterval: 5000, // Auto-refresh every 5 seconds to detect new commits
        }
    );

    // Refresh when refreshTrigger changes
    useEffect(() => {
        if (refreshTrigger !== undefined && refreshTrigger > 0) {
            mutate();
        }
    }, [refreshTrigger, mutate]);

    const commits = data?.commits ?? [];
    const hasMore = commits.length === limit;

    const handleLoadMore = useCallback(() => {
        setLimit(prev => prev + LOAD_MORE_COUNT);
    }, []);

    return (
        <div className="space-y-1 min-w-0">
            <button className="flex items-center gap-1 text-xs font-medium hover:text-foreground text-muted-foreground" onClick={() => setIsOpen(!isOpen)}>
                {isOpen ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                <History className="size-3" />
                <span>HEAD</span>
            </button>

            {isOpen && (
                <div className="ml-1 space-y-0.5 min-w-0">
                    {isLoading && commits.length === 0 ? (
                        <div className="flex items-center justify-center py-4 text-muted-foreground">
                            <Loader2 className="size-4 animate-spin mr-2" />
                            <span className="text-sm">{i18n.t('artifactsUi.loadingHistory')}</span>
                        </div>
                    ) : commits.length === 0 ? (
                        <div className="py-4 text-center text-sm text-muted-foreground">{i18n.t('artifactsUi.noCommits')}</div>
                    ) : (
                        <>
                            {commits.map(commit => (
                                <GitCommitItem
                                    key={commit.hash}
                                    commit={commit}
                                    isSelected={selectedCommitHash === commit.hash}
                                    onClick={() => onSelectCommit?.(commit.hash)}
                                />
                            ))}

                            {hasMore && (
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    className="w-full h-7 text-xs text-muted-foreground"
                                    onClick={handleLoadMore}
                                    disabled={isLoading}
                                >
                                    {isLoading ? (
                                        <>
                                            <Loader2 className="size-3 mr-1 animate-spin" />
                                            {i18n.t('common.loading')}
                                        </>
                                    ) : (
                                        i18n.t('artifactsUi.loadMore')
                                    )}
                                </Button>
                            )}
                        </>
                    )}
                </div>
            )}
        </div>
    );
});
