import { memo, useCallback, useState } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { GitBranch } from '@/types/git';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Input } from '@/components/ui/input';
import { GitBranch as GitBranchIcon, ChevronDown, RefreshCw, ArrowUp, ArrowDown, Plus, Check, Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import { OverflowContainer } from '@/components/ui/overflow-container';

interface GitBranchSectionProps {
    workspaceId: string;
    branch: string | null;
    upstream: string | null;
    ahead: number;
    behind: number;
    onRefresh: () => void;
}

export const GitBranchSection = memo(function GitBranchSection({ workspaceId, branch, upstream, ahead, behind, onRefresh }: GitBranchSectionProps) {
    const [isOpen, setIsOpen] = useState(false);
    const [isCreating, setIsCreating] = useState(false);
    const [newBranchName, setNewBranchName] = useState('');
    const [isPushing, setIsPushing] = useState(false);
    const [isPulling, setIsPulling] = useState(false);
    const [isFetching, setIsFetching] = useState(false);
    const [isCheckingOut, setIsCheckingOut] = useState<string | null>(null);

    // Fetch branches when popover opens
    const { data: branchesData, mutate: refreshBranches } = useSWR<{ branches: GitBranch[] }>(
        isOpen && workspaceId ? ['git-branches', workspaceId] : null,
        () => workspaceApiClient.getGitBranches(workspaceId),
        { revalidateOnFocus: false }
    );

    const localBranches = branchesData?.branches.filter(b => !b.remote) ?? [];
    const remoteBranches = branchesData?.branches.filter(b => b.remote) ?? [];

    const handleCheckout = useCallback(
        async (branchName: string) => {
            setIsCheckingOut(branchName);
            try {
                await workspaceApiClient.checkoutBranch(workspaceId, branchName);
                setIsOpen(false);
                onRefresh();
            } catch (err) {
                console.error('Failed to checkout branch:', err);
            } finally {
                setIsCheckingOut(null);
            }
        },
        [workspaceId, onRefresh]
    );

    const handleCreateBranch = useCallback(async () => {
        if (!newBranchName.trim()) return;
        setIsCreating(true);
        try {
            await workspaceApiClient.createBranch(workspaceId, newBranchName.trim(), true);
            setNewBranchName('');
            setIsOpen(false);
            onRefresh();
        } catch (err) {
            console.error('Failed to create branch:', err);
        } finally {
            setIsCreating(false);
        }
    }, [workspaceId, newBranchName, onRefresh]);

    const handlePush = useCallback(async () => {
        setIsPushing(true);
        try {
            await workspaceApiClient.gitPush(workspaceId, undefined, undefined, !upstream);
            onRefresh();
        } catch (err) {
            console.error('Failed to push:', err);
        } finally {
            setIsPushing(false);
        }
    }, [workspaceId, upstream, onRefresh]);

    const handlePull = useCallback(async () => {
        setIsPulling(true);
        try {
            await workspaceApiClient.gitPull(workspaceId);
            onRefresh();
        } catch (err) {
            console.error('Failed to pull:', err);
        } finally {
            setIsPulling(false);
        }
    }, [workspaceId, onRefresh]);

    const handleFetch = useCallback(async () => {
        setIsFetching(true);
        try {
            await workspaceApiClient.gitFetch(workspaceId, undefined, true);
            onRefresh();
            refreshBranches();
        } catch (err) {
            console.error('Failed to fetch:', err);
        } finally {
            setIsFetching(false);
        }
    }, [workspaceId, onRefresh, refreshBranches]);

    return (
        <div className="flex items-center gap-1.5 px-3 py-2 border-b border-border bg-muted/30">
            {/* Branch selector */}
            <Popover open={isOpen} onOpenChange={setIsOpen}>
                <PopoverTrigger asChild>
                    <Button variant="ghost" size="sm" className="h-7 px-2 gap-1.5 font-normal">
                        <GitBranchIcon className="size-3.5" />
                        <span className="max-w-[120px] truncate">{branch ?? i18n.t('artifactsUi.noBranch')}</span>
                        <ChevronDown className="size-3" />
                    </Button>
                </PopoverTrigger>
                <PopoverContent className="w-64 p-0" align="start">
                    <div className="p-2 border-b border-border">
                        <div className="flex gap-1.5">
                            <Input
                                placeholder={i18n.t('artifactsUi.newBranchPlaceholder')}
                                value={newBranchName}
                                onChange={e => setNewBranchName(e.target.value)}
                                className="h-7 text-xs"
                                onKeyDown={e => {
                                    if (e.key === 'Enter') {
                                        handleCreateBranch();
                                    }
                                }}
                            />
                            <Button size="sm" variant="ghost" className="h-7 px-2" onClick={handleCreateBranch} disabled={!newBranchName.trim() || isCreating}>
                                {isCreating ? <Loader2 className="size-3.5 animate-spin" /> : <Plus className="size-3.5" />}
                            </Button>
                        </div>
                    </div>
                    <OverflowContainer className="max-h-[300px]">
                        {localBranches.length > 0 && (
                            <div className="p-1">
                                <div className="px-2 py-1 text-xs font-medium text-muted-foreground">{i18n.t('artifactsUi.local')}</div>
                                {localBranches.map(b => (
                                    <button
                                        key={b.name}
                                        className={cn(
                                            'w-full flex items-center gap-2 px-2 py-1.5 text-sm rounded-sm mb-0.5 last:mb-0',
                                            'hover:bg-muted focus:bg-muted focus:outline-none',
                                            b.current && 'bg-muted'
                                        )}
                                        onClick={() => !b.current && handleCheckout(b.name)}
                                        disabled={b.current || isCheckingOut !== null}
                                    >
                                        {b.current ? (
                                            <Check className="size-3.5 text-primary" />
                                        ) : isCheckingOut === b.name ? (
                                            <Loader2 className="size-3.5 animate-spin" />
                                        ) : (
                                            <div className="size-3.5" />
                                        )}
                                        <span className="truncate">{b.name}</span>
                                    </button>
                                ))}
                            </div>
                        )}
                        {remoteBranches.length > 0 && (
                            <div className="p-1 border-t border-border">
                                <div className="px-2 py-1 text-xs font-medium text-muted-foreground">{i18n.t('artifactsUi.remote')}</div>
                                {remoteBranches.map(b => (
                                    <button
                                        key={b.name}
                                        className={cn(
                                            'w-full flex items-center gap-2 px-2 py-1.5 text-sm rounded-sm mb-0.5 last:mb-0',
                                            'hover:bg-muted focus:bg-muted focus:outline-none text-muted-foreground'
                                        )}
                                        onClick={() => handleCheckout(b.name)}
                                        disabled={isCheckingOut !== null}
                                    >
                                        {isCheckingOut === b.name ? <Loader2 className="size-3.5 animate-spin" /> : <div className="size-3.5" />}
                                        <span className="truncate">{b.name}</span>
                                    </button>
                                ))}
                            </div>
                        )}
                    </OverflowContainer>
                </PopoverContent>
            </Popover>

            {/* Ahead/behind indicators */}
            {upstream && (ahead > 0 || behind > 0) && (
                <div className="flex items-center gap-1 text-xs text-muted-foreground">
                    {ahead > 0 && (
                        <span className="flex items-center gap-0.5">
                            <ArrowUp className="size-3" />
                            {ahead}
                        </span>
                    )}
                    {behind > 0 && (
                        <span className="flex items-center gap-0.5">
                            <ArrowDown className="size-3" />
                            {behind}
                        </span>
                    )}
                </div>
            )}

            <div className="flex-1" />

            {/* Remote actions */}
            <div className="flex items-center gap-0.5">
                <Button variant="ghost" size="icon" className="size-6" onClick={handleFetch} disabled={isFetching} title={i18n.t('artifactsUi.fetch')}>
                    {isFetching ? <Loader2 className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
                </Button>
                <Button
                    variant="ghost"
                    size="icon"
                    className="size-6"
                    onClick={handlePull}
                    disabled={isPulling || !upstream}
                    title={upstream ? i18n.t('artifactsUi.pull') : i18n.t('artifactsUi.noUpstream')}
                >
                    {isPulling ? <Loader2 className="size-3.5 animate-spin" /> : <ArrowDown className="size-3.5" />}
                </Button>
                <Button
                    variant="ghost"
                    size="icon"
                    className="size-6"
                    onClick={handlePush}
                    disabled={isPushing}
                    title={upstream ? i18n.t('artifactsUi.push') : i18n.t('artifactsUi.pushSetUpstream')}
                >
                    {isPushing ? <Loader2 className="size-3.5 animate-spin" /> : <ArrowUp className="size-3.5" />}
                </Button>
            </div>
        </div>
    );
});
