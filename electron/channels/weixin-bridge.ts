/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * WeChat Bridge
 *
 * Bridges messages between WeChat (微信) and Alma.
 * Unlike Telegram/Feishu bridges that use event callbacks, the weixin-agent-sdk
 * uses a synchronous Agent interface: `chat(request) -> Promise<ChatResponse>`.
 * This bridge implements that interface, forwarding each message to Alma's
 * WebSocket, accumulating the streamed response, and returning the final text.
 */

import { WebSocket } from 'ws';
import * as fs from 'fs';
import * as path from 'path';
import * as os from 'os';
import type { ChatResponse } from 'weixin-agent-sdk';
import { WeixinBot, type WeixinSettings } from './weixin-bot';
import { channelMappingService, getWorkspaceIdForChannel } from './channel-mapping';
import { databaseService } from '../database-sqlite';

function debugLog(msg: string, ...args: unknown[]) {
    const line = `${new Date().toISOString()} ${msg} ${args.map(a => (typeof a === 'object' ? JSON.stringify(a) : String(a))).join(' ')}\n`;
    try {
        const logDir = path.join(os.tmpdir(), 'alma-logs');
        if (!fs.existsSync(logDir)) fs.mkdirSync(logDir, { recursive: true });
        const date = new Date().toISOString().slice(0, 10);
        const logFile = path.join(logDir, `weixin-bridge-${date}.log`);
        fs.appendFileSync(logFile, line);
    } catch {
        /* ignore */
    }
    console.log(msg, ...args);
}

/**
 * Tracks an in-flight Alma generation triggered by a WeChat message.
 * The `resolve` callback is called when generation completes, unblocking
 * the SDK's `chat()` call.
 */
interface PendingGeneration {
    threadId: string;
    conversationId: string;
    accumulatedText: string;
    resolve: (response: ChatResponse) => void;
    reject: (err: Error) => void;
    timeout: ReturnType<typeof setTimeout>;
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
    private static readonly GENERATION_TIMEOUT_MS = 5 * 60 * 1000; // 5 minutes

    constructor(settings: WeixinSettings, port: number) {
        this.settings = settings;
        this.port = port;
    }

    async start(): Promise<void> {
        if (!this.settings.enabled) {
            debugLog('[WeixinBridge] WeChat not enabled');
            return;
        }

        this.bot = new WeixinBot((conversationId, text, media) => this.handleMessage(conversationId, text, media));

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
        // Reject all pending generations
        for (const [, gen] of this.pendingGenerations) {
            clearTimeout(gen.timeout);
            gen.reject(new Error('Bridge stopped'));
        }
        this.pendingGenerations.clear();
        debugLog('[WeixinBridge] Stopped');
    }

    isRunning(): boolean {
        return this.bot?.isRunning() ?? false;
    }

    getStatus(): {
        running: boolean;
        loggedIn: boolean;
        startedAt: number | null;
        lastEventTime: number | null;
        logFile: string;
        bridgeLogFile: string;
    } {
        const botStatus = this.bot?.getStatus() ?? {
            running: false,
            loggedIn: false,
            startedAt: null,
            lastEventTime: null,
            logFile: '',
        };
        const date = new Date().toISOString().slice(0, 10);
        const bridgeLogFile = path.join(os.tmpdir(), 'alma-logs', `weixin-bridge-${date}.log`);
        return { ...botStatus, bridgeLogFile };
    }

    updateSettings(settings: WeixinSettings, port: number): void {
        this.settings = settings;
        this.port = port;
    }

    getBot(): WeixinBot | null {
        return this.bot;
    }

    // ── QR Login flow (delegated to bot) ──

    async startLogin(): Promise<void> {
        if (!this.bot) {
            this.bot = new WeixinBot((conversationId, text, media) => this.handleMessage(conversationId, text, media));
        }
        await this.bot.startLogin();
    }

    async waitForLoginAndStart(): Promise<void> {
        // Poll until login completes, then start message loop
        const check = setInterval(async () => {
            if (this.bot?.isUserLoggedIn() && !this.bot.isRunning()) {
                clearInterval(check);
                if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
                    this.connectWebSocket();
                }
                await this.bot.start();
                debugLog('[WeixinBridge] Message loop started after login');
            } else if (!this.bot?.isLoginInProgress() && !this.bot?.isUserLoggedIn()) {
                clearInterval(check);
                debugLog('[WeixinBridge] Login was cancelled or failed');
            }
        }, 1000);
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

