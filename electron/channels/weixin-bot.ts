/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * WeChat (微信) Bot Adapter for Alma
 *
 * Uses weixin-agent-sdk for personal WeChat integration via long polling.
 * No public IP or webhook required.
 */

import * as fs from 'fs';
import * as path from 'path';
import * as os from 'os';
import { app } from 'electron';
import { login, logout, isLoggedIn, start } from 'weixin-agent-sdk';
import type { Agent, ChatRequest, ChatResponse } from 'weixin-agent-sdk';

export interface WeixinSettings {
    enabled: boolean;
    defaultModel?: string;
}

export interface WeixinMessageHandler {
    (
        conversationId: string,
        text: string,
        media?: { type: 'image' | 'audio' | 'video' | 'file'; filePath: string; mimeType: string; fileName?: string }
    ): Promise<ChatResponse>;
}

function debugLog(msg: string, ...args: unknown[]) {
    const line = `${new Date().toISOString()} ${msg} ${args.map(a => (typeof a === 'object' ? JSON.stringify(a) : String(a))).join(' ')}\n`;
    try {
        const logDir = path.join(os.tmpdir(), 'alma-logs');
        if (!fs.existsSync(logDir)) fs.mkdirSync(logDir, { recursive: true });
        const date = new Date().toISOString().slice(0, 10);
        const logFile = path.join(logDir, `weixin-bot-${date}.log`);
        fs.appendFileSync(logFile, line);
    } catch {
        /* ignore */
    }
    console.log(msg, ...args);
}

/**
 * Resolve the state directory for weixin-agent-sdk credentials.
 * Uses Electron's userData path to avoid conflicts with other tools.
 */
function getWeixinStateDir(): string {
    try {
        return path.join(app.getPath('userData'), 'weixin-state');
    } catch {
        return path.join(os.homedir(), '.config', 'alma', 'weixin-state');
    }
}

export class WeixinBot {
    private running = false;
    private loggedIn = false;
    private startedAt: number | null = null;
    private lastEventTime: number | null = null;
    private abortController: AbortController | null = null;
    private loginPromise: Promise<string> | null = null;
    private capturedQrUrl: string | null = null;
    private qrExpired = false;
    private onMessage: WeixinMessageHandler;

    constructor(onMessage: WeixinMessageHandler) {
        this.onMessage = onMessage;
        // Set state directory via env var before any SDK calls
        const stateDir = getWeixinStateDir();
        if (!fs.existsSync(stateDir)) fs.mkdirSync(stateDir, { recursive: true });
        process.env.OPENCLAW_STATE_DIR = stateDir;
    }

    /**
     * Start the QR login flow. Non-blocking — returns immediately.
     * The QR URL is captured from the SDK's log callback and available via getCapturedQrUrl().
     */
    async startLogin(): Promise<void> {
        if (this.loginPromise) {
            debugLog('[WeixinBot] Login already in progress');
            return;
        }

        this.capturedQrUrl = null;
        this.qrExpired = false;

        // The SDK's login() calls qrcode-terminal.generate(qrcodeUrl, ...) to display
        // the QR code in terminal. We monkey-patch generate() to intercept the URL,
        // then convert it to a base64 PNG for the Settings UI.
        // Patch is restored inside the interceptor (one-shot) so it only captures once.
        // eslint-disable-next-line @typescript-eslint/no-var-requires
        const qrTerminal = require('qrcode-terminal');
        const target = qrTerminal.default ?? qrTerminal;
        const origGenerate = target.generate;
        target.generate = (text: string, opts: unknown, cb?: (qr: string) => void) => {
            this.capturedQrUrl = text;
            debugLog('[WeixinBot] Captured QR URL:', text);
            // Restore original inside interceptor (one-shot patch)
            target.generate = origGenerate;
            origGenerate.call(target, text, opts, cb);
        };

        this.loginPromise = login({
            log: (msg: string) => debugLog('[WeixinBot:login]', msg),
        });

        this.loginPromise
            .then(() => {
                target.generate = origGenerate; // ensure restored
                this.loggedIn = true;
                this.loginPromise = null;
                debugLog('[WeixinBot] Login successful');
            })
            .catch(err => {
                target.generate = origGenerate; // ensure restored
                this.loginPromise = null;
                this.qrExpired = true;
                debugLog('[WeixinBot] Login failed:', err instanceof Error ? err.message : err);
            });
    }

    /**
     * Start the message processing loop. Must be logged in first.
     */
    async start(): Promise<void> {
        if (this.running) {
            debugLog('[WeixinBot] Already running');
            return;
        }

        // Check if already logged in from persisted credentials
        if (isLoggedIn()) {
            this.loggedIn = true;
        }

        if (!this.loggedIn) {
            debugLog('[WeixinBot] Not logged in, call startLogin() first');
            return;
        }

        this.abortController = new AbortController();
        this.running = true;
        this.startedAt = Date.now();

        const agent: Agent = {
            chat: async (request: ChatRequest): Promise<ChatResponse> => {
                this.lastEventTime = Date.now();
                debugLog('[WeixinBot] Received message:', {
                    conversationId: request.conversationId,
                    text: request.text?.substring(0, 100),
                    hasMedia: !!request.media,
                    mediaType: request.media?.type,
                });

                try {
                    return await this.onMessage(request.conversationId, request.text, request.media);
                } catch (err) {
                    debugLog('[WeixinBot] Handler error:', err instanceof Error ? err.message : err);
                    return { text: 'Sorry, an error occurred while processing your message.' };
                }
            },
        };

        debugLog('[WeixinBot] Starting message loop...');

        // Run start() in background — it blocks until abort
        start(agent, {
            abortSignal: this.abortController.signal,
            log: (msg: string) => debugLog('[WeixinBot:loop]', msg),
        }).catch(err => {
            if (err?.name === 'AbortError' || this.abortController?.signal.aborted) {
                debugLog('[WeixinBot] Message loop stopped (aborted)');
            } else {
                debugLog('[WeixinBot] Message loop error:', err instanceof Error ? err.message : err);
            }
            this.running = false;
        });
    }

    async stop(): Promise<void> {
        debugLog('[WeixinBot] Stopping...');
        this.abortController?.abort();
        this.abortController = null;
        this.running = false;
        this.startedAt = null;
    }

    async doLogout(): Promise<void> {
        await this.stop();
        try {
            logout({ log: (msg: string) => debugLog('[WeixinBot:logout]', msg) });
        } catch (err) {
            debugLog('[WeixinBot] Logout error:', err);
        }
        this.loggedIn = false;
        this.capturedQrUrl = null;
    }

    isRunning(): boolean {
        return this.running;
    }

    isUserLoggedIn(): boolean {
        // Check both our state and SDK's persisted state
        if (this.loggedIn) return true;
        try {
            if (isLoggedIn()) {
                this.loggedIn = true;
                return true;
            }
        } catch {
            // ignore
        }
        return false;
    }

    getCapturedQrUrl(): string | null {
        return this.capturedQrUrl;
    }

    isQrExpired(): boolean {
        return this.qrExpired;
    }

    isLoginInProgress(): boolean {
        return this.loginPromise !== null;
    }

    getStatus(): {
        running: boolean;
        loggedIn: boolean;
        startedAt: number | null;
        lastEventTime: number | null;
        logFile: string;
    } {
        const date = new Date().toISOString().slice(0, 10);
        return {
            running: this.running,
            loggedIn: this.isUserLoggedIn(),
            startedAt: this.startedAt,
            lastEventTime: this.lastEventTime,
            logFile: path.join(os.tmpdir(), 'alma-logs', `weixin-bot-${date}.log`),
        };
    }
}
