import { useEffect } from 'react';
import { toast } from 'sonner';
import { useI18n } from '@/hooks';

type Notice = { hostId: string; host: string; error: string };

/**
 * The launch tried the remembered host (electron/remoteLaunch.ts), could not
 * reach it, and opened this computer's Alma instead: say so, with a retry.
 */
export function RemoteLaunchNotice() {
    const { t } = useI18n();
    useEffect(() => {
        const api = window.almaRemoteLaunch;
        if (!api) return;
        const show = (notice: Notice, message = t('remoteHandoff.unreachable', { host: notice.host })) => {
            toast.warning(message, {
                id: `remote-launch-${notice.hostId}`,
                description: notice.error,
                duration: 30_000,
                action: {
                    label: t('remoteHandoff.retry'),
                    onClick: () => {
                        api.retry(notice.hostId).catch((err: unknown) =>
                            show({ ...notice, error: err instanceof Error ? err.message : String(err) }, t('remoteHandoff.retryFailed', { host: notice.host }))
                        );
                    },
                },
            });
        };
        const off = api.onFailed(notice => show(notice));
        void api.pendingNotice().then(notice => notice && show(notice));
        return off;
        // eslint-disable-next-line react-hooks/exhaustive-deps -- one subscription per window
    }, []);
    return null;
}
