/**
 * Telegram Bot Adapter for Alma
 *
 * Lightweight Telegram Bot API client using native fetch.
 * Uses long polling (getUpdates) to receive messages and
 * sendMessage/editMessageText for responses.
 */

export interface TelegramSettings {
    enabled: boolean;
    botToken: string;
    allowedUserIds?: string[]; // If empty, all users allowed
}

interface TelegramUpdate {
    update_id: number;
    message?: {
        message_id: number;
        from?: { id: number; first_name?: string; username?: string };
        chat: { id: number; type: string };
        text?: string;
        date: number;
    };
    callback_query?: {
        id: string;
        from: { id: number };
        message?: { message_id: number; chat: { id: number } };
        data?: string;
    };
}

interface TelegramSendResult {
    ok: boolean;
    result?: { message_id: number };
    description?: string;
}

export class TelegramBot {
    private token: string;
    private offset = 0;
    private running = false;
    private abortController: AbortController | null = null;
    private allowedUserIds: Set<string>;
    private onMessage: (chatId: number, userId: number, text: string, username?: string) => void;
    private onCommand: (chatId: number, userId: number, command: string, args: string) => void;

    constructor(
        token: string,
        opts: {
            allowedUserIds?: string[];
            onMessage: (chatId: number, userId: number, text: string, username?: string) => void;
            onCommand: (chatId: number, userId: number, command: string, args: string) => void;
        }
    ) {
        this.token = token;
        this.allowedUserIds = new Set(opts.allowedUserIds || []);
        this.onMessage = opts.onMessage;
        this.onCommand = opts.onCommand;
    }

    private apiUrl(method: string): string {
        return `https://api.telegram.org/bot${this.token}/${method}`;
    }

    private async apiCall(method: string, body?: Record<string, unknown>): Promise<any> {
        const resp = await fetch(this.apiUrl(method), {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: body ? JSON.stringify(body) : undefined,
            signal: method === 'getUpdates' ? this.abortController?.signal : undefined,
        });
        return resp.json();
    }

    async start(): Promise<void> {
        if (this.running) return;
        this.running = true;
        console.log('[TelegramBot] Starting long polling...');
        this.pollLoop();
    }

    async stop(): Promise<void> {
        this.running = false;
        this.abortController?.abort();
        this.abortController = null;
        console.log('[TelegramBot] Stopped');
    }

    isRunning(): boolean {
        return this.running;
    }

    private async pollLoop(): Promise<void> {
        while (this.running) {
            try {
                this.abortController = new AbortController();
                const result = await this.apiCall('getUpdates', {
                    offset: this.offset,
                    timeout: 30,
                    allowed_updates: ['message', 'callback_query'],
                });

                if (!result.ok || !Array.isArray(result.result)) {
                    console.error('[TelegramBot] getUpdates error:', result.description);
                    await this.sleep(5000);
                    continue;
                }

                for (const update of result.result as TelegramUpdate[]) {
                    this.offset = update.update_id + 1;
                    this.handleUpdate(update);
                }
            } catch (err: any) {
                if (err?.name === 'AbortError') break;
                console.error('[TelegramBot] Poll error:', err);
                await this.sleep(5000);
            }
        }
    }

    private handleUpdate(update: TelegramUpdate): void {
        const msg = update.message;
        if (!msg || !msg.text || !msg.from) return;

        const userId = msg.from.id;
        const chatId = msg.chat.id;

        // Security: check allowed users
        if (this.allowedUserIds.size > 0 && !this.allowedUserIds.has(String(userId))) {
            this.sendMessage(chatId, '⛔ You are not authorized to use this bot.').catch(() => {});
            return;
        }

        const text = msg.text.trim();

        // Check for commands
        if (text.startsWith('/')) {
            const spaceIdx = text.indexOf(' ');
            const command = spaceIdx > 0 ? text.substring(1, spaceIdx) : text.substring(1);
            const args = spaceIdx > 0 ? text.substring(spaceIdx + 1).trim() : '';
            // Strip @botname from command
            const cleanCmd = command.split('@')[0].toLowerCase();
            this.onCommand(chatId, userId, cleanCmd, args);
        } else {
            this.onMessage(chatId, userId, text, msg.from.username);
        }
    }

    async sendMessage(chatId: number, text: string, parseMode?: string): Promise<number | null> {
        const body: Record<string, unknown> = { chat_id: chatId, text: text.substring(0, 4096) };
        if (parseMode) body.parse_mode = parseMode;

        const result: TelegramSendResult = await this.apiCall('sendMessage', body);
        if (result.ok && result.result) {
            return result.result.message_id;
        }

        // If MarkdownV2 fails, retry as plain text
        if (parseMode && !result.ok) {
            const retry: TelegramSendResult = await this.apiCall('sendMessage', {
                chat_id: chatId,
                text: text.substring(0, 4096),
            });
            return retry.ok && retry.result ? retry.result.message_id : null;
        }
        return null;
    }

    async editMessage(chatId: number, messageId: number, text: string, parseMode?: string): Promise<boolean> {
        const body: Record<string, unknown> = {
            chat_id: chatId,
            message_id: messageId,
            text: text.substring(0, 4096),
        };
        if (parseMode) body.parse_mode = parseMode;

        const result = await this.apiCall('editMessageText', body);
        if (!result.ok && parseMode) {
            // Retry without parse mode
            await this.apiCall('editMessageText', {
                chat_id: chatId,
                message_id: messageId,
                text: text.substring(0, 4096),
            });
        }
        return result.ok;
    }

    async sendChatAction(chatId: number, action: string = 'typing'): Promise<void> {
        await this.apiCall('sendChatAction', { chat_id: chatId, action }).catch(() => {});
    }

    private sleep(ms: number): Promise<void> {
        return new Promise(resolve => setTimeout(resolve, ms));
    }
}
