import { memo, useState, useCallback } from 'react';
import i18n from '@/lib/i18n';
import { Loader2 } from 'lucide-react';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
import { Checkbox } from '@/components/ui/checkbox';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import type { PRInfo, CreatePRInput } from '@/types/github';

interface CreatePRDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    workspaceId: string;
    branchName: string;
    onSuccess: (prInfo: PRInfo) => void;
}

export const CreatePRDialog = memo(function CreatePRDialog({ open, onOpenChange, workspaceId, branchName, onSuccess }: CreatePRDialogProps) {
    const [title, setTitle] = useState(branchName);
    const [body, setBody] = useState('');
    const [isDraft, setIsDraft] = useState(false);
    const [isCreating, setIsCreating] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const handleCreate = useCallback(async () => {
        if (!title.trim()) {
            setError(i18n.t('artifactsUi.titleRequired'));
            return;
        }

        setIsCreating(true);
        setError(null);

        try {
            const input: CreatePRInput = {
                title: title.trim(),
                body: body.trim() || undefined,
                draft: isDraft,
            };
            const prInfo = await workspaceApiClient.createWorkspacePR(workspaceId, input);
            onSuccess(prInfo);
            onOpenChange(false);
            // Reset form
            setTitle(branchName);
            setBody('');
            setIsDraft(false);
        } catch (err) {
            setError(err instanceof Error ? err.message : i18n.t('artifactsUi.failedCreatePR'));
        } finally {
            setIsCreating(false);
        }
    }, [title, body, isDraft, workspaceId, branchName, onSuccess, onOpenChange]);

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[500px]">
                <DialogHeader>
                    <DialogTitle>{i18n.t('artifactsUi.createPR')}</DialogTitle>
                    <DialogDescription>
                        {i18n.t('artifactsUi.createPRForBranch')} <code className="text-xs bg-muted px-1 py-0.5 rounded">{branchName}</code>
                    </DialogDescription>
                </DialogHeader>
                <div className="space-y-4 py-4 px-6">
                    <div className="space-y-2">
                        <Label htmlFor="pr-title">{i18n.t('common.title')}</Label>
                        <Input
                            id="pr-title"
                            value={title}
                            onChange={e => setTitle(e.target.value)}
                            placeholder={i18n.t('artifactsUi.prTitlePlaceholder')}
                            disabled={isCreating}
                        />
                    </div>
                    <div className="space-y-2">
                        <Label htmlFor="pr-body">{i18n.t('common.description')}</Label>
                        <Textarea
                            id="pr-body"
                            value={body}
                            onChange={e => setBody(e.target.value)}
                            placeholder={i18n.t('artifactsUi.prBodyPlaceholder')}
                            rows={4}
                            disabled={isCreating}
                        />
                    </div>
                    <div className="flex items-center space-x-2">
                        <Checkbox id="pr-draft" checked={isDraft} onCheckedChange={checked => setIsDraft(checked === true)} disabled={isCreating} />
                        <Label htmlFor="pr-draft" className="text-sm font-normal cursor-pointer">
                            {i18n.t('artifactsUi.createAsDraft')}
                        </Label>
                    </div>
                    {error && <p className="text-sm text-destructive">{error}</p>}
                </div>
                <DialogFooter>
                    <Button variant="outline" onClick={() => onOpenChange(false)} disabled={isCreating}>
                        {i18n.t('common.cancel')}
                    </Button>
                    <Button onClick={handleCreate} disabled={isCreating || !title.trim()}>
                        {isCreating && <Loader2 className="size-4 mr-2 animate-spin" />}
                        {i18n.t('artifactsUi.createPRShort')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
});
