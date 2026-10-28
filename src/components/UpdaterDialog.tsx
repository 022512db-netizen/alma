import { useEffect, useState, useCallback } from 'react';
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
import { useI18n } from '@/hooks';
import { Download, CheckCircle2, AlertCircle, Loader2, ArrowRight, RotateCcw, Zap } from 'lucide-react';
import type { AutoUpdateStatusPayload, UpdateInfoPayload } from '@/types';
import Markdown from 'react-markdown';
import { skipUpdateVersion } from '@/lib/updateBadgeSkip';

interface UpdaterDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function UpdaterDialog({ open, onOpenChange }: UpdaterDialogProps) {
    const { t } = useI18n();
    const [currentVersion, setCurrentVersion] = useState<string>('');
    const [status, setStatus] = useState<AutoUpdateStatusPayload | null>(null);
    const [updateInfo, setUpdateInfo] = useState<UpdateInfoPayload | null>(null);
    const [isDownloading, setIsDownloading] = useState(false);
    const [downloadError, setDownloadError] = useState<string | null>(null);

    // Fetch app info and update status on mount
    useEffect(() => {
        let unsubscribe: (() => void) | undefined;

        const bootstrap = async () => {
            if (!window.almaApp) return;
            try {
                const info = await window.almaApp.getInfo();
                setCurrentVersion(info.version);
                setStatus(info.autoUpdateStatus);
                // Sync the optimistic `isDownloading` flag with the persisted
                // status snapshot. Without this, opening the dialog mid-download
                // (status='downloading' from a prior broadcast) would leave
                // isDownloading=false and hide the entire progress section
                // until the next download-progress event arrived — which for
                // sparse differential-download events could be never.
                if (info.autoUpdateStatus?.status === 'downloading') {
                    setIsDownloading(true);
                } else if (info.autoUpdateStatus?.status === 'update-downloaded') {
                    setIsDownloading(false);
                }

                // Fetch detailed update info if available
                const updateInfoResult = await window.almaApp.getUpdateInfo();
                if (updateInfoResult) {
                    setUpdateInfo(updateInfoResult);
                }

                unsubscribe = window.almaApp.onAutoUpdateStatus?.(payload => {
                    setStatus(payload);
                    if (payload.status === 'downloading') {
                        setIsDownloading(true);
                        setDownloadError(null);
                    } else if (payload.status === 'update-downloaded') {
                        setIsDownloading(false);
                    } else if (payload.status === 'error') {
                        setIsDownloading(false);
                        setDownloadError(payload.detail || t('updater.downloadFailed'));
                    }
                });
            } catch (error) {
                console.error('Failed to initialize updater dialog:', error);
            }
        };

        if (open) {
            bootstrap();
        }

        return () => {
            unsubscribe?.();
        };
    }, [open, t]);

    // Refetch update info when dialog opens
    useEffect(() => {
        const fetchUpdateInfo = async () => {
            if (open && window.almaApp) {
                try {
                    const info = await window.almaApp.getUpdateInfo();
                    if (info) {
                        setUpdateInfo(info);
                    }
                } catch (error) {
                    console.error('Failed to fetch update info:', error);
                }
            }
        };
        fetchUpdateInfo();
    }, [open]);

