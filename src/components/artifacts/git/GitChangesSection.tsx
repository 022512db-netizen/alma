import { memo, useCallback, useState } from 'react';
import i18n from '@/lib/i18n';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { GitFileChange } from '@/types/git';
import { GitFileItem } from './GitFileItem';
import { Checkbox } from '@/components/ui/checkbox';
import { ChevronDown, ChevronRight, Loader2, AlertTriangle } from 'lucide-react';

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
    // When provided, a master "select all" checkbox is shown in the header.
    // allSelected reflects whether every file in the section is already selected
    // (staged); toggling it stages/unstages the whole section at once.
    allSelected?: boolean;
    onToggleAll?: (checked: boolean) => void;
    isLoading?: boolean;
}

const CollapsibleSection = memo(function CollapsibleSection({
    title,
    count,
    children,
    defaultOpen = true,
    allSelected,
    onToggleAll,
    isLoading,
}: CollapsibleSectionProps) {
    const [isOpen, setIsOpen] = useState(defaultOpen);

    if (count === 0) return null;

    return (
        <div className="space-y-1 min-w-0">
            <div className="flex min-w-0 items-center gap-2">
                <button
                    type="button"
                    aria-expanded={isOpen}
                    className="flex min-w-0 flex-1 items-center gap-1 text-xs font-medium hover:text-foreground text-muted-foreground"
                    onClick={() => setIsOpen(!isOpen)}
                >
                    {isOpen ? <ChevronDown className="size-3.5 shrink-0" /> : <ChevronRight className="size-3.5 shrink-0" />}
                    <span className="truncate">{title}</span>
                    <span className="shrink-0 text-muted-foreground">({count})</span>
                </button>
                {onToggleAll &&
                    (isLoading ? (
                        <Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" />
                    ) : (
                        <Checkbox
                            checked={allSelected}
                            onCheckedChange={checked => onToggleAll(checked === true)}
                            className="size-3.5 shrink-0"
                            title={allSelected ? i18n.t('artifactsUi.unselectAll') : i18n.t('artifactsUi.selectAll')}
                            aria-label={allSelected ? i18n.t('artifactsUi.unselectAllFiles', { n: count }) : i18n.t('artifactsUi.selectAllFiles', { n: count })}
                        />
                    ))}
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
        return <div className="text-center py-4 text-sm text-muted-foreground">{i18n.t('artifactsUi.noUncommitted')}</div>;
    }

    return (
        <div className="space-y-3 min-w-0">
            {/* Conflicted files */}
            <CollapsibleSection title={i18n.t('artifactsUi.conflicts')} count={conflicted.length} variant="conflicted" defaultOpen={true}>
                {conflicted.map(file => (
                    <div key={file.path} className="flex items-center gap-2 py-1 px-2 rounded-sm bg-orange-500/10">
                        <AlertTriangle className="size-3.5 text-orange-500" />
                        <span className="text-sm truncate">{file.path}</span>
                    </div>
                ))}
            </CollapsibleSection>

            {/* Staged changes */}
            <CollapsibleSection
                title={i18n.t('artifactsUi.stagedChanges')}
                count={staged.length}
                variant="staged"
                allSelected={true}
                onToggleAll={checked => {
                    if (!checked) handleUnstageAll();
                }}
                isLoading={isUnstaging}
                defaultOpen={true}
            >
                {staged.map(file => (
                    <GitFileItem key={file.path} file={file} onUnstage={handleUnstage} onClick={onSelectFile} isLoading={loadingPaths.has(file.path)} />
                ))}
            </CollapsibleSection>

            {/* Unstaged changes */}
            <CollapsibleSection
                title={i18n.t('artifactsUi.changes')}
                count={unstaged.length}
                variant="unstaged"
                allSelected={false}
                onToggleAll={checked => {
                    if (checked) handleStageAll();
                }}
                isLoading={isStaging}
                defaultOpen={true}
            >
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
