/**
 * Subscribes to on-device TTS model download events (SSE) and surfaces them as
 * sonner toasts with a live progress bar, speed and byte counts: per-language
 * download progress, "loading", ready, and error.
 *
 * Mount once near the app root (the <Toaster/> is already in the provider tree).
 */

import { useEffect } from 'react';
import { toast } from 'sonner';
import { Loader2 } from 'lucide-react';
import { Progress } from '@/components/ui/progress';
import { ttsSpeechApiClient, type SpeechLang, type TtsDownloadEvent } from '@/services/ttsSpeechApiClient';

function langLabel(lang: SpeechLang): string {
    return lang === 'zh' ? 'Chinese' : 'English';
}

function formatBytes(bytes: number): string {
    if (!bytes || bytes < 0) return '0 MB';
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function formatSpeed(bytesPerSec: number): string {
    if (!bytesPerSec || bytesPerSec <= 0) return '';
    if (bytesPerSec < 1024 * 1024) return `${(bytesPerSec / 1024).toFixed(0)} KB/s`;
    return `${(bytesPerSec / (1024 * 1024)).toFixed(1)} MB/s`;
}

interface DownloadToastProps {
    label: string;
    percent: number;
    detail: string;
    loading: boolean;
}

function DownloadToast({ label, percent, detail, loading }: DownloadToastProps) {
    return (
        <div className="flex w-full flex-col gap-2">
            <div className="flex w-full items-center justify-between gap-3 text-sm font-medium">
                <span className="flex min-w-0 items-center gap-2">
                    <Loader2 className="size-3.5 shrink-0 animate-spin text-primary" />
                    <span className="truncate">{loading ? `Loading ${label} voice…` : `Downloading ${label} voice`}</span>
                </span>
                {!loading && <span className="shrink-0 tabular-nums text-xs text-muted-foreground">{percent}%</span>}
            </div>
            <Progress value={loading ? 100 : percent} className="h-1.5" indicatorClassName={loading ? 'animate-pulse' : ''} />
            <div className="text-left text-xs text-muted-foreground">{detail}</div>
        </div>
    );
}

export function TtsDownloadNotifications() {
    useEffect(() => {
        let unsubscribe: (() => void) | undefined;
        let cancelled = false;

        const toastIdFor = (lang: SpeechLang) => `tts-model-download-${lang}`;

        const handle = (event: TtsDownloadEvent) => {
            const lang = event.lang;
            const id = toastIdFor(lang);
            const label = langLabel(lang);

            switch (event.type) {
                case 'download-progress': {
                    const total = event.total ?? 0;
                    const downloaded = event.downloaded ?? 0;
                    const loading = total > 0 && downloaded >= total;
                    const percent = total > 0 ? Math.min(100, Math.floor((downloaded / total) * 100)) : 0;
                    const speed = formatSpeed(event.bytesPerSec ?? 0);
                    const detail = loading
                        ? 'Preparing the voice for first use…'
                        : total > 0
                          ? `${formatBytes(downloaded)} of ${formatBytes(total)}${speed ? ` · ${speed}` : ''}`
                          : 'Starting…';
                    toast(<DownloadToast label={label} percent={percent} detail={detail} loading={loading} />, {
                        id,
                        duration: Infinity,
                        className: 'tts-download-toast',
                        style: { width: '320px' },
                    });
                    break;
                }
                case 'model-ready':
                    toast.success(`${label} voice is ready`, { id, duration: 3000 });
                    break;
                case 'model-error':
                    toast.error(`${label} voice download failed`, {
                        id,
                        description: event.message,
                        duration: 6000,
                    });
                    break;
                case 'model-cancelled':
                    toast.dismiss(id);
                    break;
            }
        };

        ttsSpeechApiClient
            .subscribeEvents(event => {
                if (!cancelled) handle(event);
            })
            .then(off => {
                if (cancelled) {
                    off();
                } else {
                    unsubscribe = off;
                }
            })
            .catch(() => {});

        return () => {
            cancelled = true;
            unsubscribe?.();
        };
    }, []);

    return null;
}
