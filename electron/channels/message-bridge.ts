/**
 * Message Bridge
 *
 * Bridges messages between Telegram and Alma.
 * Connects to Alma's WebSocket to trigger generation and receive streaming updates.
 * Progressively edits Telegram messages as the response streams in.
 */

import { WebSocket } from 'ws';
import { TelegramBot, type TelegramSettings } from './telegram-bot';
import { channelMappingService } from './channel-mapping';
import { databaseService } from '../database-sqlite';

interface ActiveGeneration {
    chatId: number;
    threadId: string;
    telegramMessageId: number | null;
    accumulatedText: string;
    lastEditTime: number;
    toolStatus: string[];
    completed: boolean;
}

const EDIT_INTERVAL_MS = 2000; // Edit message every 2 seconds

export class MessageBridge {
    private bot: TelegramBot | null = null;
    private ws: WebSocket | null = null;
    private settings: TelegramSettings;
    private port: number;
    private activeGenerations = new Map<string, ActiveGeneration>(); // threadId -> generation
    private editTimers = new Map<string, NodeJS.Timeout>();
    private reconnectTimer: NodeJS.Timeout | null = null;

    constructor(settings: TelegramSettings, port: number) {
        this.settings = settings;
        this.port = port;
    }

    async start(): Promise<void> {
        if (!this.settings.enabled || !this.settings.botToken) {
            console.log('[MessageBridge] Telegram not enabled or no token');
            return;
        }

        this.bot = new TelegramBot(this.settings.botToken, {
            allowedUserIds: this.settings.allowedUserIds,
            onMessage: (chatId, userId, text, username) => this.handleMessage(chatId, userId, text, username),
            onCommand: (chatId, userId, command, args) => this.handleCommand(chatId, userId, command, args),
        });

        this.connectWebSocket();
        await this.bot.start();
        console.log('[MessageBridge] Started');
    }

    async stop(): Promise<void> {
        await this.bot?.stop();
        this.bot = null;
        this.ws?.close();
        this.ws = null;
        if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
        for (const timer of this.editTimers.values()) clearTimeout(timer);
        this.editTimers.clear();
        this.activeGenerations.clear();
        console.log('[MessageBridge] Stopped');
    }

    isRunning(): boolean {
        return this.bot?.isRunning() ?? false;
    }

    updateSettings(settings: TelegramSettings, port: number): void {
        this.settings = settings;
        this.port = port;
    }

    private connectWebSocket(): void {
        if (this.ws) {
            this.ws.close();
        }

        this.ws = new WebSocket(`ws://127.0.0.1:${this.port}/ws/threads`);

        this.ws.on('open', () => {
            console.log('[MessageBridge] WebSocket connected');
        });

        this.ws.on('message', (data) => {
            try {
                const msg = JSON.parse(data.toString());
                this.handleWsMessage(msg);
            } catch (err) {
                console.error('[MessageBridge] WS parse error:', err);
            }
        });

        this.ws.on('close', () => {
            console.log('[MessageBridge] WebSocket disconnected');
            this.scheduleReconnect();
        });

        this.ws.on('error', (err) => {
            console.error('[MessageBridge] WebSocket error:', err.message);
        });
    }

    private scheduleReconnect(): void {
        if (!this.bot?.isRunning()) return;
        if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
        this.reconnectTimer = setTimeout(() => this.connectWebSocket(), 3000);
    }

    private async handleMessage(chatId: number, userId: number, text: string, username?: string): Promise<void> {
        try {
            // Get default model from settings
            const settingsRow = databaseService.getSettings();
            const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
            const defaultModel = settings?.chat?.defaultModel;

            // Find or create thread
            const { threadId, isNew } = await channelMappingService.getOrCreateMapping(
                'telegram',
                String(chatId),
                String(userId),
                defaultModel
            );

            // If new thread and we have a username, set a better title
            if (isNew && username) {
                databaseService.updateThread(threadId, { title: `Telegram: ${username}` });
            }

            // Check if already generating for this thread
            if (this.activeGenerations.has(threadId)) {
                await this.bot?.sendMessage(chatId, '⏳ Still generating a response. Please wait or send /stop to cancel.');
                return;
            }

            // Send typing indicator
            await this.bot?.sendChatAction(chatId, 'typing');

            // Send initial "thinking" message
            const thinkingMsgId = await this.bot?.sendMessage(chatId, '⏳ Thinking...');

            // Set up active generation tracking
            this.activeGenerations.set(threadId, {
                chatId,
                threadId,
                telegramMessageId: thinkingMsgId ?? null,
                accumulatedText: '',
                lastEditTime: Date.now(),
                toolStatus: [],
                completed: false,
            });

            // Get thread to find model
            const thread = databaseService.getThreadById(threadId);
            const model = thread?.model || defaultModel;

            if (!model) {
                await this.bot?.editMessage(chatId, thinkingMsgId!, '❌ No model configured. Please set a default model in Alma settings.');
                this.activeGenerations.delete(threadId);
                return;
            }

            // Trigger generation via WebSocket
            if (this.ws?.readyState === WebSocket.OPEN) {
                this.ws.send(JSON.stringify({
                    type: 'generate_response',
                    data: {
                        threadId,
                        model,
                        userMessage: text,
                    },
                }));
            } else {
                await this.bot?.editMessage(chatId, thinkingMsgId!, '❌ Internal connection error. Please try again.');
                this.activeGenerations.delete(threadId);
            }
        } catch (err) {
            console.error('[MessageBridge] handleMessage error:', err);
            await this.bot?.sendMessage(chatId, '❌ An error occurred. Please try again.').catch(() => {});
        }
    }

