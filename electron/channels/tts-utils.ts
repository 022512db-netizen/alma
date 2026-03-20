/**
 * Shared TTS (Text-to-Speech) utilities used by Discord, Telegram, and Feishu bridges.
 */

import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { execFileSync, execSync } from 'child_process';
import { databaseService } from '../database-sqlite';

export interface TtsSettings {
    enabled: boolean;
    provider: 'openai' | 'elevenlabs' | 'local';
    apiKey: string;
    voiceId?: string;
    modelId?: string;
}

function debugLog(msg: string, ...args: unknown[]) {
    const line = `${new Date().toISOString()} ${msg} ${args.map(a => (typeof a === 'object' ? JSON.stringify(a) : String(a))).join(' ')}\n`;
    try {
        fs.appendFileSync('/tmp/alma-tts-debug.log', line);
    } catch {
        /* */
    }
}

/** Get OpenAI API key from providers database */
export function getOpenAIApiKey(): string | null {
    try {
        const providers = databaseService.getEnabledProviders();
        const openaiProviders = providers.filter((p: Record<string, unknown>) => p.type === 'openai' && p.apiKey && p.apiKey !== 'dummy');
        const realOpenai = openaiProviders.find((p: Record<string, unknown>) => !p.baseURL);
        return (realOpenai?.apiKey as string) || (openaiProviders[0]?.apiKey as string) || null;
    } catch {
        return null;
    }
}

/** Build env with proxy settings for subprocess */
export function getProxyEnv(): NodeJS.ProcessEnv {
    const env: NodeJS.ProcessEnv = { ...process.env };
    try {
        const settingsRow = databaseService.getSettings();
        if (settingsRow) {
            const settings = JSON.parse(settingsRow.settingsData);
            const proxy = settings?.network?.proxy;
            if (proxy) {
                env.HTTP_PROXY = proxy;
                env.HTTPS_PROXY = proxy;
                env.http_proxy = proxy;
                env.https_proxy = proxy;
            }
        }
    } catch {
        /* */
    }
    return env;
}

/**
 * Determine whether to send a voice reply based on tts.auto setting.
 * - "always": always send voice reply
 * - "inbound": only when user sent a voice message
 * - "smart": let AI decide
 * - "off" or unset: never (unless isVoiceInput for backward compat)
 */
export function shouldSendVoiceReply(isVoiceInput?: boolean): boolean | 'smart' {
    try {
        const settingsRow = databaseService.getSettings();
        const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
        const ttsAuto = settings?.tts?.auto;

        if (ttsAuto === 'always') return true;
        if (ttsAuto === 'off') return false;
        if (ttsAuto === 'inbound') return !!isVoiceInput;
        if (ttsAuto === 'smart') return 'smart';

        // Default (no setting): voice reply only on voice input (backward compat)
        return !!isVoiceInput;
    } catch {
        return !!isVoiceInput;
    }
}

/**
 * AI-driven decision: should this reply be sent as voice?
 */
