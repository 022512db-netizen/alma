import { Settings as SettingsIcon } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/utils';

/**
 * Settings is a separate window and easily ends up behind the main one. While
 * it is open, the sidebar footer shows this chip; clicking it brings Settings
 * back to the front.
 */
export function SettingsWindowChip({ className }: { className?: string }) {
    const { t } = useTranslation();
    const [open, setOpen] = useState(false);

    useEffect(() => {
        const api = window.settingsWindow;
        if (!api?.onOpenChange) return;
        api.isOpen?.()
            .then(setOpen)
            .catch(() => {
                // Main process without the handler: no chip.
            });
        return api.onOpenChange(setOpen);
    }, []);

    if (!open) return null;
    return (
        <button
            onClick={() => {
                window.settingsWindow?.open().catch(() => {
                    // The window is already gone; its close event hides the chip.
                });
            }}
            className={cn(
                'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-1 text-[11px] font-medium tracking-[0.01em]',
                'bg-foreground/[0.05] text-muted-foreground/80 hover:bg-foreground/[0.08] hover:text-foreground',
                'transition-all duration-200',
                className
            )}
            title={t('sidebar.settingsWindowOpen')}
        >
            <SettingsIcon size={12} />
            <span>{t('settings.title')}</span>
        </button>
    );
}
