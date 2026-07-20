import { Puzzle } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { usePluginUpdates } from '@/hooks/usePluginUpdates';
import { cn } from '@/lib/utils';

/**
 * Sidebar badge shown when installed plugins have updates available —
 * the plugin counterpart of the app-update badge. Clicking it opens
 * Settings → Plugins where the per-plugin Update buttons live.
 */
export function PluginUpdatesBadge({ className, compact = false }: { className?: string; compact?: boolean }) {
    const { t } = useTranslation();
    const updates = usePluginUpdates();

    if (updates.length === 0) return null;

    return (
        <button
            onClick={() => {
                window.settingsWindow?.open('plugins').catch(() => {});
            }}
            aria-label={t('settings.plugins.updatesAvailable', { count: updates.length })}
            className={cn(
                'flex shrink-0 items-center gap-1.5 whitespace-nowrap px-2 py-1 rounded-md text-xs',
                'bg-primary/15 hover:bg-primary/25',
                'text-primary hover:text-primary',
                'transition-colors duration-150',
                className
            )}
            title={t('settings.plugins.updatesAvailable', { count: updates.length })}
        >
            <Puzzle size={12} className="shrink-0" />
            <span aria-hidden="true">{compact ? updates.length : t('settings.plugins.updatesBadge', { count: updates.length })}</span>
        </button>
    );
}