export async function shouldSendVoiceSmart(replyText: string, isVoiceInput: boolean, isGroupChat: boolean, recentContextLines?: string): Promise<boolean> {
    if (isVoiceInput) return true;

    try {
        const { getEffectiveToolModel } = await import('../tool-model');
        const { parseModelString } = await import('../model-utils');
        const { getAIModelByProviderId } = await import('../ai-model');

        const toolModelResult = await getEffectiveToolModel();
        if (!toolModelResult.model) return false;
        const parsed = parseModelString(toolModelResult.model);
        if (!parsed) return false;
        const aiModel = getAIModelByProviderId(parsed.providerId, parsed.modelId);
        if (!aiModel) return false;

        const { generateText } = await import('ai');

        const result = await generateText({
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            model: aiModel as any,
            system:
                'You decide if an AI chat reply should be sent as a VOICE message or TEXT. Answer ONLY "VOICE" or "TEXT".\n\n' +
                'Choose VOICE when:\n' +
                '- The reply is short and emotional (greetings, reactions, exclamations)\n' +
                '- The reply is playful, funny, or warm\n' +
                '- Someone just sent a voice message (always reply voice)\n' +
                '- The reply is a short casual chat message (1-2 sentences)\n' +
                '- It would feel more natural spoken than typed\n\n' +
                'Choose TEXT when:\n' +
                '- The reply contains code, links, commands, or technical content\n' +
                '- The reply is long (>3 sentences) or complex\n' +
                '- The reply contains structured information (lists, steps)\n' +
                '- The reply is a formal or informational answer\n' +
                '- Reading is more practical than listening\n\n' +
                'In group chats, lean slightly towards TEXT unless the reply is clearly better as voice.\n' +
                'In private chats, be more willing to use voice for casual conversation.',
            prompt: `${isGroupChat ? 'Group chat' : 'Private chat'}. ${isVoiceInput ? 'User sent VOICE.' : 'User sent text.'}\n${recentContextLines ? `Recent context:\n${recentContextLines}\n\n` : ''}Alma's reply: "${replyText.substring(0, 200)}"\n\nVOICE or TEXT?`,
            maxOutputTokens: 8,
        });

        const answer = result.text.trim().toUpperCase();
        const shouldVoice = answer.startsWith('VOICE');
        debugLog(`[TTS] Smart decision: "${replyText.substring(0, 50)}..." → ${answer} → ${shouldVoice}`);
        return shouldVoice;
    } catch (err) {
        debugLog('[TTS] Smart decision error:', err instanceof Error ? err.message : err);
        return isVoiceInput;
    }
}

/** Read TTS provider settings from database */
export function getTtsSettings(): TtsSettings | null {
    try {
        const settingsRow = databaseService.getSettings();
        const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
        const tts = settings?.tts;
        const configuredProvider = tts?.provider;

        if (configuredProvider === 'local' || configuredProvider === 'qwen') {
            return { enabled: true, provider: 'local', apiKey: '', voiceId: tts?.voiceId || 'serena' };
        }
        if (configuredProvider === 'elevenlabs' && tts?.apiKey) {
            return {
                enabled: true,
                provider: 'elevenlabs',
                apiKey: tts.apiKey,
                voiceId: tts.voiceId || 'r6qgCCGI7RWKXCagm158',
                modelId: tts.modelId || 'eleven_multilingual_v2',
            };
        }
        if (configuredProvider === 'openai') {
            const openaiKey = getOpenAIApiKey();
            if (openaiKey) {
                return { enabled: true, provider: 'openai', apiKey: openaiKey, voiceId: tts?.voiceId || 'alloy' };
            }
        }

        // No explicit provider configured — auto-detect fallback chain
        if (tts?.provider === 'elevenlabs' && tts?.apiKey) {
            return {
                enabled: true,
                provider: 'elevenlabs',
                apiKey: tts.apiKey,
                voiceId: tts.voiceId || 'r6qgCCGI7RWKXCagm158',
                modelId: tts.modelId || 'eleven_multilingual_v2',
            };
        }
        const openaiKey = getOpenAIApiKey();
        if (openaiKey) {
            return { enabled: true, provider: 'openai', apiKey: openaiKey, voiceId: tts?.voiceId || 'alloy' };
        }
        const ttsDir = path.join(os.homedir(), '.config', 'alma', 'tts');
        if (fs.existsSync(path.join(ttsDir, 'tts_cli.py'))) {
            return { enabled: true, provider: 'local', apiKey: '', voiceId: 'serena' };
        }
        return null;
    } catch {
        return null;
    }
}

/** Convert audio buffer to OGG/Opus format using ffmpeg */
export async function convertToOpus(inputBuffer: Buffer): Promise<Buffer> {
    const id = Math.random().toString(36).slice(2, 10);
    const tmpIn = `/tmp/alma-tts-in-${id}.mp3`;
    const tmpOut = `/tmp/alma-tts-out-${id}.ogg`;

    fs.writeFileSync(tmpIn, inputBuffer);
    try {
        execSync(`ffmpeg -y -i "${tmpIn}" -c:a libopus -b:a 64k -ar 48000 -ac 1 "${tmpOut}"`, {
            stdio: 'pipe',
            timeout: 15000,
        });
        return fs.readFileSync(tmpOut);
    } finally {
        try {
            fs.unlinkSync(tmpIn);
        } catch {
            /* */
        }
        try {
            fs.unlinkSync(tmpOut);
        } catch {
            /* */
        }
    }
}

