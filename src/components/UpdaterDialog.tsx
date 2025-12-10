import { useEffect, useState, useCallback } from 'react';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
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
import { Download, RefreshCw, Sparkles, CheckCircle2, AlertCircle, Loader2 } from 'lucide-react';
import type { AutoUpdateStatusPayload, UpdateInfoPayload } from '@/types';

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
    const [showRestartConfirm, setShowRestartConfirm] = useState(false);

    // Fetch app info and update status on mount
    useEffect(() => {
        let unsubscribe: (() => void) | undefined;

        const bootstrap = async () => {
            if (!window.almaApp) return;
            try {
                const info = await window.almaApp.getInfo();
                setCurrentVersion(info.version);
                setStatus(info.autoUpdateStatus);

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
                        setShowRestartConfirm(true);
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

    const handleRestart = useCallback(() => {
        if (window.almaApp) {
            window.almaApp.quitAndInstall();
        }
    }, []);

    const handleRestartLater = useCallback(() => {
        setShowRestartConfirm(false);
        onOpenChange(false);
    }, [onOpenChange]);

    const newVersion = status?.version || updateInfo?.version;
    const downloadPercent = status?.percent ?? 0;
    const isUpdateAvailable = status?.status === 'update-available';
    const isDownloaded = status?.status === 'update-downloaded';

    // Format bytes to human readable
    const formatBytes = (bytes: number) => {
        if (bytes < 1024) return `${bytes} B`;
        if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
        return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    };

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
        <>
            <Dialog open={open && !showRestartConfirm} onOpenChange={onOpenChange}>
                <DialogContent className="max-w-md">
                    <DialogHeader>
                        <div className="flex items-center gap-3">
                            <div className="flex h-10 w-10 items-center justify-center rounded-full bg-gradient-to-br from-violet-500/20 to-indigo-500/20 dark:from-violet-500/30 dark:to-indigo-500/30">
                                <Sparkles className="h-5 w-5 text-violet-600 dark:text-violet-400" />
                            </div>
                            <div>
                                <DialogTitle className="text-lg">{t('updater.title')}</DialogTitle>
                                <DialogDescription>{t('updater.description')}</DialogDescription>
                            </div>
                        </div>
                    </DialogHeader>

                    <div className="space-y-4 py-2">
                        {/* Version Info */}
                        <div className="flex items-center justify-between rounded-lg bg-muted/50 px-4 py-3">
                            <div className="space-y-1">
                                <p className="text-xs text-muted-foreground">{t('updater.currentVersion')}</p>
                                <p className="font-mono text-sm font-medium">{currentVersion || '—'}</p>
                            </div>
                            <div className="flex items-center gap-2 text-muted-foreground">
                                <RefreshCw className="h-4 w-4" />
                            </div>
                            <div className="space-y-1 text-right">
                                <p className="text-xs text-muted-foreground">{t('updater.latestVersion')}</p>
                                <p className="font-mono text-sm font-medium text-violet-600 dark:text-violet-400">{newVersion || '—'}</p>
                            </div>
                        </div>

                        {/* Changelog */}
                        {releaseNotes && (
                            <div className="space-y-2">
                                <p className="text-sm font-medium text-muted-foreground">{t('updater.changelog')}</p>
                                <div className="max-h-32 overflow-y-auto rounded-lg border border-border/50 bg-muted/30 p-3">
                                    <p className="whitespace-pre-wrap text-sm text-foreground/80">{releaseNotes}</p>
                                </div>
                            </div>
                        )}

                        {/* Download Progress */}
                        {isDownloading && status?.status === 'downloading' && (
                            <div className="space-y-2">
                                <div className="flex items-center justify-between text-sm">
                                    <span className="text-muted-foreground">{t('updater.downloading')}</span>
                                    <span className="font-mono text-xs text-muted-foreground">
                                        {status.transferred && status.total
                                            ? `${formatBytes(status.transferred)} / ${formatBytes(status.total)}`
                                            : `${downloadPercent.toFixed(0)}%`}
                                    </span>
                                </div>
                                <Progress value={downloadPercent} className="h-2" />
                            </div>
                        )}

                        {/* Downloaded State */}
                        {isDownloaded && (
                            <div className="flex items-center gap-2 rounded-lg bg-green-500/10 px-4 py-3 text-green-600 dark:text-green-400">
                                <CheckCircle2 className="h-5 w-5" />
                                <span className="text-sm font-medium">{t('updater.downloadComplete')}</span>
                            </div>
                        )}

                        {/* Error State */}
                        {downloadError && (
                            <div className="flex items-center gap-2 rounded-lg bg-destructive/10 px-4 py-3 text-destructive">
                                <AlertCircle className="h-5 w-5" />
                                <span className="text-sm">{downloadError}</span>
                            </div>
                        )}
                    </div>

                    <DialogFooter>
                        <Button variant="ghost" onClick={() => onOpenChange(false)}>
                            {t('common.cancel')}
                        </Button>
                        {isUpdateAvailable && !isDownloading && !isDownloaded && (
                            <Button onClick={handleDownload} className="gap-2">
                                <Download className="h-4 w-4" />
                                {t('updater.downloadNow')}
                            </Button>
                        )}
                        {isDownloading && (
                            <Button disabled className="gap-2">
                                <Loader2 className="h-4 w-4 animate-spin" />
                                {t('updater.downloading')}
                            </Button>
                        )}
                        {isDownloaded && (
                            <Button onClick={() => setShowRestartConfirm(true)} className="gap-2">
                                <RefreshCw className="h-4 w-4" />
                                {t('updater.restartNow')}
                            </Button>
                        )}
                        {downloadError && (
                            <Button onClick={handleDownload} variant="outline" className="gap-2">
                                <RefreshCw className="h-4 w-4" />
                                {t('updater.retry')}
                            </Button>
                        )}
                    </DialogFooter>
                </DialogContent>
            </Dialog>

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
        </>
    );
}
