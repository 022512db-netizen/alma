import { memo, useState, useCallback } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { Loader2, Wand2, Check, X, AlertTriangle, ChevronDown, ChevronRight } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Progress } from '@/components/ui/progress';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { cn } from '@/lib/utils';
import type { ConflictedFile, ConflictResolutionResult } from '@/types/github';

interface ConflictResolutionPanelProps {
    workspaceId: string;
    onResolved: () => void;
    onAbort: () => void;
}

export const ConflictResolutionPanel = memo(function ConflictResolutionPanel({ workspaceId, onResolved, onAbort }: ConflictResolutionPanelProps) {
    const [isResolvingAll, setIsResolvingAll] = useState(false);
    const [resolvingFile, setResolvingFile] = useState<string | null>(null);
    const [resolvedFiles, setResolvedFiles] = useState<Map<string, ConflictResolutionResult>>(new Map());
    const [progress, setProgress] = useState<{ current: number; total: number } | null>(null);
    const [isContinuing, setIsContinuing] = useState(false);
    const [isAborting, setIsAborting] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const {
        data: conflictsData,
        isLoading,
        mutate: refreshConflicts,
    } = useSWR<{ files: ConflictedFile[] }>(workspaceId ? ['git-conflicts', workspaceId] : null, () => workspaceApiClient.getConflictedFiles(workspaceId));

    const conflicts = conflictsData?.files ?? [];
    const allResolved = conflicts.length > 0 && conflicts.every(f => resolvedFiles.has(f.path));

    const handleResolveOne = useCallback(
        async (file: ConflictedFile) => {
            setResolvingFile(file.path);
            setError(null);

            try {
                const result = await workspaceApiClient.resolveConflictWithAI(workspaceId, file.path);
                setResolvedFiles(prev => new Map(prev).set(file.path, result));
            } catch (err) {
                setError(`Failed to resolve ${file.path}: ${err instanceof Error ? err.message : 'Unknown error'}`);
            } finally {
                setResolvingFile(null);
            }
        },
        [workspaceId]
    );

    const handleResolveAll = useCallback(async () => {
        setIsResolvingAll(true);
        setError(null);
        setProgress({ current: 0, total: conflicts.length });

        try {
            const result = await workspaceApiClient.resolveAllConflictsWithAI(workspaceId);
            const newResolved = new Map(resolvedFiles);
            for (const r of result.results) {
                newResolved.set(r.filePath, r);
            }
            setResolvedFiles(newResolved);
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Failed to resolve conflicts');
        } finally {
            setIsResolvingAll(false);
            setProgress(null);
        }
    }, [workspaceId, conflicts.length, resolvedFiles]);

    const handleContinue = useCallback(async () => {
        setIsContinuing(true);
        setError(null);

        try {
            const result = await workspaceApiClient.continueRebase(workspaceId);
            if (result.hasConflicts) {
                // More conflicts, refresh the list
                await refreshConflicts();
                setResolvedFiles(new Map());
            } else {
                // Rebase complete
                onResolved();
            }
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Failed to continue rebase');
        } finally {
            setIsContinuing(false);
        }
    }, [workspaceId, refreshConflicts, onResolved]);

    const handleAbort = useCallback(async () => {
        setIsAborting(true);
        setError(null);

        try {
            await workspaceApiClient.abortRebase(workspaceId);
            onAbort();
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Failed to abort rebase');
        } finally {
            setIsAborting(false);
        }
    }, [workspaceId, onAbort]);

    if (isLoading) {
        return (
            <div className="h-full flex items-center justify-center text-muted-foreground text-sm">
                <Loader2 className="size-4 animate-spin mr-2" />
                {i18n.t('artifactsUi.loadingConflicts')}
            </div>
        );
    }

    if (conflicts.length === 0) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground text-sm gap-3 p-4">
                <Check className="size-8 text-green-500" />
                <p>{i18n.t('artifactsUi.noConflicts')}</p>
                <Button onClick={onResolved}>{i18n.t('common.continue')}</Button>
            </div>
        );
    }

    return (
        <div className="h-full flex flex-col">
            {/* Header */}
            <div className="px-3 py-2 border-b border-border bg-muted/30">
                <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                        <AlertTriangle className="size-4 text-yellow-500" />
                        <span className="text-sm font-medium">{i18n.t('artifactsUi.conflictsCount', { n: conflicts.length })}</span>
                    </div>
                    <Button
                        size="sm"
                        variant="default"
                        className="h-7"
                        onClick={handleResolveAll}
                        disabled={isResolvingAll || resolvingFile !== null || allResolved}
                    >
                        {isResolvingAll ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <Wand2 className="size-3.5 mr-1.5" />}
                        {i18n.t('artifactsUi.resolveAllWithAI')}
                    </Button>
                </div>
                {progress && (
                    <div className="mt-2">
                        <Progress value={(progress.current / progress.total) * 100} className="h-1" />
                        <p className="text-xs text-muted-foreground mt-1">
                            {i18n.t('artifactsUi.resolvingProgress', { current: progress.current, total: progress.total })}
                        </p>
                    </div>
                )}
            </div>

            {/* Conflicts list */}
            <OverflowContainer className="flex-1 min-h-0">
                <div className="p-3 space-y-2">
                    {conflicts.map(file => {
                        const resolution = resolvedFiles.get(file.path);
                        const isResolving = resolvingFile === file.path;

                        return (
                            <ConflictFileItem
                                key={file.path}
                                file={file}
                                resolution={resolution}
                                isResolving={isResolving}
                                onResolve={() => handleResolveOne(file)}
                            />
                        );
                    })}
                </div>
            </OverflowContainer>

            {/* Error message */}
            {error && (
                <div className="px-3 py-2 bg-destructive/10 border-t border-destructive/20">
                    <p className="text-xs text-destructive">{error}</p>
                </div>
            )}

            {/* Footer actions */}
            <div className="px-3 py-2 border-t border-border flex items-center justify-between gap-2">
                <Button variant="outline" size="sm" onClick={handleAbort} disabled={isContinuing || isAborting}>
                    {isAborting ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <X className="size-3.5 mr-1.5" />}
                    {i18n.t('artifactsUi.abortRebase')}
                </Button>
                <Button size="sm" onClick={handleContinue} disabled={!allResolved || isContinuing || isAborting}>
                    {isContinuing ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <Check className="size-3.5 mr-1.5" />}
                    {i18n.t('artifactsUi.continueRebase')}
                </Button>
            </div>
        </div>
    );
});

