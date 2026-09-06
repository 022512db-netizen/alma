import { useEffect, useRef, useState } from 'react';
import { useSetAtom } from 'jotai';
import { Loader2, Quote } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useI18n } from '@/hooks';
import { referencesApiClient } from '@/services';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';

interface CreateSnippetDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    threadId: string;
    /** Anchor (turn-start user message) ids selected in the timeline. */
    anchorIds: string[];
    onCreated?: () => void;
}

/**
 * Turn the timeline's selected turns into a Snippet object. Name is either
 * user-typed or AI-generated (leave empty); an optional AI summary is prepended
 * but never replaces the original content. On success an @token is dropped
 * into the composer so the snippet is immediately usable — in this thread or
 * any other via @snippet.
 */
export function CreateSnippetDialog({ open, onOpenChange, threadId, anchorIds, onCreated }: CreateSnippetDialogProps) {
    const { t } = useI18n();
    const [title, setTitle] = useState('');
    const [aiSummary, setAiSummary] = useState(false);
    const [busy, setBusy] = useState(false);
    const inputRef = useRef<HTMLInputElement>(null);
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);

    useEffect(() => {
        if (open) {
            setTitle('');
            setAiSummary(false);
            setBusy(false);
            setTimeout(() => inputRef.current?.focus(), 60);
        }
    }, [open]);

    const handleCreate = async () => {
        if (busy) return;
        setBusy(true);
        try {
            const result = await referencesApiClient.createSnippetFromTurns({
                threadId,
                anchorMessageIds: anchorIds,
                title: title.trim() || null,
                aiTitle: !title.trim(),
                aiSummary,
            });
            setPendingInsert(makeReferenceInsert({ label: result.title, uri: result.uri, kind: 'snippet' }));
            toast.success(t('references.snippetDialog.created', { title: result.title }));
            onCreated?.();
            onOpenChange(false);
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-[440px]">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2 text-sm font-medium">
                        <Quote size={15} />
                        {t('references.snippetDialog.title', { count: anchorIds.length })}
                    </DialogTitle>
                </DialogHeader>
                <div className="space-y-4 px-6 py-2">
                    <div className="space-y-1.5">
                        <label className="text-xs font-medium text-muted-foreground">{t('references.snippetDialog.nameLabel')}</label>
                        <Input
                            ref={inputRef}
                            value={title}
                            maxLength={80}
                            onChange={e => setTitle(e.target.value)}
                            placeholder={t('references.snippetDialog.namePlaceholder')}
                            onKeyDown={e => {
                                if (e.key === 'Enter' && !e.nativeEvent.isComposing) void handleCreate();
                            }}
                        />
                    </div>
                    <label className="flex cursor-pointer items-center gap-2 text-sm">
                        <Checkbox checked={aiSummary} onCheckedChange={checked => setAiSummary(!!checked)} />
                        <span>{t('references.snippetDialog.aiSummary')}</span>
                    </label>
                    <p className="text-xs leading-relaxed text-muted-foreground">{t('references.snippetDialog.hint')}</p>
                </div>
                <DialogFooter>
                    <Button variant="ghost" onClick={() => onOpenChange(false)} disabled={busy}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={handleCreate} disabled={busy}>
                        {busy && <Loader2 size={14} className="mr-1 animate-spin" />}
                        {t('references.snippetDialog.create')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
