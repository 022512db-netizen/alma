import { useEffect, useMemo, useState } from 'react';
import { MessageSquare } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card';
import { useI18n } from '@/hooks';
import type { AppInfo, AppSettings, AutoUpdateStatus, AutoUpdateStatusPayload } from '@/types';

const FEEDBACK_URL = 'https://feedback.alma.now';

interface AboutSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

function formatBytes(bytes: number): string {
    if (bytes === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return `${(bytes / Math.pow(k, i)).toFixed(1)} ${sizes[i]}`;
}

const TIMESTAMP_STATUSES: AutoUpdateStatus[] = ['update-available', 'update-not-available', 'update-downloaded', 'error'];

export function AboutSettings(props: AboutSettingsProps) {
    void props;
    const { t } = useI18n();
    const [appInfo, setAppInfo] = useState<AppInfo | null>(null);
    const [status, setStatus] = useState<AutoUpdateStatusPayload>({ status: 'idle' });
    const [lastChecked, setLastChecked] = useState<Date | null>(null);
    const [isChecking, setIsChecking] = useState(false);

    useEffect(() => {
        let unsubscribe: (() => void) | undefined;

        const handleStatusUpdate = (payload: AutoUpdateStatusPayload) => {
            setStatus(payload);
            if (TIMESTAMP_STATUSES.includes(payload.status)) {
                setLastChecked(new Date());
            }
        };

        const bootstrap = async () => {
            if (!window.almaApp) return;
            const info = await window.almaApp.getInfo();
            setAppInfo(info);
            setStatus(info.autoUpdateStatus);
            unsubscribe = window.almaApp.onAutoUpdateStatus?.(handleStatusUpdate);
        };

        if (!window.almaApp) {
            setStatus({ status: 'unsupported', detail: t('settings.about.unsupportedHint'), triggeredByUser: true });
            return;
        }

        bootstrap();

        return () => {
            if (unsubscribe) {
                unsubscribe();
            }
        };
    }, [t]);

    const supportsAutoUpdate = appInfo?.autoUpdateSupported ?? false;

    const statusMessage = useMemo(() => {
        const map: Record<AutoUpdateStatus, string> = {
            idle: t('settings.about.status.idle'),
            checking: t('settings.about.status.checking'),
            'update-available': t('settings.about.status.updateAvailable'),
            'update-not-available': t('settings.about.status.upToDate'),
            downloading: t('settings.about.status.downloading'),
            'update-downloaded': t('settings.about.status.downloaded'),
            error: t('settings.about.status.error'),
            unsupported: t('settings.about.status.unsupported'),
        };

        let message = map[status.status] ?? '';
        if (status.version) {
            message += ` • ${status.version}`;
        }
        if (status.detail) {
            message += ` — ${status.detail}`;
        }
        return message;
    }, [status, t]);

    const handleCheckUpdates = async () => {
        if (!window.almaApp) return;
        setIsChecking(true);
        try {
            const result = await window.almaApp.checkForUpdates();
            if (result.status === 'unsupported') {
                setStatus({ status: 'unsupported', detail: result.message, triggeredByUser: true });
                setLastChecked(new Date());
            } else if (result.status === 'error') {
                setStatus({ status: 'error', detail: result.message, triggeredByUser: true });
                setLastChecked(new Date());
            }
        } catch (error) {
            const message = error instanceof Error ? error.message : String(error);
            setStatus({ status: 'error', detail: message, triggeredByUser: true });
            setLastChecked(new Date());
        } finally {
            setIsChecking(false);
        }
    };

    return (
        <div className="space-y-6">
            <Card>
                <CardHeader>
                    <CardTitle>{t('settings.about.title')}</CardTitle>
                    <CardDescription>{t('settings.about.description')}</CardDescription>
                </CardHeader>
                <CardContent className="flex flex-col gap-4">
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.version')}</p>
                        <p className="text-xl font-semibold">{appInfo?.version ?? '0.0.0'}</p>
                    </div>
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.statusLabel')}</p>
                        <p className="text-base font-medium">{statusMessage}</p>
                        {status.status === 'downloading' && status.percent !== undefined && (
                            <div className="mt-2 space-y-1">
                                <div className="h-2 w-full overflow-hidden rounded-full bg-secondary">
                                    <div
                                        className="h-full bg-primary transition-all duration-300"
                                        style={{ width: `${Math.min(100, Math.max(0, status.percent))}%` }}
                                    />
                                </div>
                                <p className="text-xs text-muted-foreground">
                                    {status.percent.toFixed(1)}%
                                    {status.transferred !== undefined && status.total !== undefined && (
                                        <span className="ml-2">
                                            ({formatBytes(status.transferred)} / {formatBytes(status.total)})
                                        </span>
                                    )}
                                </p>
                            </div>
                        )}
                    </div>
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.lastChecked')}</p>
                        <p className="text-base font-medium">{lastChecked ? lastChecked.toLocaleString() : t('settings.about.never')}</p>
                    </div>
                </CardContent>
                <CardFooter className="justify-between">
                    <div className="text-sm text-muted-foreground">{!supportsAutoUpdate && <span>{t('settings.about.unsupportedHint')}</span>}</div>
                    <Button onClick={handleCheckUpdates} disabled={!supportsAutoUpdate || isChecking}>
                        {isChecking ? t('settings.about.checking') : t('settings.about.checkUpdates')}
                    </Button>
                </CardFooter>
            </Card>

            <Card>
                <CardHeader>
                    <CardTitle className="flex items-center gap-2">
                        <MessageSquare className="h-5 w-5" />
                        {t('settings.about.feedback')}
                    </CardTitle>
                    <CardDescription>{t('settings.about.feedbackDesc')}</CardDescription>
                </CardHeader>
                <CardFooter>
                    <Button variant="outline" className="w-full" onClick={() => window.systemFile?.openInPreview(FEEDBACK_URL)}>
                        {t('settings.about.feedback')}
                    </Button>
                </CardFooter>
            </Card>
        </div>
    );
}