    const handleDownload = useCallback(async () => {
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

    // macOS can take a few seconds to stage the update before quitting; without
    // feedback the button looks dead and gets clicked again.
    const [isRestarting, setIsRestarting] = useState(false);
    useEffect(() => {
        if (status?.status === 'error') setIsRestarting(false);
    }, [status?.status]);
    const handleRestart = useCallback(() => {
        if (window.almaApp) {
            setIsRestarting(true);
            window.almaApp.quitAndInstall();
        }
    }, []);

    const newVersion = status?.version || updateInfo?.version;
    const downloadPercent = status?.percent ?? 0;
    const isUpdateAvailable = status?.status === 'update-available';
    const isDownloaded = status?.status === 'update-downloaded';
    // Source-of-truth for "is a download active". Local `isDownloading` is
    // only an optimistic flag for the click→first-event window; once we have
    // a real status, trust it.
    const isActivelyDownloading = status?.status === 'downloading' || (isDownloading && !isDownloaded);

    // Format bytes to human readable
    const formatBytes = (bytes: number) => {
        if (bytes < 1024) return `${bytes} B`;
        if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
        return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    };

    // Format speed (bytes/sec). Returns null when no rate is available yet
    // so the caller can omit the slot entirely instead of showing "0 B/s".
    const formatSpeed = (bytesPerSecond: number | undefined): string | null => {
        if (!bytesPerSecond || bytesPerSecond <= 0) return null;
        if (bytesPerSecond < 1024) return `${bytesPerSecond.toFixed(0)} B/s`;
        if (bytesPerSecond < 1024 * 1024) return `${(bytesPerSecond / 1024).toFixed(1)} KB/s`;
        return `${(bytesPerSecond / (1024 * 1024)).toFixed(1)} MB/s`;
    };

    // Format ETA. Returns null when we can't compute it (no rate or no
    // remaining bytes known).
    const formatEta = (remainingBytes: number | undefined, bytesPerSecond: number | undefined): string | null => {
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
    };

    // Total bytes: prefer the per-event `total`, fall back to `totalSize`
    // captured at update-available time so the UI shows a meaningful total
    // before the first download-progress event fires.
    const totalBytes = status?.total ?? status?.totalSize;
    const transferredBytes = status?.transferred ?? 0;
    const speedLabel = formatSpeed(status?.bytesPerSecond);
    const etaLabel = totalBytes !== undefined ? formatEta(Math.max(0, totalBytes - transferredBytes), status?.bytesPerSecond) : null;
    // Only render a determinate bar once REAL progress is flowing (bytes or a
    // non-zero percent). If the total is known but no `download-progress` event
    // has reported anything yet — or the provider/download path never reports
    // progress at all (e.g. multi-range differential downloads) — show an honest
    // indeterminate animation instead of a determinate bar frozen at 0%, which
    // reads as a broken / "fake" progress bar.
    const hasRealProgress = transferredBytes > 0 || downloadPercent > 0;
    const hasDeterminateProgress = totalBytes !== undefined && totalBytes > 0 && hasRealProgress;
    const effectivePercent = transferredBytes > 0 && totalBytes ? Math.min(100, (transferredBytes / totalBytes) * 100) : downloadPercent;

    // Format release notes (strip HTML if needed)
    const formatReleaseNotes = (notes: string | null) => {
        if (!notes) return null;
        // Simple HTML strip for basic tags
        return notes
            .replace(/<[^>]+>/g, '')
            .replace(/&nbsp;/g, ' ')
            .replace(/&amp;/g, '&')
            .replace(/&lt;/g, '<')
            .replace(/&gt;/g, '>')
            .trim();
    };

    const releaseNotes = formatReleaseNotes(updateInfo?.releaseNotes || null);

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-md p-0 gap-0 overflow-hidden">
                {/* Header */}
                <div className="px-5 pt-5 pb-4">
                    <h2 className="text-base font-semibold text-foreground">{t('updater.title')}</h2>
                    <p className="text-sm text-muted-foreground mt-0.5">{t('updater.description')}</p>
                </div>

                {/* Version Info */}
                <div className="px-5 pb-4">
                    <div className="flex items-center gap-3">
                        <span className="font-mono text-sm text-muted-foreground">{currentVersion || '—'}</span>
                        <ArrowRight className="h-3.5 w-3.5 text-muted-foreground/50" />
                        <span className="font-mono text-sm font-medium text-foreground">{newVersion || '—'}</span>
                    </div>
                </div>

                {/* Changelog */}
                {releaseNotes && (
                    <div className="px-5 pb-4">
                        <div className="text-xs font-medium text-muted-foreground uppercase tracking-wide mb-2">{t('updater.changelog')}</div>
                        <div className="max-h-40 overflow-y-auto text-sm text-foreground/80 leading-relaxed">
                            <Markdown
                                components={{
                                    h1: () => null,
                                    h2: () => null,
                                    h3: () => null,
                                    p: ({ children }) => <p className="py-0.5">{children}</p>,
                                    ul: ({ children }) => <ul className="list-none space-y-0.5">{children}</ul>,
                                    li: ({ children }) => (
                                        <li className="flex gap-2">
                                            <span className="text-muted-foreground/60">•</span>
                                            <span>{children}</span>
                                        </li>
                                    ),
                                    strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
                                }}
                            >
                                {releaseNotes}
                            </Markdown>
                        </div>
                    </div>
                )}

                {/* Download Progress */}
                {isActivelyDownloading && !isDownloaded && (
                    <div className="px-5 pb-4">
                        <div className="flex items-center justify-between text-xs text-muted-foreground mb-2">
                            <span className="flex items-center gap-1.5">
                                {t('updater.downloading')}
                                {status?.incremental && (
                                    <span className="inline-flex items-center gap-0.5 rounded-sm bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary">
                                        <Zap className="h-2.5 w-2.5" />
                                        {t('updater.incremental')}
                                    </span>
                                )}
                            </span>
                            <span className="font-mono">
                                {totalBytes !== undefined ? `${formatBytes(transferredBytes)} / ${formatBytes(totalBytes)}` : '…'}
                            </span>
                        </div>
                        {hasDeterminateProgress ? (
                            <Progress value={effectivePercent} className="h-1.5" />
                        ) : (
                            <div className="h-1.5 w-full overflow-hidden rounded-full bg-secondary">
                                <div className="h-full w-1/3 bg-primary animate-[indeterminate_1.5s_ease-in-out_infinite]" />
                            </div>
                        )}
                        {/* Speed · ETA row. Each slot independently omits
                            itself when unavailable; the row hides entirely
                            if both are missing so we never render an empty
                            line that jumps in once data arrives. */}
                        {(speedLabel || etaLabel) && (
                            <div className="mt-1.5 flex items-center justify-between text-xs text-muted-foreground font-mono">
                                <span>{speedLabel ?? ''}</span>
                                <span>{etaLabel ? `ETA ${etaLabel}` : ''}</span>
                            </div>
                        )}
                    </div>
                )}

                {/* Downloaded State */}
                {isDownloaded && (
                    <div className="mx-5 mb-4 flex items-center gap-2 rounded-md bg-emerald-500/10 px-3 py-2.5 text-emerald-600 dark:text-emerald-400">
                        <CheckCircle2 className="h-4 w-4" />
                        <span className="text-sm">{t('updater.downloadComplete')}</span>
                    </div>
                )}

                {/* Error State */}
                {downloadError && (
                    <div className="mx-5 mb-4 flex items-center gap-2 rounded-md bg-destructive/10 px-3 py-2.5 text-destructive">
                        <AlertCircle className="h-4 w-4" />
                        <span className="text-sm">{downloadError}</span>
                    </div>
                )}

                {/* Footer */}
                <DialogFooter className="px-5 py-4 gap-2 sm:flex-wrap sm:space-x-0 bg-muted/30 border-t border-border/50">
                    {(isUpdateAvailable || isDownloaded) && !isActivelyDownloading && newVersion && (
                        <Button
                            variant="ghost"
                            size="sm"
                            className="text-muted-foreground sm:mr-auto"
                            onClick={() => {
                                skipUpdateVersion(newVersion);
                                onOpenChange(false);
                            }}
                        >
                            {t('updater.skipVersion')}
                        </Button>
                    )}
                    <Button variant="ghost" size="sm" onClick={() => onOpenChange(false)}>
                        {isDownloaded ? t('updater.restartConfirm.later') : t('common.cancel')}
                    </Button>
                    {isUpdateAvailable && !isActivelyDownloading && !isDownloaded && (
                        <Button size="sm" onClick={handleDownload} className="gap-1.5">
                            <Download className="h-3.5 w-3.5" />
                            {t('updater.downloadNow')}
                            {/* Don't show the full package size here: when a
                                differential download is possible, the actual
                                transfer is far smaller, and the user reads
                                this number as "what I'm about to download".
                                Real progress + size show up once the download
                                starts and we know whether it's differential. */}
                        </Button>
                    )}
                    {isActivelyDownloading && !isDownloaded && (
                        <Button size="sm" disabled className="gap-1.5">
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                            {t('updater.downloading')}
                        </Button>
                    )}
                    {isDownloaded && (
                        <Button size="sm" onClick={handleRestart} disabled={isRestarting} className="gap-1.5">
                            {isRestarting ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <RotateCcw className="h-3.5 w-3.5" />}
                            {isRestarting ? t('updater.restarting') : t('updater.restartNow')}
                        </Button>
                    )}
                    {downloadError && (
                        <Button size="sm" variant="outline" onClick={handleDownload}>
                            {t('updater.retry')}
                        </Button>
                    )}
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