/** ElevenLabs TTS */
async function elevenLabsTts(text: string, settings: TtsSettings): Promise<Buffer | null> {
    const voiceId = settings.voiceId || 'r6qgCCGI7RWKXCagm158';
    const resp = await fetch(`https://api.elevenlabs.io/v1/text-to-speech/${voiceId}`, {
        method: 'POST',
        headers: {
            'xi-api-key': settings.apiKey,
            'Content-Type': 'application/json',
        },
        body: JSON.stringify({
            text,
            model_id: settings.modelId || 'eleven_multilingual_v2',
            output_format: 'mp3_44100_128',
        }),
    });
    if (!resp.ok) {
        debugLog('[TTS] ElevenLabs error:', resp.status);
        return null;
    }
    const mp3Buffer = Buffer.from(await resp.arrayBuffer());
    try {
        return await convertToOpus(mp3Buffer);
    } catch (err) {
        debugLog('[TTS] MP3→Opus conversion failed, returning MP3:', err);
        return mp3Buffer;
    }
}

/** OpenAI TTS */
async function openaiTts(text: string, settings: TtsSettings): Promise<Buffer | null> {
    const resp = await fetch('https://api.openai.com/v1/audio/speech', {
        method: 'POST',
        headers: {
            Authorization: `Bearer ${settings.apiKey}`,
            'Content-Type': 'application/json',
        },
        body: JSON.stringify({
            model: 'tts-1',
            input: text,
            voice: settings.voiceId || 'alloy',
            response_format: 'opus',
        }),
    });
    if (!resp.ok) {
        debugLog('[TTS] OpenAI error:', resp.status);
        return null;
    }
    return Buffer.from(await resp.arrayBuffer());
}

/** Copy bundled TTS scripts to user config dir */
function setupLocalTts(ttsDir: string): void {
    fs.mkdirSync(ttsDir, { recursive: true });
    const possibleBundledDirs = [
        path.join(process.resourcesPath || '', 'tts'),
        path.join(__dirname, '..', 'tts'),
        path.join(__dirname, '..', '..', 'electron', 'tts'),
        path.join(__dirname, '..', '..', 'resources', 'tts'),
    ];
    let bundledDir: string | null = null;
    for (const dir of possibleBundledDirs) {
        if (fs.existsSync(path.join(dir, 'tts_cli.py'))) {
            bundledDir = dir;
            break;
        }
    }
    if (!bundledDir) throw new Error('Bundled TTS scripts not found');
    for (const file of ['tts_cli.py', 'main.py', 'requirements.txt']) {
        const src = path.join(bundledDir, file);
        const dst = path.join(ttsDir, file);
        if (fs.existsSync(src) && !fs.existsSync(dst)) {
            fs.copyFileSync(src, dst);
        }
    }
    debugLog('[TTS] Qwen3-TTS scripts copied to', ttsDir);
}

