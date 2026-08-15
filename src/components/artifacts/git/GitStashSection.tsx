import { memo, useState, useCallback } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { GitStash } from '@/types/git';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ChevronDown, ChevronRight, Loader2, Archive, ArchiveRestore, Trash2, Plus } from 'lucide-react';
import { formatDistanceToNow } from 'date-fns';

interface GitStashSectionProps {
    workspaceId: string;
    onRefresh: () => void;
}

export const GitStashSection = memo(function GitStashSection({ workspaceId, onRefresh }: GitStashSectionProps) {
    const [isOpen, setIsOpen] = useState(false);
    const [isStashing, setIsStashing] = useState(false);
    const [stashMessage, setStashMessage] = useState('');
    const [isPopoverOpen, setIsPopoverOpen] = useState(false);
    const [loadingIndex, setLoadingIndex] = useState<number | null>(null);

    const {
        data,
        isLoading,
        mutate: refreshStashes,
    } = useSWR<{ stashes: GitStash[] }>(workspaceId && isOpen ? ['git-stashes', workspaceId] : null, () => workspaceApiClient.getGitStashes(workspaceId), {
        revalidateOnFocus: false,
    });

    const stashes = data?.stashes ?? [];

    const handleStashPush = useCallback(async () => {
        setIsStashing(true);
        try {
            await workspaceApiClient.gitStashPush(workspaceId, stashMessage || undefined);
            setStashMessage('');
            setIsPopoverOpen(false);
            refreshStashes();
            onRefresh();
        } catch (err) {
            console.error('Failed to stash:', err);
        } finally {
            setIsStashing(false);
        }
    }, [workspaceId, stashMessage, refreshStashes, onRefresh]);

    const handleStashPop = useCallback(
        async (index: number) => {
            setLoadingIndex(index);
            try {
                await workspaceApiClient.gitStashPop(workspaceId, index);
                refreshStashes();
                onRefresh();
            } catch (err) {
                console.error('Failed to pop stash:', err);
            } finally {
                setLoadingIndex(null);
            }
        },
        [workspaceId, refreshStashes, onRefresh]
    );

    const handleStashDrop = useCallback(
        async (index: number) => {
            setLoadingIndex(index);
            try {
                await workspaceApiClient.gitStashDrop(workspaceId, index);
                refreshStashes();
            } catch (err) {
                console.error('Failed to drop stash:', err);
            } finally {
                setLoadingIndex(null);
            }
        },
        [workspaceId, refreshStashes]
    );

    return (
        <div className="space-y-1 min-w-0">
            <div className="flex items-center gap-1">
                <button className="flex items-center gap-1 text-xs font-medium hover:text-foreground text-muted-foreground" onClick={() => setIsOpen(!isOpen)}>
                    {isOpen ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                    <Archive className="size-3" />
                    <span>{i18n.t('artifactsUi.stashes')}</span>
                    {stashes.length > 0 && <span className="text-muted-foreground">({stashes.length})</span>}
                </button>

                <div className="flex-1" />

                {/* Stash button */}
                <Popover open={isPopoverOpen} onOpenChange={setIsPopoverOpen}>
                    <PopoverTrigger asChild>
                        <Button variant="ghost" size="sm" className="h-5 px-1.5" title={i18n.t('artifactsUi.stashChanges')}>
                            <Plus className="size-3" />
                        </Button>
                    </PopoverTrigger>
                    <PopoverContent className="w-64 p-2" align="end">
                        <div className="space-y-2">
                            <Input
                                placeholder={i18n.t('artifactsUi.stashMessagePlaceholder')}
                                value={stashMessage}
                                onChange={e => setStashMessage(e.target.value)}
                                className="h-7 text-xs"
                                onKeyDown={e => {
                                    if (e.key === 'Enter') {
                                        handleStashPush();
                                    }
                                }}
                            />
                            <Button size="sm" className="w-full h-7" onClick={handleStashPush} disabled={isStashing}>
                                {isStashing ? (
                                    <>
                                        <Loader2 className="size-3 mr-1 animate-spin" />
                                        {i18n.t('artifactsUi.stashing')}
                                    </>
                                ) : (
                                    i18n.t('artifactsUi.stashChanges')
                                )}
                            </Button>
                        </div>
                    </PopoverContent>
                </Popover>
            </div>

            {isOpen && (
                <div className="ml-1 space-y-0.5 min-w-0">
                    {isLoading ? (
                        <div className="flex items-center justify-center py-2 text-muted-foreground">
                            <Loader2 className="size-3 animate-spin mr-1.5" />
                            <span className="text-xs">{i18n.t('artifactsUi.loadingStashes')}</span>
                        </div>
                    ) : stashes.length === 0 ? (
                        <div className="py-2 text-center text-xs text-muted-foreground">{i18n.t('artifactsUi.noStashes')}</div>
                    ) : (
                        stashes.map(stash => (
                            <div key={stash.index} className="group flex items-center gap-2 py-1.5 px-2 rounded-sm hover:bg-muted/50">
                                <div className="flex-1 min-w-0">
                                    <p className="text-sm truncate" title={stash.message}>
                                        {stash.message || `stash@{${stash.index}}`}
                                    </p>
                                    <p className="text-xs text-muted-foreground">{formatDistanceToNow(new Date(stash.date), { addSuffix: true })}</p>
                                </div>

                                <div className="flex items-center gap-0.5 opacity-0 group-hover:opacity-100 transition-opacity">
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        className="h-5 w-5 p-0"
                                        onClick={() => handleStashPop(stash.index)}
                                        disabled={loadingIndex !== null}
                                        title={i18n.t('artifactsUi.popStash')}
                                    >
                                        {loadingIndex === stash.index ? <Loader2 className="size-3 animate-spin" /> : <ArchiveRestore className="size-3" />}
                                    </Button>
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        className="h-5 w-5 p-0 text-destructive hover:text-destructive"
                                        onClick={() => handleStashDrop(stash.index)}
                                        disabled={loadingIndex !== null}
                                        title={i18n.t('artifactsUi.dropStash')}
                                    >
                                        <Trash2 className="size-3" />
                                    </Button>
                                </div>
                            </div>
                        ))
                    )}
                </div>
            )}
        </div>
    );
});
