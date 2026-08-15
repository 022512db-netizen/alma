import { memo, useState, useCallback, useEffect, useRef } from 'react';
import i18n from '@/lib/i18n';
import useSWR, { useSWRConfig } from 'swr';
import { GitPullRequest, RefreshCw, GitMerge, Loader2, ExternalLink, AlertTriangle, Check, GitCommitHorizontal, Wrench, ArrowUp } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { PostMergeDialog } from './PostMergeDialog';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { cn } from '@/lib/utils';
import type { PRInfo, GitHubStatus, WorktreeCleanupAction } from '@/types/github';

interface GitPRSectionProps {
    workspaceId: string;
    branchName: string;
    githubStatus: GitHubStatus;
    hasChanges: boolean;
    ahead: number;
    onRefresh: () => void;
}

export const GitPRSection = memo(function GitPRSection({ workspaceId, branchName, githubStatus, hasChanges, ahead, onRefresh }: GitPRSectionProps) {
    const { sendMessage, isGenerating } = useArtifactWorkspaceContext();
    const { mutate: globalMutate } = useSWRConfig();
    const [isCreatingPR, setIsCreatingPR] = useState(false);
    const [isFixingCI, setIsFixingCI] = useState(false);
    const [isCommittingAndPushing, setIsCommittingAndPushing] = useState(false);
    const [isPostMergeDialogOpen, setIsPostMergeDialogOpen] = useState(false);
    const [isMerging, setIsMerging] = useState(false);
    const [isUpdating, setIsUpdating] = useState(false);
    const [error, setError] = useState<string | null>(null);

    // Fetch PR info with auto-refresh when checks haven't succeeded yet
    const {
        data: prInfo,
        isLoading,
        mutate: refreshPR,
    } = useSWR<PRInfo | null>(
        workspaceId && githubStatus.isAuthenticated ? ['workspace-pr', workspaceId] : null,
        () => workspaceApiClient.getWorkspacePR(workspaceId),
        {
            // Each tick spawns a `gh` shell subprocess; at workspace-heavy
            // setups (30+) these were piling up and contributing to main-
            // process OOMs. Slowed both tiers down — checks still resolve
            // within ~1 min and merged state within ~5 min, which matches
            // user expectations of "loosely live" rather than realtime.
            refreshInterval: data => {
                if (data?.state === 'OPEN' && data?.checksStatus !== 'SUCCESS') {
                    return 60_000; // 1 minute while CI is running
                }
                if (data?.state === 'OPEN') {
                    return 5 * 60_000; // 5 minutes once checks pass
                }
                return 0; // No polling for merged/closed PRs
            },
            revalidateOnFocus: false,
            dedupingInterval: 30_000,
        }
    );

    // When PR state changes to MERGED (e.g., merged externally on GitHub), update sidebar badge
    const prevStateRef = useRef(prInfo?.state);
    useEffect(() => {
        if (prevStateRef.current !== 'MERGED' && prInfo?.state === 'MERGED') {
            globalMutate(key => Array.isArray(key) && key[0] === 'workspace-pr-merged-batch');
        }
        prevStateRef.current = prInfo?.state;
    }, [prInfo, globalMutate]);

    // Auto-poll git status when PR is open and ahead > 0 (waiting for push to be reflected)
    useEffect(() => {
        if (!prInfo || prInfo.state !== 'OPEN' || ahead === 0 || hasChanges) {
            return;
        }

        let interval: ReturnType<typeof setInterval> | null = null;

        const startPolling = () => {
            if (interval) return;
            // Poll every 5 seconds to check if ahead has become 0
            interval = setInterval(() => {
                // Only poll if window is visible
                if (document.visibilityState === 'visible') {
                    onRefresh();
                }
            }, 5000);
        };

        const stopPolling = () => {
            if (interval) {
                clearInterval(interval);
                interval = null;
            }
        };

        const handleVisibilityChange = () => {
            if (document.visibilityState === 'visible') {
                // Window became visible, do an immediate refresh then start polling
                onRefresh();
                startPolling();
            } else {
                stopPolling();
            }
        };

        // Start polling if window is visible
        if (document.visibilityState === 'visible') {
            startPolling();
        }

        document.addEventListener('visibilitychange', handleVisibilityChange);

        return () => {
            stopPolling();
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        };
    }, [prInfo, ahead, hasChanges, onRefresh]);

    const handleCreatePR = useCallback(() => {
        if (sendMessage) {
            setIsCreatingPR(true);
            sendMessage(
                'Please help me create commits and submit a PR using git and gh CLI. Follow conventional commit format (e.g., feat:, fix:, refactor:). Create multiple commits if the changes are logically separate. Use `gh pr create` to create the pull request.'
            );
        }
    }, [sendMessage]);

    const handleFixCI = useCallback(async () => {
        if (sendMessage && prInfo) {
            setIsFixingCI(true);
            setError(null);

            try {
                // Fetch CI logs and save to file
                const result = await workspaceApiClient.getCILogs(workspaceId);

                if (result.error) {
                    setError(result.error);
                    setIsFixingCI(false);
                    return;
                }

                // Send message with the file path attached
                sendMessage(
                    `The CI checks are failing for PR #${prInfo.number}. I've downloaded the failure logs to: ${result.filePath}

Please read this file to understand the CI failures, then make the necessary code changes to fix them. After fixing, commit and push the changes using git.`
                );
            } catch (err) {
                setError(err instanceof Error ? err.message : i18n.t('artifactsUi.failedGetCILogs'));
                setIsFixingCI(false);
            }
        }
    }, [sendMessage, prInfo, workspaceId]);

    const handleCommitAndPush = useCallback(() => {
        if (sendMessage) {
            setIsCommittingAndPushing(true);
            sendMessage(
                'Please help me commit the current changes and push to the remote branch using git. Follow conventional commit format (e.g., feat:, fix:, refactor:). Create multiple commits if the changes are logically separate.'
            );
        }
    }, [sendMessage]);

    const handlePush = useCallback(() => {
        if (sendMessage) {
            setIsCommittingAndPushing(true);
            sendMessage('Please push the current branch to the remote repository using git.');
        }
    }, [sendMessage]);

    // Track previous isGenerating state to detect when generation completes
    const wasGeneratingRef = useRef(false);
    // Track whether we just finished creating a PR (for retry logic)
    const [pendingPRDetection, setPendingPRDetection] = useState(false);
    const prDetectionRetryRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    // Reset loading states and refresh PR info when generation completes
    const isCreatePRLoading = isCreatingPR && isGenerating;
    const isCommitAndPushLoading = isCommittingAndPushing && isGenerating;
    useEffect(() => {
        // When generation completes after clicking Create PR, Fix CI, or Commit & Push, refresh
        if ((isCreatingPR || isFixingCI || isCommittingAndPushing) && wasGeneratingRef.current && !isGenerating) {
            const wasCreatingPR = isCreatingPR;
            setIsCreatingPR(false);
            setIsFixingCI(false);
            setIsCommittingAndPushing(false);
            // Refresh PR info and git status to show the updated status
            refreshPR();
            onRefresh();
            // If we were creating a PR, enable retry detection in case the first
            // refreshPR() call doesn't find the PR yet (race condition with
            // server-side PR detection in bash output)
            if (wasCreatingPR) {
                setPendingPRDetection(true);
            }
        }
        wasGeneratingRef.current = isGenerating;
    }, [isGenerating, isCreatingPR, isFixingCI, isCommittingAndPushing, refreshPR, onRefresh]);

    // Retry PR detection after creation — handles the case where the server-side
    // detectAndPersistPRFromOutput hasn't finished yet when refreshPR() first fires.
    // Retries up to 3 times with 2s intervals, then gives up.
    useEffect(() => {
        if (!pendingPRDetection) return;

        // PR was found, stop retrying
        if (prInfo) {
            setPendingPRDetection(false);
            return;
        }

        let retryCount = 0;
        const maxRetries = 3;

        const retry = () => {
            retryCount++;
            if (retryCount > maxRetries) {
                setPendingPRDetection(false);
                return;
            }
            prDetectionRetryRef.current = setTimeout(async () => {
                const result = await refreshPR();
                if (result) {
                    setPendingPRDetection(false);
                } else {
                    retry();
                }
            }, 2000);
        };

        retry();

        return () => {
            if (prDetectionRetryRef.current) {
                clearTimeout(prDetectionRetryRef.current);
                prDetectionRetryRef.current = null;
            }
        };
    }, [pendingPRDetection, prInfo, refreshPR]);

    const handleMerge = useCallback(async () => {
        if (!prInfo) return;
        setIsMerging(true);
        setError(null);

        try {
            const result = await workspaceApiClient.mergeWorkspacePR(workspaceId, { method: 'squash' });
            if (result.success) {
                // Show post-merge dialog
                setIsPostMergeDialogOpen(true);
                await refreshPR();
                // Invalidate sidebar's merged badge cache so it updates immediately
                globalMutate(key => Array.isArray(key) && key[0] === 'workspace-pr-merged-batch');
            } else {
                setError(result.error || i18n.t('artifactsUi.failedMergePR'));
            }
        } catch (err) {
            setError(err instanceof Error ? err.message : i18n.t('artifactsUi.failedMergePR'));
        } finally {
            setIsMerging(false);
        }
    }, [workspaceId, prInfo, refreshPR, globalMutate]);

    const handleUpdateFromMain = useCallback(async () => {
        setIsUpdating(true);
        setError(null);

        try {
            const result = await workspaceApiClient.startRebase(workspaceId);
            if (result.hasConflicts) {
                // Will show conflict resolution panel through parent
                onRefresh();
            } else {
                await refreshPR();
                onRefresh();
            }
        } catch (err) {
            setError(err instanceof Error ? err.message : i18n.t('artifactsUi.failedUpdateFromMain'));
        } finally {
            setIsUpdating(false);
        }
    }, [workspaceId, refreshPR, onRefresh]);

    const handlePostMergeComplete = useCallback(
        (action: WorktreeCleanupAction) => {
            if (action === 'delete' || action === 'archive') {
                // Workspace was deleted, trigger refresh at app level
                onRefresh();
            }
        },
        [onRefresh]
    );

    const openPRInBrowser = useCallback(() => {
        if (prInfo?.url) {
            window.systemFile?.openExternal(prInfo.url);
        }
    }, [prInfo?.url]);

    // Not authenticated
    if (!githubStatus.isAuthenticated) {
        return null;
    }

    if (isLoading) {
        return (
            <div className="border border-border rounded-lg p-3.5">
                <div className="flex items-center gap-2.5 text-sm text-muted-foreground">
                    <Loader2 className="size-4 animate-spin" />
                    {i18n.t('artifactsUi.loadingPRStatus')}
                </div>
            </div>
        );
    }

    // No PR yet
    if (!prInfo) {
        return (
            <div className="border border-border rounded-lg p-3.5">
                <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2.5">
                        <GitPullRequest className="size-4 text-muted-foreground/70" />
                        <span className="text-sm text-muted-foreground">{i18n.t('artifactsUi.noPullRequest')}</span>
                    </div>
                    <Button size="sm" className="h-8 text-xs font-medium" onClick={handleCreatePR} disabled={!sendMessage || isCreatePRLoading}>
                        {isCreatePRLoading && <Loader2 className="size-3.5 mr-1.5 animate-spin" />}
                        {i18n.t('artifactsUi.createPRShort')}
                    </Button>
                </div>
            </div>
        );
    }

    // PR exists
    const stateColor =
        prInfo.state === 'OPEN'
            ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400/80 border-emerald-500/20'
            : prInfo.state === 'MERGED'
              ? 'bg-violet-500/10 text-violet-600 dark:text-violet-400/80 border-violet-500/20'
              : 'bg-rose-500/10 text-rose-600 dark:text-rose-400/80 border-rose-500/20';

    const mergeableStatus =
        prInfo.mergeable === 'MERGEABLE'
            ? i18n.t('artifactsUi.canBeMerged')
            : prInfo.mergeable === 'CONFLICTING'
              ? i18n.t('artifactsUi.hasConflicts')
              : i18n.t('artifactsUi.unknownStatus');

    const mergeableColor =
        prInfo.mergeable === 'MERGEABLE'
            ? 'text-emerald-600 dark:text-emerald-400/80'
            : prInfo.mergeable === 'CONFLICTING'
              ? 'text-amber-600 dark:text-amber-400/80'
              : 'text-muted-foreground';

    return (
        <>
            <div className="border border-border rounded-lg overflow-hidden">
                {/* PR Header */}
                <div className="px-3.5 py-2.5 border-b border-border/50 bg-muted/20">
                    <div className="flex items-center gap-2">
                        <GitPullRequest className="size-4 shrink-0 text-muted-foreground" />
                        <span className="text-sm font-semibold text-foreground/90 shrink-0">#{prInfo.number}</span>
                        <span className="text-sm text-foreground/80 truncate">{prInfo.title}</span>
                        <Badge variant="outline" className={cn('text-[10px] font-medium px-1.5 py-0 shrink-0', stateColor)}>
                            {prInfo.state}
                        </Badge>
                        {prInfo.isDraft && (
                            <Badge variant="outline" className="text-[10px] font-medium px-1.5 py-0 text-muted-foreground border-muted-foreground/30 shrink-0">
                                {i18n.t('artifactsUi.draftBadge')}
                            </Badge>
                        )}
                        <Button
                            variant="ghost"
                            size="icon"
                            className="size-6 shrink-0 text-muted-foreground hover:text-foreground"
                            onClick={openPRInBrowser}
                            title={i18n.t('artifactsUi.openInBrowser')}
                        >
                            <ExternalLink className="size-3.5" />
                        </Button>
                    </div>
                </div>

                {/* PR Stats */}
                <div className="px-3.5 py-2.5 text-xs space-y-1.5">
                    <div className="flex items-center justify-between">
                        <span className="text-muted-foreground/80">{i18n.t('artifactsUi.changes')}</span>
                        <span className="font-medium">
                            <span className="text-emerald-600 dark:text-emerald-400/70">+{prInfo.additions}</span>
                            <span className="mx-1 text-muted-foreground/50">/</span>
                            <span className="text-rose-600 dark:text-rose-400/70">-{prInfo.deletions}</span>
                            <span className="text-muted-foreground/70 ml-1.5">({i18n.t('artifactsUi.filesCount', { n: prInfo.changedFiles })})</span>
                        </span>
                    </div>
                    <div className="flex items-center justify-between">
                        <span className="text-muted-foreground/80">{i18n.t('artifactsUi.statusLabel')}</span>
                        <span className={cn('font-medium', mergeableColor)}>
                            {prInfo.mergeable === 'CONFLICTING' && <AlertTriangle className="size-3 inline mr-1" />}
                            {prInfo.mergeable === 'MERGEABLE' && <Check className="size-3 inline mr-1" />}
                            {mergeableStatus}
                        </span>
                    </div>
                    {prInfo.checksStatus && (
                        <div className="flex items-center justify-between">
                            <span className="text-muted-foreground/80">{i18n.t('artifactsUi.checksLabel')}</span>
                            <div className="flex items-center gap-2">
                                <span
                                    className={cn(
                                        'font-medium',
                                        prInfo.checksStatus === 'SUCCESS'
                                            ? 'text-emerald-600 dark:text-emerald-400/80'
                                            : prInfo.checksStatus === 'FAILURE'
                                              ? 'text-rose-600 dark:text-rose-400/80'
                                              : 'text-amber-600 dark:text-amber-400/80'
                                    )}
                                >
                                    {prInfo.checksStatus}
                                </span>
                                {prInfo.checksStatus === 'FAILURE' && prInfo.state === 'OPEN' && (
                                    <button
                                        className="inline-flex items-center gap-1 text-rose-600 dark:text-rose-400/80 hover:text-rose-500 dark:hover:text-rose-300/80 transition-colors disabled:opacity-50"
                                        onClick={handleFixCI}
                                        disabled={!sendMessage || isFixingCI}
                                    >
                                        {isFixingCI ? <Loader2 className="size-3 animate-spin" /> : <Wrench className="size-3" />}
                                        <span className="text-[10px] font-medium">{i18n.t('artifactsUi.fix')}</span>
                                    </button>
                                )}
                            </div>
                        </div>
                    )}
                    {prInfo.reviewDecision && (
                        <div className="flex items-center justify-between">
                            <span className="text-muted-foreground/80">{i18n.t('artifactsUi.reviewLabel')}</span>
                            <span
                                className={cn(
                                    'font-medium',
                                    prInfo.reviewDecision === 'APPROVED'
                                        ? 'text-emerald-600 dark:text-emerald-400/80'
                                        : prInfo.reviewDecision === 'CHANGES_REQUESTED'
                                          ? 'text-rose-600 dark:text-rose-400/80'
                                          : 'text-amber-600 dark:text-amber-400/80'
                                )}
                            >
                                {prInfo.reviewDecision.replace('_', ' ')}
                            </span>
                        </div>
                    )}
                </div>

                {/* Error message */}
                {error && (
                    <div className="px-3.5 pb-2">
                        <p className="text-xs text-rose-600 dark:text-rose-400/80">{error}</p>
                    </div>
                )}

                {/* PR Actions */}
                {prInfo.state === 'OPEN' && (
                    <div className="px-3.5 py-2.5 border-t border-border/50 flex items-center gap-2">
                        {hasChanges ? (
                            <Button
                                size="sm"
                                className="h-8 flex-1 text-xs font-medium"
                                onClick={handleCommitAndPush}
                                disabled={!sendMessage || isCommitAndPushLoading}
                            >
                                {isCommitAndPushLoading ? (
                                    <Loader2 className="size-3.5 mr-1.5 animate-spin" />
                                ) : (
                                    <GitCommitHorizontal className="size-3.5 mr-1.5" />
                                )}
                                {i18n.t('artifactsUi.commitAndPush')}
                            </Button>
                        ) : ahead > 0 ? (
                            <Button size="sm" className="h-8 flex-1 text-xs font-medium" onClick={handlePush} disabled={!sendMessage || isCommitAndPushLoading}>
                                {isCommitAndPushLoading ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <ArrowUp className="size-3.5 mr-1.5" />}
                                {i18n.t('artifactsUi.push')}
                            </Button>
                        ) : (
                            <>
                                <Button
                                    size="sm"
                                    variant="outline"
                                    className="h-8 flex-1 text-xs font-medium"
                                    onClick={handleUpdateFromMain}
                                    disabled={isUpdating || isMerging}
                                >
                                    {isUpdating ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <RefreshCw className="size-3.5 mr-1.5" />}
                                    {i18n.t('common.update')}
                                </Button>
                                <Button
                                    size="sm"
                                    className="h-8 flex-1 text-xs font-medium"
                                    onClick={handleMerge}
                                    disabled={prInfo.mergeable !== 'MERGEABLE' || isMerging || isUpdating}
                                >
                                    {isMerging ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <GitMerge className="size-3.5 mr-1.5" />}
                                    {i18n.t('artifactsUi.merge')}
                                </Button>
                            </>
                        )}
                    </div>
                )}
            </div>

            {/* Post-merge dialog */}
            {prInfo && (
                <PostMergeDialog
                    open={isPostMergeDialogOpen}
                    onOpenChange={setIsPostMergeDialogOpen}
                    workspaceId={workspaceId}
                    branchName={branchName}
                    prNumber={prInfo.number}
                    onComplete={handlePostMergeComplete}
                />
            )}
        </>
    );
});
