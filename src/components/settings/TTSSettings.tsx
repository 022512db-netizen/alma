import { useState, useEffect } from 'react';
import { Card } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
import { AppSettings } from '@/types';
import { Volume2, Check, AlertCircle, Loader2, Download } from 'lucide-react';

interface TTSSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

const ELEVENLABS_VOICES = [
    { id: 'r6qgCCGI7RWKXCagm158', name: 'Chinese Female (Recommended)', lang: 'zh' },
    { id: 'BqljjWyTnrioXPCNkCd4', name: 'Chinese Female 2', lang: 'zh' },
    { id: '21m00Tcm4TlvDq8ikWAM', name: 'Rachel (English)', lang: 'en' },
    { id: 'EXAVITQu4vr4xnSDxMaL', name: 'Bella (English)', lang: 'en' },
];

const OPENAI_VOICES = [
    { id: 'nova', name: 'Nova (Warm, conversational)' },
    { id: 'alloy', name: 'Alloy (Neutral)' },
    { id: 'echo', name: 'Echo (Deep)' },
    { id: 'fable', name: 'Fable (Expressive)' },
    { id: 'onyx', name: 'Onyx (Deep, authoritative)' },
    { id: 'shimmer', name: 'Shimmer (Bright)' },
];

async function getApiBase(): Promise<string> {
    if (typeof window !== 'undefined' && window.apiServer) {
        const info = await window.apiServer.getInfo();
        if (info?.baseURL) return info.baseURL;
    }
    throw new Error('API server not available');
}

function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function formatSpeed(bytesPerSec: number): string {
    if (bytesPerSec < 1024) return `${bytesPerSec.toFixed(0)} B/s`;
    if (bytesPerSec < 1024 * 1024) return `${(bytesPerSec / 1024).toFixed(1)} KB/s`;
    return `${(bytesPerSec / (1024 * 1024)).toFixed(1)} MB/s`;
}

interface SetupEvent {
    status: string;
    message?: string;
    done?: boolean;
    error?: boolean;
    downloaded?: number;
    total?: number;
    speed?: number;
}

interface LocalTtsStatus {
    available: boolean;
    ready: boolean;
    hasPython: boolean;
    hasUv: boolean;
    isAppleSilicon: boolean;
    hasVenv: boolean;
    hasDeps: boolean;
    hasModel: boolean;
    isSettingUp?: boolean;
    setupProgress?: { downloaded: number; total: number; speed: number } | null;
    setupMessage?: string;
    setupError?: string;
}

