import { memo, useCallback, useState, useRef, useEffect } from 'react';
import i18n from '@/lib/i18n';
import useSWR, { mutate } from 'swr';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { workspaceApiClient, Workspace } from '@/services/workspaceApiClient';
import { GitStatus } from '@/types/git';
import { GitHubStatus, RebaseStatus } from '@/types/github';
import { GitBranchSection } from './GitBranchSection';
import { GitCommitSection } from './GitCommitSection';
import { GitChangesSection } from './GitChangesSection';
import { GitHistorySection } from './GitHistorySection';
import { GitStashSection } from './GitStashSection';
import { GitCommitDetail } from './GitCommitDetail';
import { GitFileDiff } from './GitFileDiff';
import { GitPRSection } from './GitPRSection';
import { GitHubStatusWarning } from './GitHubStatusWarning';
import { ConflictResolutionPanel } from './ConflictResolutionPanel';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Button } from '@/components/ui/button';
import { GitBranch, RefreshCw, Loader2 } from 'lucide-react';

export const GitPanel = memo(function GitPanel() {
    const { workspaceId } = useArtifactWorkspaceContext();
    const [historyRefreshTrigger, setHistoryRefreshTrigger] = useState(0);
    const [selectedCommitHash, setSelectedCommitHash] = useState<string | null>(null);
    const [selectedFile, setSelectedFile] = useState<{ path: string; staged: boolean } | null>(null);
    const lastBranchRef = useRef<string | null>(null);

    // Fetch workspace info
    const { data: workspace } = useSWR<Workspace>(workspaceId ? ['workspace', workspaceId] : null, () => workspaceApiClient.getWorkspace(workspaceId!), {
        revalidateOnFocus: false,
    });

    // Fetch GitHub CLI status (only if workspace is a worktree)
    const { data: githubStatus } = useSWR<GitHubStatus>(workspace?.isWorktree ? ['github-status'] : null, () => workspaceApiClient.getGitHubStatus(), {
        revalidateOnFocus: false,
    });

    // Fetch rebase status (only if workspace is a worktree)
    const { data: rebaseStatus, mutate: refreshRebaseStatus } = useSWR<RebaseStatus>(
        workspace?.isWorktree && workspaceId ? ['rebase-status', workspaceId] : null,
        () => workspaceApiClient.getRebaseStatus(workspaceId!),
        { revalidateOnFocus: false }
    );

    // Fetch git status with auto-refresh
    const {
        data: gitStatus,
        error,
        isLoading,
        mutate: refreshStatus,
    } = useSWR<GitStatus>(workspaceId ? ['git-status', workspaceId] : null, () => workspaceApiClient.getGitStatus(workspaceId!), {
        revalidateOnFocus: false,
        dedupingInterval: 2_000,
        // The panel has an explicit refresh action and mutations refresh it
        // immediately. Five-second visible-only polling keeps it live without
        // continuously spawning git subprocesses in the background.
        refreshInterval: () => (document.visibilityState === 'visible' ? 5_000 : 0),
    });

    // Detect branch changes and trigger history refresh
    useEffect(() => {
        if (gitStatus?.branch && lastBranchRef.current !== null && lastBranchRef.current !== gitStatus.branch) {
            // Branch changed, refresh history
            setHistoryRefreshTrigger(prev => prev + 1);
        }
        lastBranchRef.current = gitStatus?.branch ?? null;
    }, [gitStatus?.branch]);

    const handleRefresh = useCallback(async () => {
        // For worktree workspaces, fetch from remote first to update ahead/behind info
        if (workspace?.isWorktree && workspaceId) {
            const freshStatus = await workspaceApiClient.getGitStatus(workspaceId, { fetch: true });
            // Update SWR cache with fresh data
            await mutate(['git-status', workspaceId], freshStatus, { revalidate: false });
        } else {
            await refreshStatus();
        }
        // Trigger history refresh (needed for branch switches, pull, etc.)
        setHistoryRefreshTrigger(prev => prev + 1);
    }, [refreshStatus, workspace?.isWorktree, workspaceId]);

    const handleCommitSuccess = useCallback(async () => {
        await refreshStatus();
        // Trigger history refresh
        setHistoryRefreshTrigger(prev => prev + 1);
    }, [refreshStatus]);

    const handleRebaseResolved = useCallback(async () => {
        await refreshRebaseStatus();
        await refreshStatus();
        setHistoryRefreshTrigger(prev => prev + 1);
    }, [refreshRebaseStatus, refreshStatus]);

    const handleRebaseAborted = useCallback(async () => {
        await refreshRebaseStatus();
        await refreshStatus();
    }, [refreshRebaseStatus, refreshStatus]);

    const handleSelectCommit = useCallback((hash: string) => {
        setSelectedCommitHash(hash);
    }, []);

    const handleCloseCommitDetail = useCallback(() => {
        setSelectedCommitHash(null);
    }, []);

    const handleSelectFile = useCallback((path: string, staged: boolean) => {
        setSelectedFile({ path, staged });
    }, []);

    const handleCloseFileDiff = useCallback(() => {
        setSelectedFile(null);
    }, []);

    // Initialize git repo
    const handleInitRepo = useCallback(async () => {
        if (!workspaceId) return;
        try {
            await workspaceApiClient.initGitRepo(workspaceId);
            await refreshStatus();
        } catch (err) {
            console.error('Failed to initialize git repo:', err);
        }
    }, [workspaceId, refreshStatus]);

    if (!workspaceId) {
        return <div className="h-full flex items-center justify-center text-muted-foreground text-sm p-4">{i18n.t('artifactsUi.noWorkspaceSelected')}</div>;
    }

    if (isLoading) {
        return (
            <div className="h-full flex items-center justify-center text-muted-foreground text-sm">
                <Loader2 className="size-4 animate-spin mr-2" />
                {i18n.t('artifactsUi.loadingGitStatus')}
            </div>
        );
    }

    if (error) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground text-sm p-4 gap-2">
                <p>{i18n.t('artifactsUi.failedLoadGitStatus')}</p>
                <Button variant="outline" size="sm" onClick={handleRefresh}>
                    <RefreshCw className="size-3.5 mr-1.5" />
                    {i18n.t('artifactsUi.retry')}
                </Button>
            </div>
        );
    }

    // Not a git repo
    if (gitStatus && !gitStatus.isGitRepo) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground text-sm p-4 gap-3">
                <GitBranch className="size-8 opacity-50" />
                <p>{i18n.t('artifactsUi.notGitRepo')}</p>
                <Button variant="outline" size="sm" onClick={handleInitRepo}>
                    {i18n.t('artifactsUi.initializeRepository')}
                </Button>
            </div>
        );
    }

    // Show file diff view
    if (selectedFile && workspaceId) {
        return <GitFileDiff workspaceId={workspaceId} filePath={selectedFile.path} staged={selectedFile.staged} onClose={handleCloseFileDiff} />;
    }

    // Show commit detail view
    if (selectedCommitHash && workspaceId) {
        return <GitCommitDetail workspaceId={workspaceId} hash={selectedCommitHash} onClose={handleCloseCommitDetail} />;
    }

    // Show conflict resolution panel if rebase is in progress with conflicts
    if (rebaseStatus?.inProgress && workspaceId) {
        return <ConflictResolutionPanel workspaceId={workspaceId} onResolved={handleRebaseResolved} onAbort={handleRebaseAborted} />;
    }

    return (
        <div className="h-full flex flex-col min-w-0 overflow-hidden">
            {/* Branch and remote controls header */}
            <GitBranchSection
                workspaceId={workspaceId}
                branch={gitStatus?.branch ?? null}
                upstream={gitStatus?.upstream ?? null}
                ahead={gitStatus?.ahead ?? 0}
                behind={gitStatus?.behind ?? 0}
                onRefresh={handleRefresh}
            />

            {/* GitHub CLI warning for worktree workspaces */}
            {workspace?.isWorktree && githubStatus && <GitHubStatusWarning status={githubStatus} />}

            {/* Scrollable content area */}
            <OverflowContainer className="flex-1 min-h-0">
                <div className="p-3 space-y-4">
                    {/* PR section for worktree workspaces */}
                    {workspace?.isWorktree && workspace.worktreeBranch && githubStatus?.isAuthenticated && (
                        <GitPRSection
                            workspaceId={workspaceId}
                            branchName={workspace.worktreeBranch}
                            githubStatus={githubStatus}
                            hasChanges={(gitStatus?.staged.length ?? 0) > 0 || (gitStatus?.unstaged.length ?? 0) > 0}
                            ahead={gitStatus?.ahead ?? 0}
                            onRefresh={handleRefresh}
                        />
                    )}

                    {/* Commit section - hide when workspace can create PR (worktree with GitHub auth) */}
                    {!(workspace?.isWorktree && githubStatus?.isAuthenticated) && (
                        <GitCommitSection workspaceId={workspaceId} hasStaged={(gitStatus?.staged.length ?? 0) > 0} onCommit={handleCommitSuccess} />
                    )}

                    {/* Changes section */}
                    <GitChangesSection
                        workspaceId={workspaceId}
                        staged={gitStatus?.staged ?? []}
                        unstaged={gitStatus?.unstaged ?? []}
                        conflicted={gitStatus?.conflicted ?? []}
                        onRefresh={handleRefresh}
                        onSelectFile={handleSelectFile}
                    />

                    {/* Stash section */}
                    <GitStashSection workspaceId={workspaceId} onRefresh={handleRefresh} />

                    {/* History section */}
                    <GitHistorySection
                        workspaceId={workspaceId}
                        refreshTrigger={historyRefreshTrigger}
                        selectedCommitHash={selectedCommitHash}
                        onSelectCommit={handleSelectCommit}
                    />
                </div>
            </OverflowContainer>
        </div>
    );
});