    private async handleCommand(chatId: number, userId: number, command: string, args: string): Promise<void> {
        try {
            switch (command) {
                case 'start': {
                    await this.bot?.sendMessage(chatId,
                        '👋 Welcome to Alma!\n\n' +
                        'Send me any message and I\'ll respond using AI.\n\n' +
                        'Commands:\n' +
                        '/new [title] - Start a new conversation\n' +
                        '/threads - List your conversations\n' +
                        '/thread <number> - Switch to a conversation\n' +
                        '/stop - Stop current generation\n' +
                        '/model - Show current model'
                    );
                    break;
                }

                case 'new': {
                    const title = args || 'New Chat';
                    const settingsRow = databaseService.getSettings();
                    const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
                    const defaultModel = settings?.chat?.defaultModel;

                    const thread = databaseService.createThread(title, defaultModel);

                    // Set as active
                    channelMappingService.setActiveThread('telegram', String(chatId), String(userId), thread.id);

                    await this.bot?.sendMessage(chatId, `✅ New conversation created: "${title}"\nYou can start chatting now.`);
                    break;
                }

                case 'threads': {
                    const mappings = channelMappingService.getUserMappings('telegram', String(userId));
                    if (mappings.length === 0) {
                        await this.bot?.sendMessage(chatId, 'No conversations yet. Just send a message to start one!');
                        break;
                    }

                    let text = '📋 Your conversations:\n\n';
                    for (let i = 0; i < mappings.length; i++) {
                        const m = mappings[i];
                        const thread = databaseService.getThreadById(m.threadId);
                        const active = m.isActive ? ' ✅' : '';
                        text += `${i + 1}. ${thread?.title || 'Untitled'}${active}\n`;
                    }
                    text += '\nUse /thread <number> to switch.';
                    await this.bot?.sendMessage(chatId, text);
                    break;
                }

                case 'thread': {
                    const num = parseInt(args);
                    if (!num || num < 1) {
                        await this.bot?.sendMessage(chatId, 'Usage: /thread <number>\nUse /threads to see the list.');
                        break;
                    }
                    const mappings = channelMappingService.getUserMappings('telegram', String(userId));
                    if (num > mappings.length) {
                        await this.bot?.sendMessage(chatId, `Thread #${num} not found. Use /threads to see available conversations.`);
                        break;
                    }
                    const mapping = mappings[num - 1];
                    channelMappingService.setActiveThread('telegram', String(chatId), String(userId), mapping.threadId);
                    const thread = databaseService.getThreadById(mapping.threadId);
                    await this.bot?.sendMessage(chatId, `✅ Switched to: "${thread?.title || 'Untitled'}"`);
                    break;
                }

                case 'stop': {
                    // Find active generation for this chat
                    for (const [threadId, gen] of this.activeGenerations.entries()) {
                        if (gen.chatId === chatId) {
                            if (this.ws?.readyState === WebSocket.OPEN) {
                                this.ws.send(JSON.stringify({
                                    type: 'stop_generation',
                                    data: { threadId },
                                }));
                            }
                            await this.bot?.sendMessage(chatId, '🛑 Generation stopped.');
                            this.cleanupGeneration(threadId);
                            return;
                        }
                    }
                    await this.bot?.sendMessage(chatId, 'No active generation to stop.');
                    break;
                }

                case 'model': {
                    const settingsRow = databaseService.getSettings();
                    const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
                    const model = settings?.chat?.defaultModel || 'Not set';
                    await this.bot?.sendMessage(chatId, `🤖 Current model: ${model}`);
                    break;
                }

                default:
                    await this.bot?.sendMessage(chatId, `Unknown command: /${command}\nSend /start for help.`);
            }
        } catch (err) {
            console.error('[MessageBridge] handleCommand error:', err);
            await this.bot?.sendMessage(chatId, '❌ Command failed.').catch(() => {});
        }
    }

