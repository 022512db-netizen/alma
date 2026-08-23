import { useState } from 'react';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Loader2 } from 'lucide-react';
import { useI18n } from '@/hooks';
import { crystalApiClient } from '@/services/crystalApiClient';

/**
 * 记录束 creation from Timeline multi-select. The bundle keeps POINTERS to
 * the selected turn cards only — no copies, no top-level object per pick.
 * Optionally it immediately founds a 晶种 (named observation direction) in
 * one of the 3 hard slots.
 */
export function CreateBundleDialog({
    threadId,
    anchorIds,
    open,
    onOpenChange,
    onCreated,
}: {
    threadId: string;
    anchorIds: string[];
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onCreated?: () => void;
}) {
    const { t } = useI18n();
    const [name, setName] = useState('');
    const [asSeed, setAsSeed] = useState(true);
    const [isSaving, setIsSaving] = useState(false);
    const [slotError, setSlotError] = useState(false);

    const submit = async () => {
        if (asSeed && !name.trim()) return;
        setIsSaving(true);
        setSlotError(false);
        try {
            const bundle = await crystalApiClient.createBundle(threadId, anchorIds, name.trim() || undefined);
            if (asSeed) {
                await crystalApiClient.createSeed(name.trim(), { threadId, bundleIds: [bundle.id] });
            }
            onCreated?.();
            onOpenChange(false);
            setName('');
        } catch (err) {
            if ((err as { code?: string }).code === 'slots_full') setSlotError(true);
        } finally {
            setIsSaving(false);
        }
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[420px]">
                <DialogHeader>
                    <DialogTitle>{t('crystal.bundleTitle', { count: anchorIds.length })}</DialogTitle>
                    <DialogDescription>{t('crystal.bundleSubtitle')}</DialogDescription>
                </DialogHeader>
                <div className="space-y-3 px-6 py-1">
                    <Input
                        value={name}
                        onChange={e => setName(e.target.value)}
                        placeholder={t('crystal.bundleNamePlaceholder')}
                        onKeyDown={e => {
                            if (e.key === 'Enter' && !e.nativeEvent.isComposing) submit();
                        }}
                    />
                    <label className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
                        <input type="checkbox" checked={asSeed} onChange={e => setAsSeed(e.target.checked)} className="accent-primary" />
                        {t('crystal.bundleAsSeed')}
                    </label>
                    {slotError && <p className="text-xs text-destructive">{t('crystal.slotsFull')}</p>}
                </div>
                <DialogFooter>
                    <Button size="sm" variant="ghost" onClick={() => onOpenChange(false)}>
                        {t('common.cancel')}
                    </Button>
                    <Button size="sm" disabled={isSaving || (asSeed && !name.trim())} onClick={submit}>
                        {isSaving ? <Loader2 size={12} className="animate-spin" /> : t('common.create')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
