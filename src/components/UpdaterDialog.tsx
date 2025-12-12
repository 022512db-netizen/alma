import { useEffect, useState, useCallback, ReactNode } from 'react';
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog';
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
import { Download, CheckCircle2, AlertCircle, Loader2, ArrowRight } from 'lucide-react';
import type { AutoUpdateStatusPayload, UpdateInfoPayload } from '@/types';

// Simple inline markdown parser for bold text
function parseInlineMarkdown(text: string): ReactNode[] {
    const parts: ReactNode[] = [];
    const regex = /\*\*(.+?)\*\*/g;
    let lastIndex = 0;
    let match;

    while ((match = regex.exec(text)) !== null) {
        // Add text before the match
        if (match.index > lastIndex) {
            parts.push(text.slice(lastIndex, match.index));
        }
        // Add the bold text
        parts.push(<strong key={match.index}>{match[1]}</strong>);
        lastIndex = regex.lastIndex;
    }

    // Add remaining text after last match
    if (lastIndex < text.length) {
        parts.push(text.slice(lastIndex));
    }

    return parts.length > 0 ? parts : [text];
}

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
                <DialogContent className="max-w-sm p-0 gap-0 overflow-hidden">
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
                                {releaseNotes.split('\n').map((line, i) => {
                                    const trimmed = line.trim();
                                    if (!trimmed) return null;
                                    if (trimmed.startsWith('##')) {
                                        return null; // Skip markdown headers
                                    }
                                    if (trimmed.startsWith('-')) {
                                        return (
                                            <div key={i} className="flex gap-2 py-0.5">
                                                <span className="text-muted-foreground/60">•</span>
                                                <span>{parseInlineMarkdown(trimmed.slice(1).trim())}</span>
                                            </div>
                                        );
                                    }
                                    return (
                                        <p key={i} className="py-0.5">
                                            {parseInlineMarkdown(trimmed)}
                                        </p>
                                    );
                                })}
                            </div>
                        </div>
                    )}

                    {/* Download Progress */}
                    {isDownloading && status?.status === 'downloading' && (
                        <div className="px-5 pb-4">
                            <div className="flex items-center justify-between text-xs text-muted-foreground mb-2">
                                <span>{t('updater.downloading')}</span>
                                <span className="font-mono">
                                    {status.transferred && status.total
                                        ? `${formatBytes(status.transferred)} / ${formatBytes(status.total)}`
                                        : `${downloadPercent.toFixed(0)}%`}
                                </span>
                            </div>
                            <Progress value={downloadPercent} className="h-1.5" />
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
                    <DialogFooter className="px-5 py-4 bg-muted/30 border-t border-border/50">
                        <Button variant="ghost" size="sm" onClick={() => onOpenChange(false)}>
                            {t('common.cancel')}
                        </Button>
                        {isUpdateAvailable && !isDownloading && !isDownloaded && (
                            <Button size="sm" onClick={handleDownload} className="gap-1.5">
                                <Download className="h-3.5 w-3.5" />
                                {t('updater.downloadNow')}
                            </Button>
                        )}
                        {isDownloading && (
                            <Button size="sm" disabled className="gap-1.5">
                                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                                {t('updater.downloading')}
                            </Button>
                        )}
                        {isDownloaded && (
                            <Button size="sm" onClick={() => setShowRestartConfirm(true)}>
                                {t('updater.restartNow')}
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
