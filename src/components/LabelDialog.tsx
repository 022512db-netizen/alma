import { useState, useEffect } from 'react';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';
import { LABEL_COLORS } from '@/types/threadLabel';
import type { ThreadLabel } from '@/types/threadLabel';
import { useI18n } from '@/hooks';

interface LabelDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    /** If provided, dialog is in edit mode */
    label?: ThreadLabel | null;
    onSave: (name: string, color: string) => void;
}

export function LabelDialog({ open, onOpenChange, label, onSave }: LabelDialogProps) {
    const { t } = useI18n();
    const isEditMode = !!label;

    const [name, setName] = useState('');
    const [color, setColor] = useState<string>(LABEL_COLORS[0]);

    // Reset form when dialog opens or label changes
    useEffect(() => {
        if (open) {
            if (label) {
                setName(label.name);
                setColor(label.color);
            } else {
                setName('');
                setColor(LABEL_COLORS[0]);
            }
        }
    }, [open, label]);

    const handleSave = () => {
        if (!name.trim()) return;
        onSave(name.trim(), color);
    };

    const handleClose = () => {
        onOpenChange(false);
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[400px]">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2">
                        <div className="w-4 h-4 rounded-full shrink-0" style={{ backgroundColor: color }} />
                        {isEditMode ? t('label.dialog.editTitle') : t('label.dialog.addTitle')}
                    </DialogTitle>
                    <DialogDescription>{isEditMode ? t('label.dialog.editDesc') : t('label.dialog.addDesc')}</DialogDescription>
                </DialogHeader>
                <div className="space-y-5 py-2 px-6">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('label.dialog.name')}</label>
                        <Input
                            value={name}
                            onChange={e => setName(e.target.value)}
                            placeholder={t('label.dialog.namePlaceholder')}
                            onKeyDown={e => {
                                if (e.key === 'Enter' && name.trim()) {
                                    handleSave();
                                }
                            }}
                            autoFocus
                        />
                    </div>
                    <div>
                        <label className="block text-sm font-medium mb-3">{t('label.dialog.color')}</label>
                        <div className="grid grid-cols-5 gap-3">
                            {LABEL_COLORS.map(c => (
                                <button
                                    key={c}
                                    onClick={() => setColor(c)}
                                    className={cn(
                                        'w-10 h-10 rounded-full transition-all border-2 shadow-sm',
                                        color === c ? 'border-foreground scale-110 shadow-md' : 'border-transparent hover:scale-105 hover:shadow-md'
                                    )}
                                    style={{ backgroundColor: c }}
                                />
                            ))}
                        </div>
                    </div>
                </div>
                <DialogFooter className="gap-2 sm:gap-0">
                    <Button variant="outline" onClick={handleClose}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={handleSave} disabled={!name.trim()}>
                        {isEditMode ? t('common.save') : t('common.create')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
