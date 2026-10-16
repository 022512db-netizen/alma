/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * WeChat Bridge
 *
 * Bridges messages between WeChat (微信) and Alma.
 * Routes incoming WeChat messages to Alma's chat engine via WebSocket,
 * accumulates the streamed response, and returns the final text to the bot
 * which sends it back to the WeChat user.
 */

import { WebSocket } from 'ws';
import * as path from 'path';
import * as os from 'os';
import * as fs from 'fs';
import { WeixinBot, type WeixinSettings, type MediaAttachment, type WeixinReply } from './weixin-bot';
import { channelMappingService, getWorkspaceIdForChannel } from './channel-mapping';
import { databaseService } from '../database-sqlite';

function debugLog(msg: string, ...args: unknown[]) {
    const line = `${new Date().toISOString()} ${msg} ${args.map(a => (typeof a === 'object' ? JSON.stringify(a) : String(a))).join(' ')}\n`;
    try {
        const logDir = path.join(os.tmpdir(), 'alma-logs');
        if (!fs.existsSync(logDir)) fs.mkdirSync(logDir, { recursive: true });
        const date = new Date().toISOString().slice(0, 10);
        fs.appendFileSync(path.join(logDir, `weixin-bridge-${date}.log`), line);
    } catch {
        /* ignore */
    }
    console.log(msg, ...args);
}

function extensionFromMime(mime: string): string {
    const map: Record<string, string> = {
        'image/jpeg': 'jpg',
        'image/png': 'png',
        'image/gif': 'gif',
        'image/webp': 'webp',
        'video/mp4': 'mp4',
        'video/quicktime': 'mov',
        'video/webm': 'webm',
        'audio/mpeg': 'mp3',
        'audio/wav': 'wav',
        'audio/ogg': 'ogg',
        'application/pdf': 'pdf',
        'application/vnd.openxmlformats-officedocument.wordprocessingml.document': 'docx',
        'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet': 'xlsx',
        'application/vnd.openxmlformats-officedocument.presentationml.presentation': 'pptx',
        'application/msword': 'doc',
        'application/vnd.ms-excel': 'xls',
        'application/zip': 'zip',
        'text/plain': 'txt',
        'application/json': 'json',
    };
    return map[mime] || mime.split('/')[1]?.replace(/[^a-z0-9]/g, '') || 'bin';
}

/**
 * Tracks an in-flight Alma generation triggered by a WeChat message.
 */
interface PendingGeneration {
    threadId: string;
    conversationId: string;
    accumulatedText: string;
    earlySentText: string;
    hadToolCalls: boolean;
    isVoiceInput: boolean; // whether the original message was a voice message
    resolve: (reply: WeixinReply) => void;
    reject: (err: Error) => void;
    /** Idle watchdog; any delta for the thread counts as activity. */
    watchdog: ReturnType<typeof setInterval>;
    startedAt: number;
    lastActivity: number;
    /**
     * The WeChat handler stopped waiting (idle too long) and already told the
     * user the answer will follow; completion is then delivered directly
     * instead of through `resolve`, which nobody is listening to anymore.
     */
    detached: boolean;
}

/** Whitespace-free form, for comparing texts that differ only in joiners. */
function squashWhitespace(s: string): string {
    return s.replace(/\s+/g, '');
}

/**
 * Drop `sent` from the start of `text`, ignoring whitespace differences: the
 * streamed early acknowledgment concatenates text parts directly while the
 * stored message joins them with newlines, so an exact `startsWith` missed and
 * the whole reply went out a second time.
 */
export function stripSentPrefix(text: string, sent: string): string {
    const want = squashWhitespace(sent);
    if (!want) return text.trim();
    let matched = 0;
    let i = 0;
    for (; i < text.length && matched < want.length; i++) {
        if (/\s/.test(text[i])) continue;
        if (text[i] !== want[matched]) return text.trim();
        matched++;
    }
    return matched === want.length ? text.slice(i).trim() : text.trim();
}

