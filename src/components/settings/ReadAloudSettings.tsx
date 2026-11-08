/**
 * Settings card for the on-device "Read Aloud" feature (sherpa-onnx).
 *
 * Controls the two auto-speak toggles (auto-read chat replies, read
 * notifications aloud) and manages the voice models: per-voice Download / Test
 * / Remove. Download progress is surfaced via TtsDownloadNotifications toasts.
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import useSWR from 'swr';
import i18n from '@/lib/i18n';
import { Card } from '@/components/ui/card';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
import { Input } from '@/components/ui/input';
import { Download, Loader2, Play, Square, Trash2, Check, Upload, RotateCcw } from 'lucide-react';
import { AppSettings } from '@/types';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import {
    ttsSpeechApiClient,
    type MlxEngineId,
    type SpeechEngineId,
    type SpeechEngineInfo,
    type SpeechLang,
    type TtsModelStatus,
} from '@/services/ttsSpeechApiClient';
import { engineLabel } from './speechEngines';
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
    labelKey: string;
    sample: string;
}

const VOICES: VoiceDef[] = [
    { lang: 'zh', labelKey: 'settings.readAloud.voiceChinese', sample: '你好，这是一个语音测试。' },
    { lang: 'en', labelKey: 'settings.readAloud.voiceEnglish', sample: 'Hello, this is a voice test.' },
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
    const { data: engines, mutate: refreshEngines } = useSWR(['tts-speech-engines'], () => ttsSpeechApiClient.getEngines(), {
        revalidateOnFocus: false,
        dedupingInterval: 2000,
    });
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
                if ('engine' in event) {
                    if (event.type !== 'engine-progress') {
                        // An engine installed/removed/failed changes which voices can read.
                        void refreshEngines();
                        refreshStatus();
                    } else
                        void refreshEngines(
                            prev =>
                                prev && {
                                    ...prev,
                                    engines: prev.engines.map(e =>
                                        e.id === event.engine
                                            ? { ...e, installing: { phase: event.phase, downloaded: event.downloaded, total: event.total } }
                                            : e
                                    ),
                                },
                            { revalidate: false }
                        );
                    return;
                }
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
    }, [refreshStatus, refreshEngines]);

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
                <h4 className="text-sm font-medium">{i18n.t('settings.readAloud.title')}</h4>
                <p className="text-xs text-muted-foreground">{i18n.t('settings.readAloud.desc')}</p>
            </div>

            {!available && <p className="text-xs text-destructive">{i18n.t('settings.readAloud.notAvailable')}</p>}

            {engines?.supported && (
                <EngineSection
                    engine={engines.engine}
                    engines={engines.engines}
                    locked={!!engines.override}
                    onSelect={engine => {
                        updateTts({ engine });
                        void refreshEngines();
                        refreshStatus();
                    }}
                    onChanged={() => {
                        void refreshEngines();
                        refreshStatus();
                    }}
                />
            )}

            {engines?.supported && (engines.engine === 'cosyvoice2' || engines.engine === 'cosyvoice3') && <ReferenceVoice tts={tts} onChange={updateTts} />}

            <div className="flex items-center justify-between gap-4">
                <div className="space-y-0.5">
                    <div className="text-sm">{i18n.t('settings.readAloud.autoReadReplies')}</div>
                    <div className="text-xs text-muted-foreground">{i18n.t('settings.readAloud.autoReadRepliesDesc')}</div>
                </div>
                <Switch checked={autoReadReplies} disabled={!available} onCheckedChange={v => handleToggle('autoReadReplies', v)} />
            </div>

            <div className="flex items-center justify-between gap-4">
                <div className="space-y-0.5">
                    <div className="text-sm">{i18n.t('settings.readAloud.readNotifications')}</div>
                    <div className="text-xs text-muted-foreground">{i18n.t('settings.readAloud.readNotificationsDesc')}</div>
                </div>
                <Switch checked={readNotifications} disabled={!available} onCheckedChange={v => handleToggle('readNotifications', v)} />
            </div>

            <div className="space-y-2 pt-1">
                <div className="text-xs text-muted-foreground">{i18n.t('settings.readAloud.voices')}</div>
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
        ? i18n.t('settings.readAloud.starting')
        : download.loading
          ? i18n.t('settings.readAloud.preparingVoice')
          : download.total > 0
            ? `${i18n.t('settings.readAloud.downloadOf', { downloaded: formatMB(download.downloaded), total: formatMB(download.total) })}${formatSpeed(download.bytesPerSec) ? ` · ${formatSpeed(download.bytesPerSec)}` : ''}`
            : i18n.t('settings.readAloud.starting');

    return (
        <div className="rounded-md border border-border/50 px-3 py-2">
            <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2 text-sm">
                    <span>{i18n.t(voice.labelKey)}</span>
                    {installed ? (
                        <span className="inline-flex items-center gap-1 rounded-full bg-green-500/15 px-2 py-0.5 text-[11px] text-green-600 dark:text-green-400">
                            <Check className="size-3" /> {i18n.t('settings.readAloud.installed')}
                        </span>
                    ) : (
                        <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] text-muted-foreground">{i18n.t('settings.readAloud.notInstalled')}</span>
                    )}
                </div>
                <div className="flex items-center gap-2">
                    {isDownloading ? (
                        <span className="inline-flex items-center gap-1.5 text-xs tabular-nums text-muted-foreground">
                            <Loader2 className="size-3 animate-spin" />
                            {download ? (download.loading ? i18n.t('settings.readAloud.loading') : `${percent}%`) : i18n.t('settings.readAloud.starting')}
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
                                {testStatus === 'idle' ? i18n.t('settings.readAloud.test') : i18n.t('common.stop')}
                            </Button>
                            <Button
                                size="sm"
                                variant="outline"
                                className="h-7 border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                disabled={removing}
                                onClick={handleRemove}
                                title={i18n.t('settings.readAloud.removeVoice')}
                            >
                                {removing ? <Loader2 className="size-3 animate-spin" /> : <Trash2 className="size-3" />}
                            </Button>
                        </>
                    ) : (
                        <Button size="sm" variant="outline" className="h-7" disabled={!available} onClick={handleDownload}>
                            <Download className="mr-1 size-3" />
                            {i18n.t('settings.readAloud.download')}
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

function EngineSection({
    engine,
    engines,
    locked,
    onSelect,
    onChanged,
}: {
    engine: SpeechEngineId;
    engines: SpeechEngineInfo[];
    /** ALMA_TTS_ENGINE pins the engine. */
    locked: boolean;
    onSelect: (engine: SpeechEngineId) => void;
    onChanged: () => void;
}) {
    // Qwen3-TTS comes from the older local-voice setup; only offer it where it is there.
    const choices: SpeechEngineId[] = [...engines.filter(e => e.installable || e.installed || e.id === engine).map(e => e.id), 'sherpa'];
    const selected = engines.find(e => e.id === engine);

    return (
        <div className="space-y-2">
            <div className="flex items-center justify-between gap-4">
                <div className="text-sm">{i18n.t('settings.readAloud.engine')}</div>
                <Select value={engine} disabled={locked} onValueChange={v => onSelect(v as SpeechEngineId)}>
                    <SelectTrigger className="w-40">
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                        {choices.map(id => (
                            <SelectItem key={id} value={id}>
                                {engineLabel(id)}
                            </SelectItem>
                        ))}
                    </SelectContent>
                </Select>
            </div>
            {selected && <EngineRow info={selected} onChanged={onChanged} />}
        </div>
    );
}

