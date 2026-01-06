import { memo, useCallback, useState } from 'react';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { GitFileChange } from '@/types/git';
import { GitFileItem } from './GitFileItem';
import { Button } from '@/components/ui/button';
import { ChevronDown, ChevronRight, Plus, Minus, Loader2, AlertTriangle } from 'lucide-react';

interface GitChangesSectionProps {
    workspaceId: string;
    staged: GitFileChange[];
    unstaged: GitFileChange[];
    conflicted: GitFileChange[];
    onRefresh: () => void;
    onSelectFile?: (path: string, staged: boolean) => void;
}

interface CollapsibleSectionProps {
    title: string;
    count: number;
    children: React.ReactNode;
    defaultOpen?: boolean;
    variant?: 'staged' | 'unstaged' | 'conflicted';
    onStageAll?: () => void;
    onUnstageAll?: () => void;
    isLoading?: boolean;
}

const CollapsibleSection = memo(function CollapsibleSection({
    title,
    count,
    children,
    defaultOpen = true,
    variant,
    onStageAll,
    onUnstageAll,
    isLoading,
}: CollapsibleSectionProps) {
    const [isOpen, setIsOpen] = useState(defaultOpen);

    if (count === 0) return null;

    return (
        <div className="space-y-1 min-w-0">
            <div className="flex items-center gap-1">
                <button className="flex items-center gap-1 text-xs font-medium hover:text-foreground text-muted-foreground" onClick={() => setIsOpen(!isOpen)}>
                    {isOpen ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                    <span>{title}</span>
                    <span className="text-muted-foreground">({count})</span>
                </button>

                <div className="flex-1" />

                {variant === 'unstaged' && onStageAll && (
                    <Button variant="ghost" size="sm" className="h-5 px-1.5 text-xs" onClick={onStageAll} disabled={isLoading} title="Stage all">
                        {isLoading ? <Loader2 className="size-3 animate-spin" /> : <Plus className="size-3" />}
                    </Button>
                )}

                {variant === 'staged' && onUnstageAll && (
                    <Button variant="ghost" size="sm" className="h-5 px-1.5 text-xs" onClick={onUnstageAll} disabled={isLoading} title="Unstage all">
                        {isLoading ? <Loader2 className="size-3 animate-spin" /> : <Minus className="size-3" />}
                    </Button>
                )}
            </div>

            {isOpen && <div className="ml-1 min-w-0">{children}</div>}
        </div>
    );
});

export const GitChangesSection = memo(function GitChangesSection({
    workspaceId,
    staged,
    unstaged,
    conflicted,
    onRefresh,
    onSelectFile,
}: GitChangesSectionProps) {
    const [isStaging, setIsStaging] = useState(false);
    const [isUnstaging, setIsUnstaging] = useState(false);
    const [loadingPaths, setLoadingPaths] = useState<Set<string>>(new Set());

    const handleStage = useCallback(
        async (path: string) => {
            setLoadingPaths(prev => new Set(prev).add(path));
            try {
                await workspaceApiClient.stageFiles(workspaceId, [path]);
                onRefresh();
            } catch (err) {
                console.error('Failed to stage file:', err);
            } finally {
                setLoadingPaths(prev => {
                    const next = new Set(prev);
                    next.delete(path);
                    return next;
                });
            }
        },
        [workspaceId, onRefresh]
    );

    const handleUnstage = useCallback(
        async (path: string) => {
            setLoadingPaths(prev => new Set(prev).add(path));
            try {
                await workspaceApiClient.unstageFiles(workspaceId, [path]);
                onRefresh();
            } catch (err) {
                console.error('Failed to unstage file:', err);
            } finally {
                setLoadingPaths(prev => {
                    const next = new Set(prev);
                    next.delete(path);
                    return next;
                });
            }
        },
        [workspaceId, onRefresh]
    );

    const handleStageAll = useCallback(async () => {
        setIsStaging(true);
        try {
            await workspaceApiClient.stageAllFiles(workspaceId);
            await onRefresh();
        } catch (err) {
            console.error('Failed to stage all files:', err);
        } finally {
            setIsStaging(false);
        }
    }, [workspaceId, onRefresh]);

    const handleUnstageAll = useCallback(async () => {
        setIsUnstaging(true);
        try {
            await workspaceApiClient.unstageAllFiles(workspaceId);
            await onRefresh();
        } catch (err) {
            console.error('Failed to unstage all files:', err);
        } finally {
            setIsUnstaging(false);
        }
    }, [workspaceId, onRefresh]);

    const handleDiscard = useCallback(
        async (path: string) => {
            try {
                await workspaceApiClient.discardChanges(workspaceId, [path]);
                onRefresh();
            } catch (err) {
                console.error('Failed to discard changes:', err);
            }
        },
        [workspaceId, onRefresh]
    );

    const totalChanges = staged.length + unstaged.length + conflicted.length;

    if (totalChanges === 0) {
        return <div className="text-center py-4 text-sm text-muted-foreground">No uncommitted changes</div>;
    }

    return (
        <div className="space-y-3 min-w-0">
            {/* Conflicted files */}
            <CollapsibleSection title="Conflicts" count={conflicted.length} variant="conflicted" defaultOpen={true}>
                {conflicted.map(file => (
                    <div key={file.path} className="flex items-center gap-2 py-1 px-2 rounded-sm bg-orange-500/10">
                        <AlertTriangle className="size-3.5 text-orange-500" />
                        <span className="text-sm truncate">{file.path}</span>
                    </div>
                ))}
            </CollapsibleSection>

            {/* Staged changes */}
            <CollapsibleSection
                title="Staged Changes"
                count={staged.length}
                variant="staged"
                onUnstageAll={handleUnstageAll}
                isLoading={isUnstaging}
                defaultOpen={true}
            >
                {staged.map(file => (
                    <GitFileItem key={file.path} file={file} onUnstage={handleUnstage} onClick={onSelectFile} isLoading={loadingPaths.has(file.path)} />
                ))}
            </CollapsibleSection>

            {/* Unstaged changes */}
            <CollapsibleSection title="Changes" count={unstaged.length} variant="unstaged" onStageAll={handleStageAll} isLoading={isStaging} defaultOpen={true}>
                {unstaged.map(file => (
                    <GitFileItem
                        key={file.path}
                        file={file}
                        onStage={handleStage}
                        onDiscard={file.status !== 'untracked' ? handleDiscard : undefined}
                        onClick={onSelectFile}
                        isLoading={loadingPaths.has(file.path)}
                    />
                ))}
            </CollapsibleSection>
        </div>
    );
});