export class WeixinBridge {
    private bot: WeixinBot | null = null;
    private ws: WebSocket | null = null;
    private settings: WeixinSettings;
    private port: number;
    private pendingGenerations = new Map<string, PendingGeneration>();
    private reconnectTimer: NodeJS.Timeout | null = null;
    private reconnectAttempts = 0;
    private pingTimer: ReturnType<typeof setInterval> | null = null;
    private static readonly MAX_RECONNECT_DELAY_MS = 30_000;
    private static readonly BASE_RECONNECT_DELAY_MS = 1_000;
    private static readonly PING_INTERVAL_MS = 30_000;
    // A turn is only "stuck" when the stream goes quiet, not when it runs
    // long: a fixed 5-minute deadline used to drop the final reply of any
    // tool-heavy turn (the answer arrived after nobody was waiting for it).
    private static readonly IDLE_TIMEOUT_MS = 5 * 60 * 1000;
    private static readonly IDLE_TIMEOUT_TOOL_MS = 15 * 60 * 1000;
    /** How long a detached turn may still deliver before it is forgotten. */
    private static readonly DETACHED_MAX_MS = 2 * 60 * 60 * 1000;
    private static readonly WATCHDOG_TICK_MS = 15_000;

    constructor(settings: WeixinSettings, port: number) {
        this.settings = settings;
        this.port = port;
    }

    async start(): Promise<void> {
        if (!this.settings.enabled) {
            debugLog('[WeixinBridge] WeChat not enabled');
            return;
        }

        this.bot = new WeixinBot((conversationId, text, contextToken, media) => this.handleMessage(conversationId, text, contextToken, media));

        this.connectWebSocket();

        // If already logged in from persisted session, start message loop directly
        if (this.bot.isUserLoggedIn()) {
            debugLog('[WeixinBridge] Resuming from persisted session');
            await this.bot.start();
        }

        debugLog('[WeixinBridge] Started');
    }

    async stop(): Promise<void> {
        await this.bot?.stop();
        this.bot = null;
        this.stopPing();
        this.ws?.close();
        this.ws = null;
        if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
        for (const [, gen] of this.pendingGenerations) {
            clearInterval(gen.watchdog);
            gen.reject(new Error('Bridge stopped'));
        }
        this.pendingGenerations.clear();
        debugLog('[WeixinBridge] Stopped');
    }

    isRunning(): boolean {
        return this.bot?.isRunning() ?? false;
    }

    getStatus() {
        const botStatus = this.bot?.getStatus() ?? {
            running: false,
            loggedIn: false,
            startedAt: null,
            lastEventTime: null,
            logFile: '',
        };
        const date = new Date().toISOString().slice(0, 10);
        return { ...botStatus, bridgeLogFile: path.join(os.tmpdir(), 'alma-logs', `weixin-bridge-${date}.log`) };
    }

    updateSettings(settings: WeixinSettings, port: number): void {
        this.settings = settings;
        this.port = port;
    }

    getBot(): WeixinBot | null {
        return this.bot;
    }

    // ── QR Login flow ──

    async startLogin(): Promise<void> {
        if (!this.bot) {
            this.bot = new WeixinBot((conversationId, text, contextToken, media) => this.handleMessage(conversationId, text, contextToken, media));
        }
        await this.bot.startLogin();
    }

