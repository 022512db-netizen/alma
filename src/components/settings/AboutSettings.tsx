import { useEffect, useMemo, useState, useCallback } from 'react';
import { Trans } from 'react-i18next';
import { MessageSquare, Download, Loader2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';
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
    const [isDownloading, setIsDownloading] = useState(false);
    const [downloadError, setDownloadError] = useState<string | null>(null);
    const [showRestartConfirm, setShowRestartConfirm] = useState(false);

    useEffect(() => {
        let unsubscribe: (() => void) | undefined;

        const handleStatusUpdate = (payload: AutoUpdateStatusPayload) => {
            setStatus(payload);
            if (TIMESTAMP_STATUSES.includes(payload.status)) {
                setLastChecked(new Date());
            }
            // Handle download states
            if (payload.status === 'downloading') {
                setIsDownloading(true);
                setDownloadError(null);
            } else if (payload.status === 'update-downloaded') {
                setIsDownloading(false);
                setShowRestartConfirm(true);
            } else if (payload.status === 'error') {
                setIsDownloading(prev => {
                    if (prev) {
                        setDownloadError(payload.detail || t('updater.downloadFailed'));
                    }
                    return false;
                });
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

    const handleDownloadUpdate = useCallback(async () => {
        if (!window.almaApp) return;

        setIsDownloading(true);
        setDownloadError(null);

        try {
            const result = await window.almaApp.downloadUpdate();
            if (!result.success) {
                setDownloadError(result.error || t('updater.downloadFailed'));
                setIsDownloading(false);
            }
        } catch (error) {
            setDownloadError(error instanceof Error ? error.message : t('updater.downloadFailed'));
            setIsDownloading(false);
        }
    }, [t]);

    const handleRestart = useCallback(() => {
        if (window.almaApp) {
            window.almaApp.quitAndInstall();
        }
    }, []);

    const handleRestartLater = useCallback(() => {
        setShowRestartConfirm(false);
    }, []);

    const isUpdateAvailable = status.status === 'update-available';
    const isDownloaded = status.status === 'update-downloaded';

    return (
        <div className="space-y-6">
            <Card>
                <CardHeader>
                    <CardTitle>{t('settings.about.title')}</CardTitle>
                    <CardDescription>
                        <Trans
                            i18nKey="settings.about.description"
                            components={{
                                author: (
                                    <a
                                        href="#"
                                        onClick={e => {
                                            e.preventDefault();
                                            window.systemFile?.openExternal('https://x.com/yetone');
                                        }}
                                        className="underline hover:text-foreground cursor-pointer"
                                    />
                                ),
                            }}
                        />
                    </CardDescription>
                </CardHeader>
                <CardContent className="flex flex-col gap-4">
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.version')}</p>
                        <p className="text-xl font-semibold">{appInfo?.version ?? '0.0.0'}</p>
                    </div>
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.statusLabel')}</p>
                        <p className="text-base font-medium">{statusMessage}</p>
                        {(status.status === 'downloading' || isDownloading) && status.percent !== undefined && (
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
                        {downloadError && <p className="mt-2 text-sm text-destructive">{downloadError}</p>}
                    </div>
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.lastChecked')}</p>
                        <p className="text-base font-medium">{lastChecked ? lastChecked.toLocaleString() : t('settings.about.never')}</p>
                    </div>
                </CardContent>
                <CardFooter className="justify-between">
                    <div className="text-sm text-muted-foreground">{!supportsAutoUpdate && <span>{t('settings.about.unsupportedHint')}</span>}</div>
                    <div className="flex gap-2">
                        {/* Download button - shown when update is available and not downloading */}
                        {isUpdateAvailable && !isDownloading && !isDownloaded && (
                            <Button onClick={handleDownloadUpdate} className="gap-1.5">
                                <Download className="h-4 w-4" />
                                {t('updater.downloadNow')}
                            </Button>
                        )}
                        {/* Downloading button - shown during download */}
                        {isDownloading && (
                            <Button disabled className="gap-1.5">
                                <Loader2 className="h-4 w-4 animate-spin" />
                                {t('updater.downloading')}
                            </Button>
                        )}
                        {/* Restart button - shown when update is downloaded */}
                        {isDownloaded && <Button onClick={() => setShowRestartConfirm(true)}>{t('updater.restartNow')}</Button>}
                        {/* Retry button - shown when download failed */}
                        {downloadError && !isDownloading && (
                            <Button variant="outline" onClick={handleDownloadUpdate}>
                                {t('updater.retry')}
                            </Button>
                        )}
                        {/* Check for updates button - always visible */}
                        <Button
                            variant={isUpdateAvailable || isDownloaded ? 'outline' : 'default'}
                            onClick={handleCheckUpdates}
                            disabled={!supportsAutoUpdate || isChecking || isDownloading}
                        >
                            {isChecking ? t('settings.about.checking') : t('settings.about.checkUpdates')}
                        </Button>
                    </div>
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

            {/* Restart Confirmation Dialog */}
            <AlertDialog open={showRestartConfirm} onOpenChange={setShowRestartConfirm}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('updater.restartConfirm.title')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('updater.restartConfirm.description')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel onClick={handleRestartLater}>{t('updater.restartConfirm.later')}</AlertDialogCancel>
                        <AlertDialogAction onClick={handleRestart}>{t('updater.restartConfirm.restart')}</AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
