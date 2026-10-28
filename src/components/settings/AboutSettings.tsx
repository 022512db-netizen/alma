import { useEffect, useMemo, useState, useCallback } from 'react';
import { Trans } from 'react-i18next';
import { MessageSquare, Download, Loader2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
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
import { ShieldCheck } from 'lucide-react';
import { SupportDialog } from '@/components/support/SupportDialog';
import type { AppInfo, AppSettings, AutoUpdateStatus, AutoUpdateStatusPayload } from '@/types';
import fable5VerifiedBadge from '@/../public/fable-5-verified-badge.png';

const FEEDBACK_URL = 'https://github.com/yetone/alma-releases/issues/new';
const DISCORD_URL = 'https://discord.gg/h5brCvjVDM';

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

function formatSpeed(bytesPerSecond: number | undefined): string | null {
    if (!bytesPerSecond || bytesPerSecond <= 0) return null;
    if (bytesPerSecond < 1024) return `${bytesPerSecond.toFixed(0)} B/s`;
    if (bytesPerSecond < 1024 * 1024) return `${(bytesPerSecond / 1024).toFixed(1)} KB/s`;
    return `${(bytesPerSecond / (1024 * 1024)).toFixed(1)} MB/s`;
}

function formatEta(remainingBytes: number | undefined, bytesPerSecond: number | undefined): string | null {
    if (!bytesPerSecond || bytesPerSecond <= 0) return null;
    if (remainingBytes === undefined || remainingBytes < 0) return null;
    const seconds = Math.ceil(remainingBytes / bytesPerSecond);
    if (seconds < 1) return '<1s';
    if (seconds < 60) return `${seconds}s`;
    const mins = Math.floor(seconds / 60);
    const secs = seconds % 60;
    if (mins < 60) return `${mins}m ${secs.toString().padStart(2, '0')}s`;
    const hrs = Math.floor(mins / 60);
    return `${hrs}h ${(mins % 60).toString().padStart(2, '0')}m`;
}

export function AboutSettings(props: AboutSettingsProps) {
    const [supportOpen, setSupportOpen] = useState(false);
    const { settings, onUpdate } = props;
    const { t } = useI18n();
    const [appInfo, setAppInfo] = useState<AppInfo | null>(null);
    const [status, setStatus] = useState<AutoUpdateStatusPayload>({ status: 'idle' });
    const [isChecking, setIsChecking] = useState(false);
    const [isDownloading, setIsDownloading] = useState(false);
    const [downloadError, setDownloadError] = useState<string | null>(null);
    const [showRestartConfirm, setShowRestartConfirm] = useState(false);

    useEffect(() => {
        let unsubscribe: (() => void) | undefined;

        const handleStatusUpdate = (payload: AutoUpdateStatusPayload) => {
            setStatus(payload);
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
            // The web (alma-server) and iOS shims report no updater snapshot at all.
            setStatus(info.autoUpdateStatus ?? { status: 'unsupported', detail: t('settings.about.unsupportedHint') });
            // Sync the optimistic isDownloading flag with the persisted
            // snapshot so opening the settings panel mid-download doesn't
            // hide the progress UI until the next event arrives.
            if (info.autoUpdateStatus?.status === 'downloading') {
                setIsDownloading(true);
            } else if (info.autoUpdateStatus?.status === 'update-downloaded') {
                setIsDownloading(false);
            }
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
    // Derived from the main-process snapshot, so it survives the page being
    // closed and reopened between checks.
    const lastChecked = status.checkedAt ? new Date(status.checkedAt) : null;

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
                setStatus({ status: 'unsupported', detail: result.message, triggeredByUser: true, checkedAt: Date.now() });
            } else if (result.status === 'error') {
                setStatus({ status: 'error', detail: result.message, triggeredByUser: true, checkedAt: Date.now() });
            }
        } catch (error) {
            const message = error instanceof Error ? error.message : String(error);
            setStatus({ status: 'error', detail: message, triggeredByUser: true, checkedAt: Date.now() });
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

    const [isRestarting, setIsRestarting] = useState(false);
    useEffect(() => {
        if (status.status === 'error') setIsRestarting(false);
    }, [status.status]);
    const handleRestart = useCallback(() => {
        if (window.almaApp) {
            setIsRestarting(true);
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
                    <CardTitle className="flex items-center gap-2">
                        <ShieldCheck size={17} className="text-emerald-600" />
                        {t('support.entryTitle')}
                    </CardTitle>
                    <CardDescription>{t('support.entryDescription')}</CardDescription>
                </CardHeader>
                <CardContent>
                    <Button variant="outline" onClick={() => setSupportOpen(true)}>
                        {t('support.entryButton')}
                    </Button>
                </CardContent>
            </Card>
            <SupportDialog open={supportOpen} onOpenChange={setSupportOpen} />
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
                    <img
                        src={fable5VerifiedBadge}
                        alt="Fable 5 Verified"
                        title="Fable 5 Verified"
                        draggable={false}
                        className="h-8 w-auto select-none self-start"
                    />
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.version')}</p>
                        <p className="text-xl font-semibold">{appInfo?.version ?? '0.0.0'}</p>
                    </div>
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.statusLabel')}</p>
                        <p className="text-base font-medium">{statusMessage}</p>
                        {(() => {
                            const isActivelyDownloading = status.status === 'downloading' || (isDownloading && status.status !== 'update-downloaded');
                            if (!isActivelyDownloading) return null;
                            const totalBytes = status.total ?? status.totalSize;
                            const transferredBytes = status.transferred ?? 0;
                            const hasDeterminate = totalBytes !== undefined && totalBytes > 0;
                            const percent =
                                hasDeterminate && transferredBytes > 0 ? Math.min(100, (transferredBytes / totalBytes) * 100) : (status.percent ?? 0);
                            const speedLabel = formatSpeed(status.bytesPerSecond);
                            const etaLabel = totalBytes !== undefined ? formatEta(Math.max(0, totalBytes - transferredBytes), status.bytesPerSecond) : null;
                            return (
                                <div className="mt-2 space-y-1">
                                    <div className="h-2 w-full overflow-hidden rounded-full bg-secondary">
                                        {hasDeterminate ? (
                                            <div
                                                className="h-full bg-primary transition-all duration-300"
                                                style={{ width: `${Math.min(100, Math.max(0, percent))}%` }}
                                            />
                                        ) : (
                                            <div className="h-full w-1/3 bg-primary animate-[indeterminate_1.5s_ease-in-out_infinite]" />
                                        )}
                                    </div>
                                    <p className="text-xs text-muted-foreground font-mono">
                                        {hasDeterminate ? (
                                            <>
                                                {percent.toFixed(1)}%{' '}
                                                <span className="ml-1 opacity-80">
                                                    ({formatBytes(transferredBytes)} / {formatBytes(totalBytes)})
                                                </span>
                                                {speedLabel ? <span className="ml-2">· {speedLabel}</span> : null}
                                                {etaLabel ? <span className="ml-2">· ETA {etaLabel}</span> : null}
                                            </>
                                        ) : (
                                            t('updater.downloading')
                                        )}
                                    </p>
                                </div>
                            );
                        })()}
                        {downloadError && <p className="mt-2 text-sm text-destructive">{downloadError}</p>}
                    </div>
                    <div>
                        <p className="text-sm text-muted-foreground">{t('settings.about.lastChecked')}</p>
                        <p className="text-base font-medium">{lastChecked ? lastChecked.toLocaleString() : t('settings.about.never')}</p>
                    </div>
                    {supportsAutoUpdate && (
                        <div className="flex items-center justify-between gap-4 border-t pt-4">
                            <div className="flex-1 text-left">
                                <p className="text-sm font-medium">{t('settings.about.autoDownload')}</p>
                                <p className="mt-1 text-xs text-muted-foreground">{t('settings.about.autoDownloadDesc')}</p>
                            </div>
                            <Switch
                                checked={settings.general.autoDownloadUpdates ?? false}
                                onCheckedChange={checked => onUpdate({ general: { ...settings.general, autoDownloadUpdates: checked } })}
                            />
                        </div>
                    )}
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
                        {isDownloaded && (
                            <Button onClick={() => setShowRestartConfirm(true)} disabled={isRestarting} className="gap-1.5">
                                {isRestarting && <Loader2 className="h-4 w-4 animate-spin" />}
                                {isRestarting ? t('updater.restarting') : t('updater.restartNow')}
                            </Button>
                        )}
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
                    <Button variant="outline" className="w-full" onClick={() => window.systemFile?.openExternal(FEEDBACK_URL)}>
                        {t('settings.about.feedback')}
                    </Button>
                </CardFooter>
            </Card>

            <Card>
                <CardHeader>
                    <CardTitle className="flex items-center gap-2">
                        <svg className="h-5 w-5" viewBox="0 0 24 24" fill="currentColor">
                            <path d="M20.317 4.37a19.791 19.791 0 0 0-4.885-1.515.074.074 0 0 0-.079.037c-.21.375-.444.864-.608 1.25a18.27 18.27 0 0 0-5.487 0 12.64 12.64 0 0 0-.617-1.25.077.077 0 0 0-.079-.037A19.736 19.736 0 0 0 3.677 4.37a.07.07 0 0 0-.032.027C.533 9.046-.32 13.58.099 18.057a.082.082 0 0 0 .031.057 19.9 19.9 0 0 0 5.993 3.03.078.078 0 0 0 .084-.028 14.09 14.09 0 0 0 1.226-1.994.076.076 0 0 0-.041-.106 13.107 13.107 0 0 1-1.872-.892.077.077 0 0 1-.008-.128 10.2 10.2 0 0 0 .372-.292.074.074 0 0 1 .077-.01c3.928 1.793 8.18 1.793 12.062 0a.074.074 0 0 1 .078.01c.12.098.246.198.373.292a.077.077 0 0 1-.006.127 12.299 12.299 0 0 1-1.873.892.077.077 0 0 0-.041.107c.36.698.772 1.362 1.225 1.993a.076.076 0 0 0 .084.028 19.839 19.839 0 0 0 6.002-3.03.077.077 0 0 0 .032-.054c.5-5.177-.838-9.674-3.549-13.66a.061.061 0 0 0-.031-.03zM8.02 15.33c-1.183 0-2.157-1.085-2.157-2.419 0-1.333.956-2.419 2.157-2.419 1.21 0 2.176 1.096 2.157 2.42 0 1.333-.956 2.418-2.157 2.418zm7.975 0c-1.183 0-2.157-1.085-2.157-2.419 0-1.333.955-2.419 2.157-2.419 1.21 0 2.176 1.096 2.157 2.42 0 1.333-.946 2.418-2.157 2.418z" />
                        </svg>
                        {t('settings.about.discord')}
                    </CardTitle>
                    <CardDescription>{t('settings.about.discordDesc')}</CardDescription>
                </CardHeader>
                <CardFooter>
                    <Button variant="outline" className="w-full" onClick={() => window.systemFile?.openExternal(DISCORD_URL)}>
                        {t('settings.about.joinDiscord')}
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
