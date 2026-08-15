import { memo, useState, useCallback } from 'react';
import i18n from '@/lib/i18n';
import { Loader2, Trash2, Archive, FolderOpen } from 'lucide-react';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import type { WorktreeCleanupAction } from '@/types/github';

interface PostMergeDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    workspaceId: string;
    branchName: string;
    prNumber: number;
    onComplete: (action: WorktreeCleanupAction) => void;
}

export const PostMergeDialog = memo(function PostMergeDialog({ open, onOpenChange, workspaceId, branchName, prNumber, onComplete }: PostMergeDialogProps) {
    const [isProcessing, setIsProcessing] = useState(false);
    const [selectedAction, setSelectedAction] = useState<WorktreeCleanupAction | null>(null);
    const [error, setError] = useState<string | null>(null);

    const handleAction = useCallback(
        async (action: WorktreeCleanupAction) => {
            setIsProcessing(true);
            setSelectedAction(action);
            setError(null);

            try {
                await workspaceApiClient.cleanupWorktreeAfterMerge(workspaceId, action);
                onComplete(action);
                onOpenChange(false);
            } catch (err) {
                setError(err instanceof Error ? err.message : i18n.t('artifactsUi.failedProcess'));
            } finally {
                setIsProcessing(false);
                setSelectedAction(null);
            }
        },
        [workspaceId, onComplete, onOpenChange]
    );

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[450px]">
                <DialogHeader>
                    <DialogTitle>{i18n.t('artifactsUi.prMerged', { number: prNumber })}</DialogTitle>
                    <DialogDescription>{i18n.t('artifactsUi.prMergedDesc')}</DialogDescription>
                </DialogHeader>
                <div className="space-y-2 py-4 px-6">
                    <Button variant="outline" className="w-full justify-start h-auto py-3 px-4" onClick={() => handleAction('keep')} disabled={isProcessing}>
                        {selectedAction === 'keep' && isProcessing ? <Loader2 className="size-5 mr-3 animate-spin" /> : <FolderOpen className="size-5 mr-3" />}
                        <div className="text-left">
                            <div className="font-medium">{i18n.t('artifactsUi.keepWorktree')}</div>
                            <div className="text-xs text-muted-foreground">{i18n.t('artifactsUi.continueWorktree')}</div>
                        </div>
                    </Button>
                    <Button variant="outline" className="w-full justify-start h-auto py-3 px-4" onClick={() => handleAction('delete')} disabled={isProcessing}>
                        {selectedAction === 'delete' && isProcessing ? <Loader2 className="size-5 mr-3 animate-spin" /> : <Trash2 className="size-5 mr-3" />}
                        <div className="text-left">
                            <div className="font-medium">{i18n.t('artifactsUi.deleteWorktree')}</div>
                            <div className="text-xs text-muted-foreground">
                                {i18n.t('artifactsUi.removeWorktreeAndBranch')} <code className="bg-muted px-1 rounded">{branchName}</code>
                            </div>
                        </div>
                    </Button>
                    <Button variant="outline" className="w-full justify-start h-auto py-3 px-4" onClick={() => handleAction('archive')} disabled={isProcessing}>
                        {selectedAction === 'archive' && isProcessing ? <Loader2 className="size-5 mr-3 animate-spin" /> : <Archive className="size-5 mr-3" />}
                        <div className="text-left">
                            <div className="font-medium">{i18n.t('artifactsUi.deleteArchiveThread')}</div>
                            <div className="text-xs text-muted-foreground">{i18n.t('artifactsUi.removeWorktreeArchiveDesc')}</div>
                        </div>
                    </Button>
                    {error && <p className="text-sm text-destructive mt-2">{error}</p>}
                </div>
                <DialogFooter>
                    <Button variant="ghost" onClick={() => onOpenChange(false)} disabled={isProcessing}>
                        {i18n.t('artifactsUi.decideLater')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
});