    private handleWsMessage(msg: { type: string; data: any }): void {
        const { type, data } = msg;

        switch (type) {
            case 'message_delta':
                this.handleMessageDelta(data);
                break;
            case 'message_added':
                // We track by threadId, so we just note the message
                break;
            case 'generation_completed':
                this.handleGenerationCompleted(data);
                break;
            case 'generation_error':
                this.handleGenerationError(data);
                break;
        }
    }

    private handleMessageDelta(data: { messageId: string; threadId: string; deltas: any[] }): void {
        const gen = this.activeGenerations.get(data.threadId);
        if (!gen || gen.completed) return;

        for (const delta of data.deltas) {
            if (delta.type === 'text_append' && delta.partType === 'text') {
                gen.accumulatedText += delta.text;
            } else if (delta.type === 'part_add' && delta.part?.type === 'tool-invocation') {
                const toolName = delta.part.toolInvocation?.toolName || delta.part.toolName || 'unknown';
                gen.toolStatus.push(`🔧 Using: ${toolName}`);
            }
        }

        // Schedule edit if not already scheduled
        this.scheduleEdit(data.threadId);
    }

    private scheduleEdit(threadId: string): void {
        if (this.editTimers.has(threadId)) return;

        const gen = this.activeGenerations.get(threadId);
        if (!gen) return;

        const timeSinceLastEdit = Date.now() - gen.lastEditTime;
        const delay = Math.max(0, EDIT_INTERVAL_MS - timeSinceLastEdit);

        const timer = setTimeout(async () => {
            this.editTimers.delete(threadId);
            await this.flushEdit(threadId);
        }, delay);

        this.editTimers.set(threadId, timer);
    }

    private async flushEdit(threadId: string): Promise<void> {
        const gen = this.activeGenerations.get(threadId);
        if (!gen || !gen.telegramMessageId) return;

        let text = '';

        // Add tool status lines
        if (gen.toolStatus.length > 0) {
            text += gen.toolStatus.join('\n') + '\n\n';
        }

        // Add accumulated response text
        if (gen.accumulatedText) {
            text += gen.accumulatedText;
        }

        if (!text) {
            text = '⏳ Thinking...';
        }

        // Truncate for Telegram limit
        if (text.length > 4000) {
            text = text.substring(0, 4000) + '\n\n... (truncated)';
        }

        try {
            await this.bot?.editMessage(gen.chatId, gen.telegramMessageId, text);
            gen.lastEditTime = Date.now();
        } catch (err) {
            console.error('[MessageBridge] Edit error:', err);
        }
    }

    private async handleGenerationCompleted(data: { threadId: string }): Promise<void> {
        const gen = this.activeGenerations.get(data.threadId);
        if (!gen) return;

        gen.completed = true;

        // Clear pending edit timer and do a final flush
        const timer = this.editTimers.get(data.threadId);
        if (timer) {
            clearTimeout(timer);
            this.editTimers.delete(data.threadId);
        }

        // Final edit with complete text
        await this.flushEdit(data.threadId);

        // If no text was accumulated (e.g., image generation), send a notice
        if (!gen.accumulatedText && gen.telegramMessageId) {
            await this.bot?.editMessage(gen.chatId, gen.telegramMessageId, '✅ Generation completed (no text output).');
        }

        this.activeGenerations.delete(data.threadId);
    }

    private async handleGenerationError(data: { threadId: string; error?: string }): Promise<void> {
        const gen = this.activeGenerations.get(data.threadId);
        if (!gen) return;

        const errorMsg = data.error || 'Unknown error';
        const text = gen.accumulatedText
            ? `${gen.accumulatedText}\n\n❌ Error: ${errorMsg}`
            : `❌ Error: ${errorMsg}`;

        if (gen.telegramMessageId) {
            await this.bot?.editMessage(gen.chatId, gen.telegramMessageId, text).catch(() => {});
        } else {
            await this.bot?.sendMessage(gen.chatId, text).catch(() => {});
        }

        this.cleanupGeneration(data.threadId);
    }

    private cleanupGeneration(threadId: string): void {
        const timer = this.editTimers.get(threadId);
        if (timer) {
            clearTimeout(timer);
            this.editTimers.delete(threadId);
        }
        this.activeGenerations.delete(threadId);
    }
}