/** Local Qwen3-TTS */
async function localQwenTts(text: string, voice?: string): Promise<Buffer | null> {
    try {
        const { resolvePythonPath } = await import('../tts-python');
        const ttsDir = path.join(os.homedir(), '.config', 'alma', 'tts');
        const pythonPath = resolvePythonPath(ttsDir) || path.join(ttsDir, '.venv', 'bin', 'python3');
        const scriptPath = path.join(ttsDir, 'tts_cli.py');
        const proxyEnv = getProxyEnv();

        if (!fs.existsSync(scriptPath)) {
            debugLog('[TTS] Qwen3-TTS not found, attempting auto-setup...');
            try {
                setupLocalTts(ttsDir);
            } catch (setupErr) {
                debugLog('[TTS] Qwen3-TTS auto-setup failed:', setupErr instanceof Error ? setupErr.message : setupErr);
                return null;
            }
        }
        if (!fs.existsSync(scriptPath)) {
            debugLog('[TTS] Qwen3-TTS not installed after setup attempt');
            return null;
        }

        if (!fs.existsSync(pythonPath)) {
            debugLog('[TTS] Creating Qwen3-TTS venv...');
            try {
                const { resolvePythonPath: resolvePy, ensurePython } = await import('../tts-python');
                const suitablePython = resolvePy(ttsDir) || (await ensurePython(ttsDir, msg => debugLog(`[TTS] ${msg}`), proxyEnv));
                execSync(`"${suitablePython}" -m venv "${path.join(ttsDir, '.venv')}"`, { timeout: 60000, env: proxyEnv });
                const pipPath = path.join(ttsDir, '.venv', 'bin', 'pip');
                const reqPath = path.join(ttsDir, 'requirements.txt');
                if (fs.existsSync(reqPath)) {
                    execSync(`"${pipPath}" install -r "${reqPath}"`, { timeout: 600000, encoding: 'utf-8', env: proxyEnv });
                }
                debugLog('[TTS] Qwen3-TTS venv created successfully');
            } catch (venvErr) {
                debugLog('[TTS] Qwen3-TTS venv creation failed:', venvErr instanceof Error ? venvErr.message : venvErr);
                return null;
            }
        }

        const outputPath = path.join(os.tmpdir(), `alma-qwen-tts-${Date.now()}.wav`);
        const ttsText = text.length > 500 ? text.substring(0, 500) + '...' : text;
        const ttsVoice = voice || 'vivian';
        const modelsDir = path.join(ttsDir, 'models');

        execFileSync(pythonPath, [scriptPath, '--text', ttsText, '--voice', ttsVoice, '--models-dir', modelsDir, '--output', outputPath], {
            timeout: 300000,
            encoding: 'utf-8',
            env: proxyEnv,
        });

        if (fs.existsSync(outputPath)) {
            const wavBuffer = fs.readFileSync(outputPath);
            try {
                const oggPath = outputPath.replace('.wav', '.ogg');
                execFileSync('ffmpeg', ['-i', outputPath, '-c:a', 'libopus', '-b:a', '64k', '-y', oggPath], { timeout: 30000 });
                const oggBuffer = fs.readFileSync(oggPath);
                try {
                    fs.unlinkSync(outputPath);
                } catch {
                    /* */
                }
                try {
                    fs.unlinkSync(oggPath);
                } catch {
                    /* */
                }
                debugLog(`[TTS] Qwen3-TTS generated ${oggBuffer.length} bytes (OGG/Opus)`);
                return oggBuffer;
            } catch {
                debugLog(`[TTS] Qwen3-TTS generated ${wavBuffer.length} bytes (WAV, ffmpeg conversion failed)`);
                try {
                    fs.unlinkSync(outputPath);
                } catch {
                    /* */
                }
                return wavBuffer;
            }
        }
        return null;
    } catch (err) {
        debugLog('[TTS] Qwen3-TTS error:', err instanceof Error ? err.message : err);
        return null;
    }
}

/**
 * Convert text to speech using the configured provider.
 * Returns an audio buffer (OGG/Opus or WAV/MP3) or null.
 */
export async function textToSpeech(text: string): Promise<Buffer | null> {
    try {
        const maxChars = 4000;
        const inputText = text.length > maxChars ? text.substring(0, maxChars) + '...' : text;

        const ttsSettings = getTtsSettings();
        if (!ttsSettings) {
            debugLog('[TTS] No TTS settings available');
            return null;
        }

        const localVoice = ttsSettings.voiceId || 'vivian';
        if (ttsSettings.provider === 'elevenlabs') {
            const result = await elevenLabsTts(inputText, ttsSettings);
            if (result) return result;
            debugLog('[TTS] ElevenLabs failed, falling back to local Qwen3-TTS');
            return await localQwenTts(inputText, localVoice);
        } else if (ttsSettings.provider === 'local' || (ttsSettings.provider as string) === 'qwen') {
            return await localQwenTts(inputText, localVoice);
        } else {
            const result = await openaiTts(inputText, ttsSettings);
            if (result) return result;
            debugLog('[TTS] OpenAI TTS failed, falling back to local Qwen3-TTS');
            return await localQwenTts(inputText, localVoice);
        }
    } catch (err) {
        debugLog('[TTS] textToSpeech error:', err instanceof Error ? err.message : err);
        return null;
    }
}