    async waitForLoginAndStart(): Promise<void> {
        if (!this.bot) return;
        if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
            this.connectWebSocket();
        }
        // Poll until login confirmed, then start message loop
        while (this.bot.isLoginInProgress()) {
            const status = await this.bot.pollLoginStatus();
            if (status.status === 'confirmed') {
                debugLog('[WeixinBridge] Login confirmed, starting bot');
                await this.bot.start();
                return;
            }
            if (status.status === 'expired' && this.bot.isQrExpired()) {
                debugLog('[WeixinBridge] QR expired, giving up');
                return;
            }
            await new Promise(r => setTimeout(r, 2000));
        }
        // If login completed outside this loop (e.g. already logged in)
        if (this.bot.isUserLoggedIn() && !this.bot.isRunning()) {
            await this.bot.start();
        }
    }

    async doLogout(): Promise<void> {
        await this.bot?.doLogout();
    }

    getQrCodeUrl(): string | null {
        return this.bot?.getCapturedQrUrl() ?? null;
    }

    isQrExpired(): boolean {
        return this.bot?.isQrExpired() ?? false;
    }

    // ── WebSocket ──

    private connectWebSocket(): void {
        if (this.ws) {
            try {
                this.ws.close();
            } catch {
                /* ignore */
            }
        }

        this.ws = new WebSocket(`ws://127.0.0.1:${this.port}/ws/threads`);

        this.ws.on('open', () => {
            debugLog('[WeixinBridge] WebSocket connected');
            this.reconnectAttempts = 0;
            this.startPing();
        });

        this.ws.on('message', data => {
            try {
                this.handleWsMessage(JSON.parse(data.toString()));
            } catch (err) {
                debugLog('[WeixinBridge] WS parse error:', err);
            }
        });

        this.ws.on('close', () => {
            debugLog('[WeixinBridge] WebSocket disconnected');
            this.stopPing();
            this.scheduleReconnect();
        });

        this.ws.on('error', err => {
            debugLog('[WeixinBridge] WebSocket error:', err.message);
        });
    }

    private startPing(): void {
        this.stopPing();
        this.pingTimer = setInterval(() => {
            if (this.ws?.readyState === WebSocket.OPEN) this.ws.ping();
        }, WeixinBridge.PING_INTERVAL_MS);
    }

    private stopPing(): void {
        if (this.pingTimer) {
            clearInterval(this.pingTimer);
            this.pingTimer = null;
        }
    }

    private scheduleReconnect(): void {
        if (!this.bot?.isRunning()) return;
        if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
        const delay = Math.min(WeixinBridge.BASE_RECONNECT_DELAY_MS * Math.pow(2, this.reconnectAttempts), WeixinBridge.MAX_RECONNECT_DELAY_MS);
        this.reconnectAttempts++;
        this.reconnectTimer = setTimeout(() => this.connectWebSocket(), delay);
    }

    // ── Message handling ──

    /**
     * Called by the bot for each inbound WeChat message.
     * Routes to Alma via WebSocket, waits for the streamed response, returns reply text.
     */
    private async handleMessage(conversationId: string, text: string, _contextToken: string, media?: MediaAttachment[]): Promise<WeixinReply> {
        debugLog('[WeixinBridge] handleMessage', { conversationId, text: text?.substring(0, 100), media: media?.length || 0 });

        if (!text.trim() && (!media || media.length === 0)) return {};

        try {
            const settingsRow = databaseService.getSettings();
            const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
            const weixinDefaultModel = settings?.weixin?.defaultModel;
            const defaultModel = weixinDefaultModel || settings?.chat?.defaultModel;

            const channelWorkspaceId = getWorkspaceIdForChannel('weixin', conversationId);
            const { threadId, isNew } = await channelMappingService.getOrCreateMapping(
                'weixin',
                conversationId,
                conversationId,
                defaultModel,
                channelWorkspaceId
            );

            if (isNew) {
                databaseService.updateThread(threadId, { title: `WeChat: ${conversationId}` });
            }
            if (!isNew && channelWorkspaceId) {
                const thread = databaseService.getThreadById(threadId);
                if (thread && thread.workspaceId !== channelWorkspaceId) {
                    databaseService.updateThread(threadId, { workspaceId: channelWorkspaceId });
                }
            }

            const thread = databaseService.getThreadById(threadId);
            const model = weixinDefaultModel || thread?.model || defaultModel;
            if (!model) return { text: 'No model configured. Please set a default model in Alma settings.' };
            if (this.ws?.readyState !== WebSocket.OPEN) return { text: 'Connection to Alma is not available.' };

            const isVoiceInput = media?.some(m => m.type === 'audio') ?? false;
            return await this.generateAndWait(threadId, conversationId, model, text, media, isVoiceInput);
        } catch (err: any) {
            const errMsg = err instanceof Error ? err.stack || err.message : String(err);
            debugLog('[WeixinBridge] handleMessage error:', errMsg);
            return { text: `⚠️ Error:\n${errMsg}` };
        }
    }

    private generateAndWait(
        threadId: string,
        conversationId: string,
        model: string,
        text: string,
        media?: MediaAttachment[],
        isVoiceInput = false
    ): Promise<WeixinReply> {
        return new Promise<WeixinReply>((resolve, reject) => {
            const now = Date.now();
            const gen: PendingGeneration = {
                threadId,
                conversationId,
                accumulatedText: '',
                earlySentText: '',
                hadToolCalls: false,
                isVoiceInput,
                resolve,
                reject,
                watchdog: setInterval(() => this.checkIdle(gen), WeixinBridge.WATCHDOG_TICK_MS),
                startedAt: now,
                lastActivity: now,
                detached: false,
            };
            const previous = this.pendingGenerations.get(threadId);
            if (previous) clearInterval(previous.watchdog);
            this.pendingGenerations.set(threadId, gen);

            // Build message parts — media uses FileUIPart format (type: 'file')
            const parts: Array<Record<string, unknown>> = [];
            if (text.trim()) {
                parts.push({ type: 'text', text });
            }
            if (media) {
                for (const m of media) {
                    parts.push({
                        type: 'file',
                        mediaType: m.mimeType,
                        url: `data:${m.mimeType};base64,${m.buffer.toString('base64')}`,
                        ...(m.fileName ? { filename: m.fileName } : {}),
                    });
                }
                // Media-only messages need a text part for the AI SDK
                if (!text.trim()) {
                    const desc =
                        media[0].type === 'image'
                            ? 'What is in this image?'
                            : media[0].type === 'audio'
                              ? 'Please transcribe this audio.'
                              : `Received a ${media[0].type} file${media[0].fileName ? `: ${media[0].fileName}` : ''}.`;
                    parts.unshift({ type: 'text', text: desc });
                }
            }

            const ephemeralContext = `[System: The user is chatting via WeChat (微信). This is a messaging channel with FULL file-sending capability.

WECHAT CHANNEL FILE SENDING: You CAN send files (PDF, images, videos, documents, etc.) to the user. When the user asks for a file, use a tool to write it to disk. The file will be AUTOMATICALLY detected and sent to the user via WeChat — do NOT mention the file path in your text reply. Just say something like "Here is the PDF" and the file will be delivered alongside your message. Do NOT say you cannot send files.

TEXT FORMATTING: WeChat does NOT render Markdown. Keep responses in plain text. Do not use markdown headers, bold, italic, or code blocks — they will be stripped before sending.]`;

            // Send generate request
            this.ws!.send(
                JSON.stringify({
                    type: 'generate_response',
                    data: {
                        threadId,
                        model,
                        userMessage: { role: 'user', parts },
                        ephemeralContext,
                        source: 'weixin',
                    },
                })
            );
        });
    }

    // ── WebSocket message handling ──

    private handleWsMessage(msg: { type: string; data: Record<string, unknown> }): void {
        switch (msg.type) {
            case 'message_delta':
                this.handleMessageDelta(msg.data as any);
                break;
            case 'generation_completed':
                this.handleGenerationCompleted(msg.data as any);
                break;
            case 'generation_error':
                this.handleGenerationError(msg.data as any);
                break;
        }
    }

    /**
     * Quiet for too long: stop holding the WeChat handler (its typing loop and
     * the user's wait), say the answer will follow, and keep listening so the
     * reply is still delivered when the turn completes.
     */
    private checkIdle(gen: PendingGeneration): void {
        if (this.pendingGenerations.get(gen.threadId) !== gen) {
            clearInterval(gen.watchdog);
            return;
        }
        const now = Date.now();
        if (gen.detached) {
            if (now - gen.startedAt > WeixinBridge.DETACHED_MAX_MS) {
                clearInterval(gen.watchdog);
                this.pendingGenerations.delete(gen.threadId);
                debugLog('[WeixinBridge] Detached generation expired:', gen.threadId);
            }
            return;
        }
        const limit = gen.hadToolCalls ? WeixinBridge.IDLE_TIMEOUT_TOOL_MS : WeixinBridge.IDLE_TIMEOUT_MS;
        if (now - gen.lastActivity < limit) return;
        gen.detached = true;
        debugLog('[WeixinBridge] Generation idle, detaching; reply will be sent on completion:', gen.threadId);
        gen.resolve({ text: '⏳ 还在处理中，完成后会把结果发给你。' });
    }

    /** Hand a finished reply to whoever is still waiting for it. */
    private async deliver(gen: PendingGeneration, reply: WeixinReply): Promise<void> {
        if (!gen.detached) {
            gen.resolve(reply);
            return;
        }
        try {
            await this.bot?.sendReply(gen.conversationId, reply);
        } catch (err) {
            // Nothing upstream to report to; the turn itself is in the thread.
            debugLog('[WeixinBridge] Late delivery failed:', err instanceof Error ? err.message : err);
        }
    }

    private handleMessageDelta(data: { threadId: string; deltas: Array<Record<string, unknown>> }): void {
        const gen = this.pendingGenerations.get(data.threadId);
        if (!gen) return;
        gen.lastActivity = Date.now();
        for (const delta of data.deltas) {
            if (delta.type === 'text_append' && (delta.partType === 'text' || delta.partType === 'output_text')) {
                gen.accumulatedText += delta.text;
            } else if (delta.type === 'text-delta' && delta.textDelta) {
                gen.accumulatedText += delta.textDelta;
            } else if (delta.type === 'part_add' && (delta.part as any)?.type === 'text' && (delta.part as any)?.text) {
                gen.accumulatedText += (delta.part as any).text;
            }

            // Detect tool invocation → send early acknowledgment
            if (
                delta.type === 'part_add' &&
                ((delta.part as any)?.type === 'tool-invocation' ||
                    (delta.part as any)?.type === 'dynamic-tool' ||
                    ((delta.part as any)?.type?.startsWith?.('tool-') && !(delta.part as any)?.type?.includes?.('result')))
            ) {
                if (!gen.hadToolCalls) {
                    gen.hadToolCalls = true;
                    // Send accumulated text so far as early feedback
                    const earlyText = gen.accumulatedText.trim();
                    if (earlyText && this.bot) {
                        this.bot.sendTextMessage(gen.conversationId, earlyText).catch(() => {});
                        gen.earlySentText = earlyText;
                        debugLog('[WeixinBridge] Sent early acknowledgment:', earlyText.substring(0, 80));
                    }
                }
            }
        }
    }

    private async handleGenerationCompleted(data: { threadId: string; assistantMessageId?: string }): Promise<void> {
        const gen = this.pendingGenerations.get(data.threadId);
        if (!gen) return;
        clearInterval(gen.watchdog);
        this.pendingGenerations.delete(data.threadId);

        let finalText = gen.accumulatedText.trim();
        const mediaFiles: string[] = [];

        // Read the assistant's full message from DB to extract text and media files
        try {
            const messages = databaseService.getMessagesByThreadId(data.threadId);
            // The turn's own message when the server names it: a "last assistant"
            // guess can land on an older turn while this one is still writing.
            const lastAssistant =
                (data.assistantMessageId && messages.find((m: any) => m.id === data.assistantMessageId)) ||
                [...messages].reverse().find((m: any) => {
                    const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
                    return msg.role === 'assistant';
                });
            if (lastAssistant) {
                const msg = typeof lastAssistant.message === 'string' ? JSON.parse(lastAssistant.message) : lastAssistant.message;
                const parts = msg.parts || [];

                // The stored message is the whole answer; the stream may have
                // missed parts (late deltas, other part types), so it is only
                // the fallback.
                const storedText = parts
                    .filter((p: any) => (p.type === 'text' || p.type === 'output_text') && typeof p.text === 'string')
                    .map((p: any) => p.text)
                    .join('\n')
                    .trim();
                // A turn that ends with AttemptCompletion carries its answer in the
                // tool output, not in a text part — without this WeChat got nothing.
                const completionPart = parts.find((p: any) => p.type === 'tool-AttemptCompletion' && typeof p.output?.result === 'string');
                const completionText = completionPart ? String(completionPart.output.result).trim() : '';
                const fullText =
                    completionText && !squashWhitespace(storedText).includes(squashWhitespace(completionText))
                        ? [storedText, completionText].filter(Boolean).join('\n')
                        : storedText;
                if (fullText) finalText = fullText;

                // Extract media file paths from all parts (file parts, tool outputs, text)
                debugLog(
                    '[WeixinBridge] Assistant parts count:',
                    parts.length,
                    'types:',
                    parts.map((p: any) => `${p.type}${p.result ? '(has result)' : ''}${p.output ? '(has output)' : ''}`).join(', ')
                );
                const filePathRegexParts = /(\/[^\s,.)。，"'`]+\.[a-zA-Z0-9]{1,10})/g;
                for (const part of parts) {
                    // File parts (data URLs or local paths)
                    if (part.type === 'file' && part.url) {
                        if (!part.url.startsWith('data:') && fs.existsSync(part.url)) {
                            mediaFiles.push(part.url);
                        } else if (part.url.startsWith('data:')) {
                            const match = part.url.match(/^data:([^;]+);base64,(.+)$/);
                            if (match) {
                                const mime = part.mediaType || match[1] || 'application/octet-stream';
                                const buf = Buffer.from(match[2], 'base64');
                                const ext = extensionFromMime(mime);
                                const tmpPath = path.join(os.tmpdir(), `alma-weixin-${Date.now()}-${Math.random().toString(36).slice(2, 6)}.${ext}`);
                                await fs.promises.writeFile(tmpPath, buf);
                                mediaFiles.push(tmpPath);
                            }
                        }
                    }
                    // Scan tool outputs for file paths (e.g. Bash tool returning /tmp/alma_voice.ogg)
                    const toolOutput = part.output || part.result || (part.type?.startsWith?.('tool-') ? '' : null);
                    if (typeof toolOutput === 'string' && toolOutput.includes('/')) {
                        debugLog('[WeixinBridge] Scanning tool output for files:', part.type, toolOutput.substring(0, 200));
                        let m;
                        filePathRegexParts.lastIndex = 0;
                        while ((m = filePathRegexParts.exec(toolOutput)) !== null) {
                            const fp = m[1];
                            try {
                                if (!mediaFiles.includes(fp) && fs.existsSync(fp) && fs.statSync(fp).isFile()) {
                                    mediaFiles.push(fp);
                                    debugLog('[WeixinBridge] Extracted file from tool output:', fp);
                                }
                            } catch {
                                /* ignore */
                            }
                        }
                    }
                }
            }
        } catch (err) {
            debugLog('[WeixinBridge] DB recovery error:', err);
        }

        // Strip early-sent text to avoid sending it twice
        if (gen.earlySentText) finalText = stripSentPrefix(finalText, gen.earlySentText);

        // Extract absolute file paths from text reply, send as files, and strip from text
        if (finalText) {
            const filePathRegex = /(\/[^\s,.)。，]+\.[a-zA-Z0-9]{1,10})/g;
            let match;
            while ((match = filePathRegex.exec(finalText)) !== null) {
                const filePath = match[1];
                try {
                    if (fs.existsSync(filePath) && fs.statSync(filePath).isFile() && !mediaFiles.includes(filePath)) {
                        mediaFiles.push(filePath);
                        debugLog('[WeixinBridge] Extracted file path from text:', filePath);
                    }
                } catch {
                    /* ignore stat errors */
                }
            }
            // Remove file paths from the text sent to user
            for (const fp of mediaFiles) {
                finalText = finalText.split(fp).join('');
            }
            finalText = finalText.replace(/\n{3,}/g, '\n\n').trim();
        }

        // Separate audio files (send as voice bubbles) from other files
        const audioExts = new Set(['wav', 'mp3', 'ogg', 'opus', 'm4a', 'silk']);
        const voiceFiles: string[] = [];
        const nonVoiceFiles: string[] = [];
        for (const fp of mediaFiles) {
            const ext = fp.split('.').pop()?.toLowerCase() || '';
            if (audioExts.has(ext)) {
                voiceFiles.push(fp);
            } else {
                nonVoiceFiles.push(fp);
            }
        }

        // Build voice buffer: from audio files in reply, or TTS if input was voice
        let voiceBuffer: Buffer | undefined;
        if (voiceFiles.length > 0) {
            // AI generated audio files (e.g. via alma tts) — send as voice bubble
            try {
                voiceBuffer = await fs.promises.readFile(voiceFiles[0]);
                debugLog('[WeixinBridge] Using audio file as voice:', voiceFiles[0], voiceBuffer.length, 'bytes');
            } catch {
                /* ignore */
            }
        } else if (gen.isVoiceInput && finalText && !gen.hadToolCalls) {
            // Voice input → auto TTS reply
            voiceBuffer = (await this.textToSpeech(finalText)) ?? undefined;
        }

        debugLog('[WeixinBridge] Generation completed:', data.threadId, 'text:', finalText.length, 'files:', nonVoiceFiles.length, 'voice:', !!voiceBuffer);
        await this.deliver(gen, {
            text: voiceBuffer ? undefined : finalText || undefined,
            mediaFiles: nonVoiceFiles.length > 0 ? nonVoiceFiles : undefined,
            voiceBuffer,
        });
    }

    private handleGenerationError(data: { threadId: string; error?: string }): void {
        const gen = this.pendingGenerations.get(data.threadId);
        if (!gen) return;
        clearInterval(gen.watchdog);
        this.pendingGenerations.delete(data.threadId);
        debugLog('[WeixinBridge] Generation error:', data.threadId, data.error);
        void this.deliver(gen, { text: `⚠️ Generation error:\n${data.error || 'Unknown error'}` });
    }

    // ── TTS ──

    /** Generate speech audio from text using Alma's TTS API. Returns audio buffer or null. */
    private async textToSpeech(text: string): Promise<Buffer | null> {
        try {
            const maxChars = 4000;
            const inputText = text.length > maxChars ? text.substring(0, maxChars) + '...' : text;

            const res = await fetch(`http://127.0.0.1:${this.port}/api/tts/generate`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ text: inputText }),
            });
            if (!res.ok) {
                debugLog('[WeixinBridge] TTS failed:', res.status);
                return null;
            }
            const buf = Buffer.from(await res.arrayBuffer());
            debugLog('[WeixinBridge] TTS generated:', buf.length, 'bytes');
            return buf;
        } catch (err) {
            debugLog('[WeixinBridge] TTS error:', err instanceof Error ? err.message : err);
            return null;
        }
    }
}