export function TTSSettings({ settings, onUpdate }: TTSSettingsProps) {
    const tts = settings?.tts || { provider: 'elevenlabs', apiKey: '', voiceId: '' };
    const [testing, setTesting] = useState(false);
    const [testResult, setTestResult] = useState<'success' | 'error' | null>(null);
    const [testError, setTestError] = useState('');

    const [localStatus, setLocalStatus] = useState<LocalTtsStatus | null>(null);
    const [settingUp, setSettingUp] = useState(false);
    const [setupMessage, setSetupMessage] = useState('');
    const [setupError, setSetupError] = useState('');
    const [downloadProgress, setDownloadProgress] = useState<{
        downloaded: number;
        total: number;
        speed: number;
    } | null>(null);

    const refreshLocalStatus = async (): Promise<LocalTtsStatus | null> => {
        try {
            const base = await getApiBase();
            const r = await fetch(`${base}/api/tts/local-status`);
            const data = (await r.json()) as LocalTtsStatus;
            setLocalStatus(data);
            return data;
        } catch {
            setLocalStatus(null);
            return null;
        }
    };

    useEffect(() => {
        if (tts.provider === 'local') {
            refreshLocalStatus();
        }
    }, [tts.provider]);

    // Poll for setup progress while local setup is running.
    const isSettingUp = localStatus?.isSettingUp ?? false;
    const shouldPollSetup = tts.provider === 'local' && (settingUp || isSettingUp);

    useEffect(() => {
        if (!shouldPollSetup) return;

        let cancelled = false;
        const poll = async () => {
            try {
                const base = await getApiBase();
                const r = await fetch(`${base}/api/tts/local-status`);
                const data = (await r.json()) as LocalTtsStatus;
                if (cancelled) return;
                setLocalStatus(data);

                if (data.isSettingUp) {
                    setSettingUp(true);
                    setSetupError('');
                    setSetupMessage(data.setupMessage || 'Downloading model...');
                    if (data.setupProgress && data.setupProgress.total > 0) {
                        setDownloadProgress(data.setupProgress);
                    }
                } else {
                    setSettingUp(false);
                    setDownloadProgress(null);
                    if (data.setupError) {
                        setSetupError(data.setupError);
                    }
                }
            } catch {
                // ignore poll errors
            }
        };

        // Immediately poll once to seed UI, then continue at interval
        poll();
        const interval = setInterval(poll, 1000);

        return () => {
            cancelled = true;
            clearInterval(interval);
        };
    }, [shouldPollSetup, tts.provider]);

    const handleSetupEvent = (data: SetupEvent) => {
        if (data.status === 'downloading' && data.total && data.total > 0) {
            setDownloadProgress({
                downloaded: data.downloaded || 0,
                total: data.total,
                speed: data.speed || 0,
            });
            setSetupMessage('Downloading model...');
        } else if (data.message) {
            setSetupMessage(data.message);
        }
        if (data.error) {
            setSetupError(data.message || 'Setup failed');
        }
        if (data.done) {
            setDownloadProgress(null);
        }
    };

    const runSetup = async () => {
        setSettingUp(true);
        setSetupMessage('Starting setup...');
        setSetupError('');
        setDownloadProgress(null);
        try {
            const base = await getApiBase();
            const resp = await fetch(`${base}/api/tts/setup`, { method: 'POST' });
            if (resp.status === 409) {
                // Already running — refresh status to pick up polling
                await refreshLocalStatus();
                return;
            }
            if (!resp.ok) {
                const text = await resp.text().catch(() => '');
                throw new Error(text || `Setup failed (HTTP ${resp.status})`);
            }
            const reader = resp.body?.getReader();
            if (reader) {
                const decoder = new TextDecoder();
                let buffer = '';
                let chunk = await reader.read();
                while (!chunk.done) {
                    buffer += decoder.decode(chunk.value, { stream: true });
                    const lines = buffer.split('\n');
                    buffer = lines.pop() || '';
                    for (const line of lines) {
                        if (line.startsWith('data: ')) {
                            try {
                                const data = JSON.parse(line.slice(6)) as SetupEvent;
                                handleSetupEvent(data);
                            } catch {
                                // ignore parse errors
                            }
                        }
                    }
                    chunk = await reader.read();
                }

                const tail = buffer.trim();
                if (tail.startsWith('data: ')) {
                    try {
                        const data = JSON.parse(tail.slice(6)) as SetupEvent;
                        handleSetupEvent(data);
                    } catch {
                        // ignore parse errors
                    }
                }
            }
        } catch (err) {
            setSetupError(err instanceof Error ? err.message : 'Setup failed');
        } finally {
            const status = await refreshLocalStatus();
            if (status && !status.isSettingUp) {
                setSettingUp(false);
                setDownloadProgress(null);
            }
        }
    };

    const updateTts = (updates: Partial<typeof tts>) => {
        onUpdate({ tts: { ...tts, ...updates } } as Partial<AppSettings>);
    };

    const testTts = async () => {
        setTesting(true);
        setTestResult(null);
        setTestError('');
        try {
            let resp: Response;
            if (tts.provider === 'elevenlabs') {
                resp = await fetch(`https://api.elevenlabs.io/v1/text-to-speech/${tts.voiceId || 'r6qgCCGI7RWKXCagm158'}`, {
                    method: 'POST',
                    headers: {
                        'xi-api-key': tts.apiKey,
                        'Content-Type': 'application/json',
                    },
                    body: JSON.stringify({
                        text: '你好，这是一条测试语音。',
                        model_id: tts.modelId || 'eleven_multilingual_v2',
                    }),
                });
                if (!resp.ok) {
                    const err = await resp.text();
                    throw new Error(`HTTP ${resp.status}: ${err}`);
                }
            } else {
                // All other providers (local, openai) - use Alma's unified API
                const base = await getApiBase();
                resp = await fetch(`${base}/api/tts/test`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ text: '你好，这是一条测试语音。', voice: tts.voiceId }),
                });
                if (!resp.ok) {
                    const text = await resp.text().catch(() => '');
                    const data = text ? (JSON.parse(text) as { error?: string }) : null;
                    throw new Error(data?.error || text || `HTTP ${resp.status}`);
                }
            }
            const blob = await resp.blob();
            const url = URL.createObjectURL(blob);
            const audio = new Audio(url);
            audio.onended = () => URL.revokeObjectURL(url);
            await audio.play();
            setTestResult('success');
        } catch (err) {
            setTestResult('error');
            setTestError(err instanceof Error ? err.message : 'Unknown error');
        } finally {
            setTesting(false);
        }
    };

    const progressPercent = downloadProgress && downloadProgress.total > 0 ? Math.min(100, (downloadProgress.downloaded / downloadProgress.total) * 100) : 0;

    return (
        <div className="space-y-6">
            <div>
                <h3 className="text-lg font-medium">Text-to-Speech (TTS)</h3>
                <p className="text-sm text-muted-foreground">Configure voice synthesis for Telegram voice replies.</p>
            </div>

            <Card className="p-4 space-y-4">
                {/* Provider Selection */}
                <div className="space-y-2">
                    <label className="text-sm font-medium">Provider</label>
                    <Select value={tts.provider} onValueChange={v => updateTts({ provider: v as 'elevenlabs' | 'openai' | 'local' })}>
                        <SelectTrigger>
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            <SelectItem value="local">Local (Qwen3-TTS)</SelectItem>
                            <SelectItem value="elevenlabs">ElevenLabs</SelectItem>
                            <SelectItem value="openai">OpenAI</SelectItem>
                        </SelectContent>
                    </Select>
                </div>

                {/* Local TTS info */}
                {tts.provider === 'local' && (
                    <div className="space-y-2">
                        <p className="text-sm text-muted-foreground">
                            Uses Qwen3-TTS running locally on Apple Silicon. No API key needed, no internet required. Click &quot;Setup Now&quot; to install
                            dependencies and download the model (~2.2GB).
                        </p>
                        {localStatus && !localStatus.available && (
                            <div className="flex items-center gap-2 text-sm text-destructive">
                                <AlertCircle className="h-4 w-4" />
                                {!localStatus.isAppleSilicon && <span>Requires Apple Silicon Mac (M1/M2/M3/M4).</span>}
                                {localStatus.isAppleSilicon && !localStatus.hasPython && !localStatus.hasUv && (
                                    <span>
                                        Python 3 not found. Install via: <code>brew install python3</code>
                                    </span>
                                )}
                            </div>
                        )}
                        {localStatus && localStatus.isAppleSilicon && !localStatus.hasPython && localStatus.hasUv && (
                            <div className="flex items-center gap-2 text-sm text-blue-600">
                                <AlertCircle className="h-4 w-4" />
                                <span>Python will be automatically installed during setup.</span>
                            </div>
                        )}
                        {localStatus?.available && (!localStatus.ready || localStatus.isSettingUp) && (
                            <div className="space-y-3">
                                {!settingUp && (
                                    <div className="flex items-center gap-2 text-sm text-yellow-600">
                                        <Loader2 className="h-4 w-4" />
                                        <span>
                                            Setup incomplete.{!localStatus.hasVenv && ' Venv not created.'}
                                            {localStatus.hasVenv && !localStatus.hasDeps && ' Dependencies not installed.'}
                                            {!localStatus.hasModel && ' Model not downloaded.'}
                                        </span>
                                    </div>
                                )}
                                <Button onClick={runSetup} disabled={settingUp} variant="outline" size="sm">
                                    {settingUp ? (
                                        <>
                                            <Loader2 className="mr-2 h-4 w-4 animate-spin" /> {downloadProgress ? 'Downloading model...' : setupMessage}
                                        </>
                                    ) : (
                                        <>
                                            <Download className="mr-2 h-4 w-4" /> Setup Now
                                        </>
                                    )}
                                </Button>
                                {settingUp && downloadProgress && (
                                    <div className="space-y-1.5">
                                        <Progress value={progressPercent} className="h-2" />
                                        <div className="flex justify-between text-xs text-muted-foreground">
                                            <span>
                                                {formatBytes(downloadProgress.downloaded)} / {formatBytes(downloadProgress.total)}
                                            </span>
                                            <span>
                                                {progressPercent.toFixed(1)}%{' \u00B7 '}
                                                {formatSpeed(downloadProgress.speed)}
                                            </span>
                                        </div>
                                    </div>
                                )}
                                {setupError && !settingUp && (
                                    <div className="flex items-center gap-2 text-sm text-destructive">
                                        <AlertCircle className="h-4 w-4" />
                                        <span>{setupError}</span>
                                    </div>
                                )}
                            </div>
                        )}
                        {localStatus?.ready && !localStatus.isSettingUp && (
                            <div className="flex items-center gap-2 text-sm text-green-600">
                                <Check className="h-4 w-4" />
                                <span>Ready — local TTS fully set up.</span>
                            </div>
                        )}
                    </div>
                )}

                {/* API Key */}
                {tts.provider !== 'local' && (
                    <div className="space-y-2">
                        <label className="text-sm font-medium">API Key</label>
                        <Input
                            type="password"
                            value={tts.apiKey || ''}
                            onChange={e => updateTts({ apiKey: e.target.value })}
                            placeholder={tts.provider === 'elevenlabs' ? 'sk_...' : 'sk-proj-...'}
                        />
                        <p className="text-xs text-muted-foreground">
                            {tts.provider === 'elevenlabs'
                                ? 'Get your API key from elevenlabs.io/settings'
                                : 'Uses your OpenAI API key. Leave empty to use the default provider key.'}
                        </p>
                    </div>
                )}

                {/* Voice Selection */}
                <div className="space-y-2">
                    <label className="text-sm font-medium">Voice</label>
                    {tts.provider === 'local' ? (
                        <Select value={tts.voiceId || 'vivian'} onValueChange={v => updateTts({ voiceId: v })}>
                            <SelectTrigger>
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="vivian">Vivian (Chinese, Female)</SelectItem>
                                <SelectItem value="serena">Serena (English, Female)</SelectItem>
                                <SelectItem value="ono_anna">Ono Anna (Japanese, Female)</SelectItem>
                                <SelectItem value="sohee">Sohee (Korean, Female)</SelectItem>
                                <SelectItem value="uncle_fu">Uncle Fu (Chinese, Male)</SelectItem>
                                <SelectItem value="ryan">Ryan (English, Male)</SelectItem>
                                <SelectItem value="aiden">Aiden (English, Male)</SelectItem>
                                <SelectItem value="eric">Eric (English, Male)</SelectItem>
                                <SelectItem value="dylan">Dylan (English, Male)</SelectItem>
                            </SelectContent>
                        </Select>
                    ) : tts.provider === 'elevenlabs' ? (
                        <>
                            <Select value={tts.voiceId || 'r6qgCCGI7RWKXCagm158'} onValueChange={v => updateTts({ voiceId: v })}>
                                <SelectTrigger>
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    {ELEVENLABS_VOICES.map(v => (
                                        <SelectItem key={v.id} value={v.id}>
                                            {v.name}
                                        </SelectItem>
                                    ))}
                                </SelectContent>
                            </Select>
                            <div className="space-y-1">
                                <label className="text-xs text-muted-foreground">Or enter a custom Voice ID:</label>
                                <Input
                                    value={tts.voiceId || ''}
                                    onChange={e => updateTts({ voiceId: e.target.value })}
                                    placeholder="Custom voice ID"
                                    className="text-xs"
                                />
                            </div>
                        </>
                    ) : (
                        <Select value={tts.voiceId || 'nova'} onValueChange={v => updateTts({ voiceId: v })}>
                            <SelectTrigger>
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                {OPENAI_VOICES.map(v => (
                                    <SelectItem key={v.id} value={v.id}>
                                        {v.name}
                                    </SelectItem>
                                ))}
                            </SelectContent>
                        </Select>
                    )}
                </div>

                {/* ElevenLabs Model */}
                {tts.provider === 'elevenlabs' && (
                    <div className="space-y-2">
                        <label className="text-sm font-medium">Model</label>
                        <Select value={tts.modelId || 'eleven_multilingual_v2'} onValueChange={v => updateTts({ modelId: v })}>
                            <SelectTrigger>
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="eleven_multilingual_v2">Multilingual v2 (Recommended)</SelectItem>
                                <SelectItem value="eleven_turbo_v2_5">Turbo v2.5 (Faster)</SelectItem>
                                <SelectItem value="eleven_turbo_v2">Turbo v2</SelectItem>
                                <SelectItem value="eleven_monolingual_v1">English v1</SelectItem>
                            </SelectContent>
                        </Select>
                    </div>
                )}

                {/* Test Button */}
                <div className="flex items-center gap-3">
                    <Button onClick={testTts} disabled={testing || (tts.provider !== 'local' && !tts.apiKey)} variant="outline" size="sm">
                        {testing ? (
                            <>
                                <Loader2 className="mr-2 h-4 w-4 animate-spin" /> Testing...
                            </>
                        ) : (
                            <>
                                <Volume2 className="mr-2 h-4 w-4" /> Test Voice
                            </>
                        )}
                    </Button>
                    {testResult === 'success' && (
                        <span className="text-sm text-green-600 flex items-center gap-1">
                            <Check size={14} /> Working!
                        </span>
                    )}
                    {testResult === 'error' && (
                        <span className="text-sm text-red-600 flex items-center gap-1">
                            <AlertCircle size={14} /> {testError || 'Failed'}
                        </span>
                    )}
                </div>
            </Card>
        </div>
    );
}
