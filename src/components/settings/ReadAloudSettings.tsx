/**
 * Settings card for the on-device "Read Aloud" feature (sherpa-onnx).
 *
 * Controls the two auto-speak toggles (auto-read chat replies, read
 * notifications aloud) and manages the voice models: per-voice Download / Test
 * / Remove. Download progress is surfaced via TtsDownloadNotifications toasts.
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import { Card } from '@/components/ui/card';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
import { Download, Loader2, Play, Square, Trash2, Check } from 'lucide-react';
import { AppSettings } from '@/types';
import { ttsSpeechApiClient, type SpeechLang, type TtsModelStatus } from '@/services/ttsSpeechApiClient';
import { useTtsStatus, toggleSpeak, stopSpeaking } from '@/lib/ttsPlayer';

interface DownloadState {
    downloaded: number;
    total: number;
    bytesPerSec: number;
    loading: boolean; // 100% downloaded, loading the model
}

function formatMB(bytes: number): string {
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function formatSpeed(bytesPerSec: number): string {
    if (!bytesPerSec || bytesPerSec <= 0) return '';
    if (bytesPerSec < 1024 * 1024) return `${(bytesPerSec / 1024).toFixed(0)} KB/s`;
    return `${(bytesPerSec / (1024 * 1024)).toFixed(1)} MB/s`;
}

interface ReadAloudSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

interface VoiceDef {
    lang: SpeechLang;
    label: string;
    sample: string;
}

const VOICES: VoiceDef[] = [
    { lang: 'zh', label: 'Chinese', sample: '你好，这是一个语音测试。' },
    { lang: 'en', label: 'English', sample: 'Hello, this is a voice test.' },
];

function defaultLang(language: string | undefined): SpeechLang {
    return language && language.startsWith('zh') ? 'zh' : 'en';
}

export function ReadAloudSettings({ settings, onUpdate }: ReadAloudSettingsProps) {
    const tts = settings?.tts || { provider: 'elevenlabs', apiKey: '', voiceId: '' };
    const autoReadReplies = tts.autoReadReplies ?? false;
    const readNotifications = tts.readNotifications ?? false;
    const lang = defaultLang(settings?.general?.language);

    const [status, setStatus] = useState<TtsModelStatus | null>(null);
    const [progress, setProgress] = useState<Partial<Record<SpeechLang, DownloadState>>>({});
    const mountedRef = useRef(true);

    const refreshStatus = useCallback(() => {
        ttsSpeechApiClient
            .getModelStatus()
            .then(s => {
                if (mountedRef.current) setStatus(s);
            })
            .catch(() => {});
    }, []);

    useEffect(() => {
        mountedRef.current = true;
        refreshStatus();
        let unsubscribe: (() => void) | undefined;
        ttsSpeechApiClient
            .subscribeEvents(event => {
                if (!mountedRef.current) return;
                if (event.type === 'download-progress') {
                    const total = event.total ?? 0;
                    const downloaded = event.downloaded ?? 0;
                    setProgress(p => ({
                        ...p,
                        [event.lang]: {
                            downloaded,
                            total,
                            bytesPerSec: event.bytesPerSec ?? 0,
                            loading: total > 0 && downloaded >= total,
                        },
                    }));
                } else if (event.type === 'model-ready' || event.type === 'model-error' || event.type === 'model-cancelled') {
                    setProgress(p => {
                        const next = { ...p };
                        delete next[event.lang];
                        return next;
                    });
                    refreshStatus();
                }
            })
            .then(off => {
                if (!mountedRef.current) off();
                else unsubscribe = off;
            })
            .catch(() => {});
        return () => {
            mountedRef.current = false;
            unsubscribe?.();
            stopSpeaking();
        };
    }, [refreshStatus]);

    const updateTts = (updates: Partial<AppSettings['tts']>) => {
        onUpdate({ tts: { ...tts, ...updates } } as Partial<AppSettings>);
    };

    const handleToggle = (key: 'autoReadReplies' | 'readNotifications', value: boolean) => {
        updateTts({ [key]: value });
        if (value) {
            // Proactively fetch the default voice so the first read isn't
            // blocked on a silent multi-hundred-MB download.
            ttsSpeechApiClient
                .ensureModel(lang)
                .then(refreshStatus)
                .catch(() => {});
        }
    };

    const available = status?.available ?? true;

    return (
        <Card className="p-4 space-y-4">
            <div>
                <h4 className="text-sm font-medium">Read Aloud (on-device)</h4>
                <p className="text-xs text-muted-foreground">
                    A private, on-device voice reads replies and notifications. The voice (~160–320 MB) downloads the first time you turn one of these on, or
                    you can download and test the voices below.
                </p>
            </div>

            {!available && <p className="text-xs text-destructive">On-device speech is not available on this platform.</p>}

            <div className="flex items-center justify-between gap-4">
                <div className="space-y-0.5">
                    <div className="text-sm">Auto-read chat replies</div>
                    <div className="text-xs text-muted-foreground">Speak each assistant reply when it finishes.</div>
                </div>
                <Switch checked={autoReadReplies} disabled={!available} onCheckedChange={v => handleToggle('autoReadReplies', v)} />
            </div>

            <div className="flex items-center justify-between gap-4">
                <div className="space-y-0.5">
                    <div className="text-sm">Read notifications aloud</div>
                    <div className="text-xs text-muted-foreground">Speak background notifications as they arrive.</div>
                </div>
                <Switch checked={readNotifications} disabled={!available} onCheckedChange={v => handleToggle('readNotifications', v)} />
            </div>

            <div className="space-y-2 pt-1">
                <div className="text-xs text-muted-foreground">Voices</div>
                {VOICES.map(v => (
                    <VoiceRow
                        key={v.lang}
                        voice={v}
                        installed={v.lang === 'zh' ? !!status?.zh : !!status?.en}
                        available={available}
                        download={progress[v.lang]}
                        onChanged={refreshStatus}
                    />
                ))}
            </div>
        </Card>
    );
}

function VoiceRow({
    voice,
    installed,
    available,
    download,
    onChanged,
}: {
    voice: VoiceDef;
    installed: boolean;
    available: boolean;
    download?: DownloadState;
    onChanged: () => void;
}) {
    const [requested, setRequested] = useState(false);
    const [removing, setRemoving] = useState(false);
    const testId = `tts-test-${voice.lang}`;
    const testStatus = useTtsStatus(testId);

    // Downloading if the backend is reporting progress for this lang, or the
    // user just clicked Download and we're awaiting the first progress event.
    const isDownloading = !!download || requested;

    const handleDownload = async () => {
        setRequested(true);
        try {
            await ttsSpeechApiClient.ensureModel(voice.lang);
        } catch {
            // surfaced inline below
        } finally {
            setRequested(false);
            onChanged();
        }
    };

    const handleRemove = async () => {
        setRemoving(true);
        try {
            stopSpeaking();
            await ttsSpeechApiClient.deleteModel(voice.lang);
        } catch {
            // ignore
        } finally {
            setRemoving(false);
            onChanged();
        }
    };

    const percent = download && download.total > 0 ? Math.min(100, Math.floor((download.downloaded / download.total) * 100)) : 0;
    const detail = !download
        ? 'Starting…'
        : download.loading
          ? 'Preparing the voice for first use…'
          : download.total > 0
            ? `${formatMB(download.downloaded)} of ${formatMB(download.total)}${formatSpeed(download.bytesPerSec) ? ` · ${formatSpeed(download.bytesPerSec)}` : ''}`
            : 'Starting…';

    return (
        <div className="rounded-md border border-border/50 px-3 py-2">
            <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2 text-sm">
                    <span>{voice.label}</span>
                    {installed ? (
                        <span className="inline-flex items-center gap-1 rounded-full bg-green-500/15 px-2 py-0.5 text-[11px] text-green-600 dark:text-green-400">
                            <Check className="size-3" /> Installed
                        </span>
                    ) : (
                        <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] text-muted-foreground">Not installed</span>
                    )}
                </div>
                <div className="flex items-center gap-2">
                    {isDownloading ? (
                        <span className="inline-flex items-center gap-1.5 text-xs tabular-nums text-muted-foreground">
                            <Loader2 className="size-3 animate-spin" />
                            {download ? (download.loading ? 'Loading…' : `${percent}%`) : 'Starting…'}
                        </span>
                    ) : installed ? (
                        <>
                            <Button size="sm" variant="outline" className="h-7" disabled={!available} onClick={() => toggleSpeak(testId, voice.sample)}>
                                {testStatus === 'loading' ? (
                                    <Loader2 className="mr-1 size-3 animate-spin" />
                                ) : testStatus === 'playing' ? (
                                    <Square className="mr-1 size-3" />
                                ) : (
                                    <Play className="mr-1 size-3" />
                                )}
                                {testStatus === 'idle' ? 'Test' : 'Stop'}
                            </Button>
                            <Button
                                size="sm"
                                variant="outline"
                                className="h-7 border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                disabled={removing}
                                onClick={handleRemove}
                                title="Remove this voice"
                            >
                                {removing ? <Loader2 className="size-3 animate-spin" /> : <Trash2 className="size-3" />}
                            </Button>
                        </>
                    ) : (
                        <Button size="sm" variant="outline" className="h-7" disabled={!available} onClick={handleDownload}>
                            <Download className="mr-1 size-3" />
                            Download
                        </Button>
                    )}
                </div>
            </div>

            {isDownloading && (
                <div className="mt-2 space-y-1">
                    <Progress value={download?.loading ? 100 : percent} className="h-1.5" indicatorClassName={download?.loading ? 'animate-pulse' : ''} />
                    <div className="text-[11px] text-muted-foreground">{detail}</div>
                </div>
            )}
        </div>
    );
}
