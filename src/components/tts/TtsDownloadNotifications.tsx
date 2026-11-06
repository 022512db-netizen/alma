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
import i18n from '@/lib/i18n';
import { ttsSpeechApiClient, type SpeechLang, type TtsEngineEvent, type TtsSpeechEvent } from '@/services/ttsSpeechApiClient';
import { engineLabel } from '@/components/settings/speechEngines';

function langLabel(lang: SpeechLang): string {
    return i18n.t(lang === 'zh' ? 'settings.readAloud.voiceChinese' : 'settings.readAloud.voiceEnglish');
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
                    <span className="truncate">{loading ? i18n.t('ttsDownload.loading', { label }) : i18n.t('ttsDownload.downloading', { label })}</span>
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

        // A Read Aloud engine (CosyVoice) installing, often in the background.
        const handleEngine = (event: TtsEngineEvent) => {
            const id = `tts-engine-${event.engine}`;
            const label = engineLabel(event.engine);
            switch (event.type) {
                case 'engine-progress': {
                    const preparing = event.phase === 'runtime';
                    const percent = event.total > 0 ? Math.min(100, Math.floor((event.downloaded / event.total) * 100)) : 0;
                    const detail = preparing
                        ? i18n.t('ttsDownload.starting')
                        : i18n.t('ttsDownload.progress', { downloaded: formatBytes(event.downloaded), total: formatBytes(event.total) });
                    toast(<DownloadToast label={label} percent={percent} detail={detail} loading={false} />, {
                        id,
                        duration: Infinity,
                        className: 'tts-download-toast',
                        style: { width: '320px' },
                    });
                    break;
                }
                case 'engine-ready':
                    toast.success(i18n.t('ttsDownload.ready', { label }), { id, duration: 3000 });
                    break;
                case 'engine-error':
                    toast.error(i18n.t('ttsDownload.failed', { label }), { id, description: event.message, duration: 6000 });
                    break;
                case 'engine-cancelled':
                    toast.dismiss(id);
                    break;
            }
        };

        const handle = (event: TtsSpeechEvent) => {
            if ('engine' in event) {
                handleEngine(event);
                return;
            }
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
                        ? i18n.t('ttsDownload.preparing')
                        : total > 0
                          ? `${i18n.t('ttsDownload.progress', { downloaded: formatBytes(downloaded), total: formatBytes(total) })}${speed ? ` · ${speed}` : ''}`
                          : i18n.t('ttsDownload.starting');
                    toast(<DownloadToast label={label} percent={percent} detail={detail} loading={loading} />, {
                        id,
                        duration: Infinity,
                        className: 'tts-download-toast',
                        style: { width: '320px' },
                    });
                    break;
                }
                case 'model-ready':
                    toast.success(i18n.t('ttsDownload.ready', { label }), { id, duration: 3000 });
                    break;
                case 'model-error':
                    toast.error(i18n.t('ttsDownload.failed', { label }), {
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
