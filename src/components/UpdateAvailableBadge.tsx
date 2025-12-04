import { useEffect, useMemo, useState, type CSSProperties } from 'react';
import { Loader2, X } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import type { AutoUpdateStatusPayload } from '@/types';

interface UpdateAvailableBadgeProps {
    className?: string;
}

const UNKNOWN_VERSION_KEY = '__unknown_version__';

export function UpdateAvailableBadge({ className }: UpdateAvailableBadgeProps) {
    const { t } = useI18n();
    const [supported, setSupported] = useState(false);
    const [status, setStatus] = useState<AutoUpdateStatusPayload | null>(null);
    const [dismissedKey, setDismissedKey] = useState<string | null>(null);
    const [isTriggeringUpdate, setIsTriggeringUpdate] = useState(false);

    useEffect(() => {
        let unsubscribe: (() => void) | undefined;

        const bootstrap = async () => {
            if (!window.almaApp) return;
            try {
                const info = await window.almaApp.getInfo();
                setSupported(info.autoUpdateSupported);
                setStatus(info.autoUpdateStatus);
                unsubscribe = window.almaApp.onAutoUpdateStatus?.(payload => {
                    setStatus(payload);
                });
            } catch (error) {
                console.error('Failed to initialize update badge:', error);
            }
        };

        bootstrap();

        return () => {
            unsubscribe?.();
        };
    }, []);

    const updateKey = useMemo(() => {
        if (status?.status !== 'update-available') {
            return null;
        }
        return status.version ?? UNKNOWN_VERSION_KEY;
    }, [status]);

    useEffect(() => {
        if (!updateKey) {
            setDismissedKey(null);
        }
    }, [updateKey]);

    const shouldShow = supported && Boolean(updateKey) && dismissedKey !== updateKey;

    const handleTriggerUpdate = async () => {
        if (!window.almaApp || !updateKey) return;
        try {
            setIsTriggeringUpdate(true);
            await window.almaApp.checkForUpdates();
            // Open settings window to about tab to show download progress
            window.settingsWindow?.open('about');
        } catch (error) {
            console.error('Failed to trigger update:', error);
        } finally {
            setIsTriggeringUpdate(false);
        }
    };

    const handleDismiss = () => {
        if (!updateKey) return;
        setDismissedKey(updateKey);
    };

    if (!shouldShow) {
        return null;
    }

    return (
        <div
            className={cn(
                'flex items-center gap-1 rounded-full border border-white/20 bg-black/20 px-1 py-1 text-white shadow-lg shadow-black/20 backdrop-blur-md',
                'dark:border-white/10 dark:bg-white/10',
                className
            )}
            style={{ WebkitAppRegion: 'no-drag' } as CSSProperties}
        >
            <button
                type="button"
                onClick={handleTriggerUpdate}
                className={cn(
                    'flex items-center gap-1 rounded-full px-3 py-1 text-xs font-semibold uppercase tracking-wide',
                    'transition-opacity focus:outline-none focus-visible:ring-2 focus-visible:ring-offset-2 focus-visible:ring-white/70',
                    isTriggeringUpdate && 'opacity-80'
                )}
                disabled={isTriggeringUpdate}
                title={t('app.updateBadge.label')}
            >
                {isTriggeringUpdate ? (
                    <>
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        <span>{t('app.updateBadge.updating')}</span>
                    </>
                ) : (
                    <span>{t('app.updateBadge.label')}</span>
                )}
            </button>
            <button
                type="button"
                onClick={event => {
                    event.stopPropagation();
                    handleDismiss();
                }}
                className="flex h-5 w-5 items-center justify-center rounded-full text-white/90 transition hover:bg-white/20 hover:text-white focus:outline-none"
                aria-label={t('app.updateBadge.dismiss')}
            >
                <X className="h-3.5 w-3.5" />
            </button>
        </div>
    );
}