function EngineRow({ info, onChanged }: { info: SpeechEngineInfo; onChanged: () => void }) {
    const [busy, setBusy] = useState(false);
    const testId = `tts-test-engine-${info.id}`;
    const testStatus = useTtsStatus(testId);
    const id: MlxEngineId = info.id;
    const installing = info.installing;
    const percent =
        installing && installing.phase === 'download' && installing.total > 0 ? Math.min(100, Math.floor((installing.downloaded / installing.total) * 100)) : 0;

    const act = async (fn: () => Promise<void>) => {
        setBusy(true);
        try {
            await fn();
        } catch {
            // engine-error events surface failures as toasts
        } finally {
            setBusy(false);
            onChanged();
        }
    };

    return (
        <div className="rounded-md border border-border/50 px-3 py-2">
            <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2 text-sm">
                    <span>{engineLabel(id)}</span>
                    {info.installed ? (
                        <span className="inline-flex items-center gap-1 rounded-full bg-green-500/15 px-2 py-0.5 text-[11px] text-green-600 dark:text-green-400">
                            <Check className="size-3" /> {i18n.t('settings.readAloud.installed')}
                        </span>
                    ) : (
                        <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] text-muted-foreground">
                            {installing ? i18n.t('settings.readAloud.notInstalled') : `~${formatGB(info.approxBytes)}`}
                        </span>
                    )}
                </div>
                <div className="flex items-center gap-2">
                    {installing ? (
                        <>
                            <span className="inline-flex items-center gap-1.5 text-xs tabular-nums text-muted-foreground">
                                <Loader2 className="size-3 animate-spin" />
                                {installing.phase === 'runtime' ? i18n.t('settings.readAloud.starting') : `${percent}%`}
                            </span>
                            <Button
                                size="sm"
                                variant="outline"
                                className="h-7"
                                disabled={busy}
                                onClick={() => act(() => ttsSpeechApiClient.cancelEngineInstall(id))}
                            >
                                {i18n.t('common.cancel')}
                            </Button>
                        </>
                    ) : info.installed ? (
                        <>
                            <Button size="sm" variant="outline" className="h-7" onClick={() => toggleSpeak(testId, ENGINE_SAMPLE)}>
                                {testStatus === 'loading' ? (
                                    <Loader2 className="mr-1 size-3 animate-spin" />
                                ) : testStatus === 'playing' ? (
                                    <Square className="mr-1 size-3" />
                                ) : (
                                    <Play className="mr-1 size-3" />
                                )}
                                {testStatus === 'idle' ? i18n.t('settings.readAloud.test') : i18n.t('common.stop')}
                            </Button>
                            {info.installable && (
                                <Button
                                    size="sm"
                                    variant="outline"
                                    className="h-7 border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                    disabled={busy}
                                    onClick={() =>
                                        act(async () => {
                                            stopSpeaking();
                                            await ttsSpeechApiClient.removeEngine(id);
                                        })
                                    }
                                    title={i18n.t('settings.readAloud.removeVoice')}
                                >
                                    {busy ? <Loader2 className="size-3 animate-spin" /> : <Trash2 className="size-3" />}
                                </Button>
                            )}
                        </>
                    ) : info.installable ? (
                        <Button size="sm" variant="outline" className="h-7" disabled={busy} onClick={() => act(() => ttsSpeechApiClient.installEngine(id))}>
                            <Download className="mr-1 size-3" />
                            {i18n.t('settings.readAloud.download')}
                        </Button>
                    ) : null}
                </div>
            </div>
            {installing && (
                <div className="mt-2 space-y-1">
                    <Progress
                        value={installing.phase === 'runtime' ? 100 : percent}
                        className="h-1.5"
                        indicatorClassName={installing.phase === 'runtime' ? 'animate-pulse' : ''}
                    />
                    {installing.phase === 'download' && installing.total > 0 && (
                        <div className="text-[11px] text-muted-foreground">
                            {i18n.t('settings.readAloud.downloadOf', { downloaded: formatMB(installing.downloaded), total: formatMB(installing.total) })}
                        </div>
                    )}
                </div>
            )}
        </div>
    );
}

