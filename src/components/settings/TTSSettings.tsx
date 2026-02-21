import { useState, useEffect } from 'react';
import { Card } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/types';
import { Volume2, Check, AlertCircle, Loader2 } from 'lucide-react';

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

export function TTSSettings({ settings, onUpdate }: TTSSettingsProps) {
    const tts = settings?.tts || { provider: 'elevenlabs', apiKey: '', voiceId: '' };
    const [testing, setTesting] = useState(false);
    const [testResult, setTestResult] = useState<'success' | 'error' | null>(null);
    const [testError, setTestError] = useState('');

    const [localStatus, setLocalStatus] = useState<{
        available: boolean;
        ready: boolean;
        hasPython: boolean;
        isAppleSilicon: boolean;
        hasVenv: boolean;
        hasModel: boolean;
    } | null>(null);

    useEffect(() => {
        if (tts.provider === 'local') {
            getApiBase()
                .then(base =>
                    fetch(`${base}/api/tts/local-status`)
                        .then(r => r.json())
                        .then(setLocalStatus)
                        .catch(() => setLocalStatus(null))
                )
                .catch(() => setLocalStatus(null));
        }
    }, [tts.provider]);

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
                            Uses Qwen3-TTS running locally on Apple Silicon. No API key needed, no internet required. Model auto-downloads on first use
                            (~2.2GB). Tip: you can run <code>alma tts setup</code> in Terminal to pre-download the model and set up the Python environment
                            (recommended).
                        </p>
                        {localStatus && !localStatus.available && (
                            <div className="flex items-center gap-2 text-sm text-destructive">
                                <AlertCircle className="h-4 w-4" />
                                {!localStatus.isAppleSilicon && <span>Requires Apple Silicon Mac (M1/M2/M3/M4).</span>}
                                {localStatus.isAppleSilicon && !localStatus.hasPython && (
                                    <span>
                                        Python 3 not found. Install via: <code>brew install python3</code>
                                    </span>
                                )}
                            </div>
                        )}
                        {localStatus?.available && !localStatus.ready && (
                            <div className="flex items-center gap-2 text-sm text-yellow-600">
                                <Loader2 className="h-4 w-4" />
                                <span>
                                    Setup incomplete.{!localStatus.hasVenv && ' Venv not created.'}
                                    {!localStatus.hasModel && ' Model not downloaded.'} Will auto-setup on first use.
                                </span>
                            </div>
                        )}
                        {localStatus?.ready && (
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