interface ConflictFileItemProps {
    file: ConflictedFile;
    resolution: ConflictResolutionResult | undefined;
    isResolving: boolean;
    onResolve: () => void;
}

const ConflictFileItem = memo(function ConflictFileItem({ file, resolution, isResolving, onResolve }: ConflictFileItemProps) {
    const [isOpen, setIsOpen] = useState(false);

    const confidenceColor = resolution?.confidence === 'high' ? 'text-green-500' : resolution?.confidence === 'medium' ? 'text-yellow-500' : 'text-red-500';

    return (
        <Collapsible open={isOpen} onOpenChange={setIsOpen}>
            <div className={cn('rounded-md border', resolution ? 'border-green-500/30 bg-green-500/5' : 'border-border bg-muted/30')}>
                <CollapsibleTrigger asChild>
                    <button className="w-full flex items-center gap-2 px-3 py-2 text-sm hover:bg-muted/50">
                        {isOpen ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                        <span className="flex-1 text-left truncate font-mono text-xs">{file.path}</span>
                        {resolution ? (
                            <span className={cn('text-xs', confidenceColor)}>
                                <Check className="size-3.5 inline mr-1" />
                                {resolution.confidence}
                            </span>
                        ) : (
                            <Button
                                size="sm"
                                variant="ghost"
                                className="h-6 px-2 text-xs"
                                onClick={e => {
                                    e.stopPropagation();
                                    onResolve();
                                }}
                                disabled={isResolving}
                            >
                                {isResolving ? <Loader2 className="size-3 animate-spin" /> : <Wand2 className="size-3" />}
                            </Button>
                        )}
                    </button>
                </CollapsibleTrigger>
                <CollapsibleContent>
                    <div className="px-3 pb-3 space-y-2">
                        {resolution ? (
                            <div className="text-xs">
                                <p className="text-muted-foreground mb-1">{i18n.t('artifactsUi.resolutionLabel')}</p>
                                <p className="text-foreground">{resolution.explanation}</p>
                            </div>
                        ) : (
                            <div className="text-xs text-muted-foreground">
                                <p>{i18n.t('artifactsUi.clickWandToResolve')}</p>
                            </div>
                        )}
                    </div>
                </CollapsibleContent>
            </div>
        </Collapsible>
    );
});