const ENGINE_SAMPLE = '你好，我来为你朗读回复。今天的天气不错，适合出去走走。';

const REFERENCE_ACCEPT = '.wav,.mp3,.flac,.ogg,audio/wav,audio/mpeg,audio/flac,audio/ogg';

/**
 * The clip CosyVoice clones. With its transcript it reads zero-shot (closest
 * to the clip); without one, cross-lingual (timbre only).
 */
function ReferenceVoice({ tts, onChange }: { tts: AppSettings['tts']; onChange: (updates: Partial<AppSettings['tts']>) => void }) {
    const inputRef = useRef<HTMLInputElement>(null);
    const [uploading, setUploading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const refAudioPath = tts.cosyvoice?.refAudioPath;
    const savedText = tts.cosyvoice?.refText ?? '';
    const [text, setText] = useState(savedText);
    useEffect(() => setText(savedText), [savedText]);

    const fileName = refAudioPath ? refAudioPath.split(/[\\/]/).pop() : null;

    const handleFile = async (file: File | undefined) => {
        if (!file) return;
        setUploading(true);
        setError(null);
        try {
            const stored = await ttsSpeechApiClient.uploadReferenceVoice(file);
            // A new clip invalidates the old transcript.
            onChange({ cosyvoice: { refAudioPath: stored, refText: '' } });
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setUploading(false);
            if (inputRef.current) inputRef.current.value = '';
        }
    };

    const commitText = () => {
        if (savedText === text.trim()) return;
        onChange({ cosyvoice: { ...tts.cosyvoice, refText: text.trim() } });
    };

    return (
        <div className="space-y-2 rounded-md border border-border/50 px-3 py-2">
            <div className="flex items-center justify-between gap-3">
                <div className="flex min-w-0 items-center gap-2 text-sm">
                    <span className="shrink-0">{i18n.t('settings.readAloud.referenceVoice')}</span>
                    <span className="truncate text-left text-xs text-muted-foreground">{fileName ?? i18n.t('settings.readAloud.referenceDefault')}</span>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                    <input ref={inputRef} type="file" accept={REFERENCE_ACCEPT} className="hidden" onChange={e => handleFile(e.target.files?.[0])} />
                    <Button size="sm" variant="outline" className="h-7" disabled={uploading} onClick={() => inputRef.current?.click()}>
                        {uploading ? <Loader2 className="mr-1 size-3 animate-spin" /> : <Upload className="mr-1 size-3" />}
                        {i18n.t('settings.readAloud.referenceChoose')}
                    </Button>
                    {refAudioPath && (
                        <Button
                            size="icon-xs"
                            variant="outline"
                            title={i18n.t('settings.readAloud.referenceReset')}
                            onClick={() => onChange({ cosyvoice: undefined })}
                        >
                            <RotateCcw className="size-3" />
                        </Button>
                    )}
                </div>
            </div>
            {refAudioPath && (
                <Input
                    value={text}
                    onChange={e => setText(e.target.value)}
                    onBlur={commitText}
                    onKeyDown={e => {
                        if (e.key === 'Enter') commitText();
                    }}
                    placeholder={i18n.t('settings.readAloud.referenceTextPlaceholder')}
                    className="h-8 text-sm"
                />
            )}
            {error && <div className="text-left text-[11px] text-destructive">{error}</div>}
        </div>
    );
}

function formatGB(bytes: number): string {
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(1)} GB`;
}