    // ── WebSocket connection to Alma ──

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
                const msg = JSON.parse(data.toString());
                this.handleWsMessage(msg);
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
            if (this.ws?.readyState === WebSocket.OPEN) {
                this.ws.ping();
            }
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
        debugLog(`[WeixinBridge] Reconnecting in ${delay}ms (attempt ${this.reconnectAttempts})`);
        this.reconnectTimer = setTimeout(() => this.connectWebSocket(), delay);
    }

    // ── Message handling ──

    /**
     * Called by the SDK for every inbound WeChat message.
     * Forwards to Alma via WebSocket, waits for the full streamed response,
     * then returns it as a ChatResponse.
     */
    private async handleMessage(
        conversationId: string,
        text: string,
        media?: { type: 'image' | 'audio' | 'video' | 'file'; filePath: string; mimeType: string; fileName?: string }
    ): Promise<ChatResponse> {
        debugLog('[WeixinBridge] handleMessage', {
            conversationId,
            text: text?.substring(0, 100),
            hasMedia: !!media,
            mediaType: media?.type,
        });

        // Build message text — prepend media info if present
        let messageText = text || '';
        if (media) {
            const mediaInfo = `[Attached ${media.type}: ${media.filePath}${media.fileName ? ` (${media.fileName})` : ''}]`;
            messageText = messageText ? `${mediaInfo}\n${messageText}` : mediaInfo;
        }

        if (!messageText.trim()) {
            return { text: '' };
        }

        try {
            const settingsRow = databaseService.getSettings();
            const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
            const weixinDefaultModel = settings?.weixin?.defaultModel;
            const defaultModel = weixinDefaultModel || settings?.chat?.defaultModel;

            const channelWorkspaceId = getWorkspaceIdForChannel('weixin', conversationId);
            const { threadId, isNew } = await channelMappingService.getOrCreateMapping(
                'weixin',
                conversationId,
                conversationId, // WeChat conversationId serves as both chatId and userId
                defaultModel,
                channelWorkspaceId
            );

            if (isNew) {
                databaseService.updateThread(threadId, { title: `WeChat: ${conversationId}` });
            }

            // Lazy update workspace binding
            if (!isNew && channelWorkspaceId) {
                const existingThread = databaseService.getThreadById(threadId);
                if (existingThread && existingThread.workspaceId !== channelWorkspaceId) {
                    databaseService.updateThread(threadId, { workspaceId: channelWorkspaceId });
                }
            }

            const thread = databaseService.getThreadById(threadId);
            const model = weixinDefaultModel || thread?.model || defaultModel;

            if (!model) {
                return { text: 'No model configured. Please set a default model in Alma settings.' };
            }

            if (this.ws?.readyState !== WebSocket.OPEN) {
                return { text: 'Connection to Alma is not available. Please try again later.' };
            }

            // Create a promise that will be resolved when generation completes
            const responsePromise = new Promise<ChatResponse>((resolve, reject) => {
                const timeout = setTimeout(() => {
                    this.pendingGenerations.delete(threadId);
                    reject(new Error('Generation timed out'));
                }, WeixinBridge.GENERATION_TIMEOUT_MS);

                this.pendingGenerations.set(threadId, {
                    threadId,
                    conversationId,
                    accumulatedText: '',
                    resolve,
                    reject,
                    timeout,
                });
            });

            // Send generate request via WebSocket
            this.ws.send(
                JSON.stringify({
                    type: 'generate_response',
                    data: {
                        threadId,
                        model,
                        userMessage: messageText,
                        images: media?.type === 'image' ? [media.filePath] : undefined,
                    },
                })
            );

            return await responsePromise;
        } catch (err) {
            debugLog('[WeixinBridge] handleMessage error:', err instanceof Error ? err.message : err);
            return { text: 'An error occurred. Please try again.' };
        }
    }

    // ── WebSocket message handling ──

    private handleWsMessage(msg: { type: string; data: Record<string, unknown> }): void {
        const { type, data } = msg;

        switch (type) {
            case 'message_delta':
                this.handleMessageDelta(data as any);
                break;
            case 'generation_completed':
                this.handleGenerationCompleted(data as any);
                break;
            case 'generation_error':
                this.handleGenerationError(data as any);
                break;
        }
    }

    private handleMessageDelta(data: { threadId: string; deltas: Array<Record<string, unknown>> }): void {
        const gen = this.pendingGenerations.get(data.threadId);
        if (!gen) return;

        for (const delta of data.deltas) {
            if (delta.type === 'text_append' && delta.partType === 'text') {
                gen.accumulatedText += delta.text;
            } else if (delta.type === 'text-delta' && delta.textDelta) {
                gen.accumulatedText += delta.textDelta;
            } else if (delta.type === 'part_add' && (delta.part as any)?.type === 'text' && (delta.part as any)?.text) {
                gen.accumulatedText += (delta.part as any).text;
            }
        }
    }

    private handleGenerationCompleted(data: { threadId: string }): void {
        const gen = this.pendingGenerations.get(data.threadId);
        if (!gen) return;

        clearTimeout(gen.timeout);
        this.pendingGenerations.delete(data.threadId);

        let finalText = gen.accumulatedText.trim();

        // If no text accumulated from deltas, try to recover from database
        if (!finalText) {
            try {
                const messages = databaseService.getMessagesByThreadId(data.threadId);
                const lastAssistant = [...messages].reverse().find((m: any) => {
                    const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
                    return msg.role === 'assistant';
                });
                if (lastAssistant) {
                    const msg = typeof lastAssistant.message === 'string' ? JSON.parse(lastAssistant.message) : lastAssistant.message;
                    const textParts = (msg.parts || []).filter((p: any) => p.type === 'text').map((p: any) => p.text);
                    finalText = textParts.join('\n').trim();
                }
            } catch (err) {
                debugLog('[WeixinBridge] DB recovery error:', err);
            }
        }

        debugLog('[WeixinBridge] Generation completed for thread:', data.threadId, 'text length:', finalText.length);
        gen.resolve({ text: finalText || 'Done.' });
    }

    private handleGenerationError(data: { threadId: string; error?: string }): void {
        const gen = this.pendingGenerations.get(data.threadId);
        if (!gen) return;

        clearTimeout(gen.timeout);
        this.pendingGenerations.delete(data.threadId);

        debugLog('[WeixinBridge] Generation error for thread:', data.threadId, data.error);
        gen.resolve({ text: data.error || 'An error occurred while generating a response.' });
    }
}
