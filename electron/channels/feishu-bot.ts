/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * Feishu (飞书/Lark) Bot Adapter for Alma
 *
 * All transport goes through the official lark-cli (github.com/larksuite/cli):
 * - Events: `lark-cli event consume im.message.receive_v1` (NDJSON stream over
 *   the CLI's WebSocket event bus daemon — no public IP or webhook required)
 * - API calls: `lark-cli api ...` / `lark-cli im +...` (token management,
 *   refresh and Feishu-vs-Lark domain routing are handled by the CLI)
 *
 * Credentials are provisioned by scanning a single QR code (see
 * lark-cli-manager.ts); no app_id/app_secret is stored in Alma.
 */

import * as fs from 'fs';
import * as path from 'path';
import * as os from 'os';
import { spawn, ChildProcess } from 'child_process';
import { larkCliManager } from './lark-cli-manager';

export interface FeishuSettings {
    enabled: boolean;
    /** Brand of the connected tenant: feishu (CN) or lark (international) */
    brand?: 'feishu' | 'lark';
    /** @deprecated Legacy manual credentials — connection now uses lark-cli QR flow */
    appId?: string;
    /** @deprecated Legacy manual credentials — connection now uses lark-cli QR flow */
    appSecret?: string;
    /** @deprecated Not needed in WebSocket mode */
    verificationToken?: string;
    /** @deprecated Not needed in WebSocket mode */
    encryptKey?: string;
    defaultModel?: string;
}

interface GroupMessage {
    from: string;
    text: string;
    isBot: boolean;
    timestamp: number;
    messageId?: string;
    username?: string;
    userId?: string;
}

function debugLog(msg: string, ...args: unknown[]) {
    const line = `${new Date().toISOString()} ${msg} ${args.map(a => (typeof a === 'object' ? JSON.stringify(a) : String(a))).join(' ')}\n`;
    try {
        const logDir = path.join(os.tmpdir(), 'alma-logs');
        if (!fs.existsSync(logDir)) fs.mkdirSync(logDir, { recursive: true });
        const date = new Date().toISOString().slice(0, 10);
        const logFile = path.join(logDir, `feishu-bot-${date}.log`);
        fs.appendFileSync(logFile, line);
    } catch {
        /* ignore */
    }
    console.log(msg, ...args);
}

export class FeishuBot {
    private botOpenId: string | null = null;
    private running = false;
    private startedAt: number | null = null;
    private lastEventTime: number | null = null;
    private consumerProcess: ChildProcess | null = null;
    private consumerRestartTimer: ReturnType<typeof setTimeout> | null = null;
    private consumerRestartDelayMs = 5_000;
    private healthCheckTimer: ReturnType<typeof setInterval> | null = null;
    private consecutiveHealthFailures = 0;
    private static readonly HEALTH_CHECK_INTERVAL_MS = 60_000;
    private static readonly MAX_SILENCE_MS = 5 * 60 * 1000;
    private static readonly MAX_CONSUMER_RESTART_DELAY_MS = 60_000;
    private groupHistory: Map<string, GroupMessage[]> = new Map();
    private lastBotReplyTime: Map<string, number> = new Map();
    private skippedMessages: Map<string, GroupMessage[]> = new Map();
    private processedEvents: Set<string> = new Set(); // 去重
    private static readonly GROUP_HISTORY_MAX = 50;
    private static readonly GROUP_HISTORY_TTL_MS = 2 * 60 * 60 * 1000;
    private static readonly STATE_FILE = path.join(os.homedir(), '.config', 'alma', 'groups', 'feishu-state.json');
    private stateSaveTimer: ReturnType<typeof setTimeout> | null = null;

    private onMessage: (
        chatId: string,
        userId: string,
        text: string,
        username?: string,
        messageId?: string,
        imagePaths?: string[],
        isGroup?: boolean,
        replyToMessageId?: string
    ) => void;
    private onCommand: (chatId: string, userId: string, command: string, args: string) => void;

    constructor(
        _settings: FeishuSettings,
        opts: {
            onMessage: (
                chatId: string,
                userId: string,
                text: string,
                username?: string,
                messageId?: string,
                imagePaths?: string[],
                isGroup?: boolean,
                replyToMessageId?: string
            ) => void;
            onCommand: (chatId: string, userId: string, command: string, args: string) => void;
        }
    ) {
        this.onMessage = opts.onMessage;
        this.onCommand = opts.onCommand;
        this.loadState();
    }

    // ── lark-cli helpers ──

    /** Run `lark-cli api METHOD PATH` as bot identity and return the response data. */
    private async api(
        method: string,
        apiPath: string,
        opts: { params?: any; data?: any; cwd?: string; output?: string; timeoutMs?: number } = {}
    ): Promise<any> {
        const args = ['api', method, apiPath, '--as', 'bot'];
        if (opts.params) args.push('--params', JSON.stringify(opts.params));
        if (opts.data) args.push('--data', JSON.stringify(opts.data));
        if (opts.output) args.push('--output', opts.output);
        const res = await larkCliManager.run(args, { cwd: opts.cwd, timeoutMs: opts.timeoutMs ?? 60_000 });
        if (opts.output) {
            if (res.code !== 0) throw new Error(`lark-cli api ${method} ${apiPath} failed: ${(res.stderr || res.stdout).slice(0, 300)}`);
            return null;
        }
        return this.parseApiResult(res.code, res.stdout, res.stderr, `api ${method} ${apiPath}`);
    }

    /** Run a lark-cli shortcut command (e.g. `im +messages-send ...`) and return the response data. */
    private async shortcut(args: string[], opts: { cwd?: string; timeoutMs?: number } = {}): Promise<any> {
        const res = await larkCliManager.run(args, { cwd: opts.cwd, timeoutMs: opts.timeoutMs ?? 120_000 });
        return this.parseApiResult(res.code, res.stdout, res.stderr, args.slice(0, 2).join(' '));
    }

    private parseApiResult(code: number, stdout: string, stderr: string, label: string): any {
        const parsed = larkCliManager.parseJson(stdout) ?? larkCliManager.parseJson(stderr);
        if (parsed && parsed.ok === false) {
            const msg = parsed.error?.message || JSON.stringify(parsed.error || parsed).slice(0, 300);
            throw new Error(`lark-cli ${label} failed: ${msg}`);
        }
        if (parsed && typeof parsed.code === 'number' && parsed.code !== 0) {
            throw new Error(`lark-cli ${label} API error ${parsed.code}: ${parsed.msg || ''}`);
        }
        if (code !== 0) {
            throw new Error(`lark-cli ${label} exited ${code}: ${(stderr || stdout).slice(0, 300)}`);
        }
        if (parsed && parsed.data !== undefined) return parsed.data;
        return parsed;
    }

    // ── Event Handler ──

    private async handleConsumeEvent(ev: any): Promise<void> {
        this.lastEventTime = Date.now();

        const messageId: string | undefined = ev.message_id || ev.id;
        if (!messageId) return;

        const eventId: string = ev.event_id || `${messageId}_${ev.timestamp || ''}`;
        if (this.processedEvents.has(eventId)) {
            debugLog('[FeishuBot] Duplicate event ignored:', eventId);
            return;
        }
        this.processedEvents.add(eventId);
        if (this.processedEvents.size > 1000) {
            const arr = Array.from(this.processedEvents);
            this.processedEvents = new Set(arr.slice(-500));
        }

        // The consume stream is flattened/lossy (no mentions, parent_id or raw
        // content) — fetch the full message for fidelity.
        let event: any | null = null;
        try {
            const data = await this.api('GET', `/open-apis/im/v1/messages/${messageId}`);
            const item = data?.items?.[0];
            if (item) {
                event = {
                    sender: {
                        sender_type: item.sender?.sender_type,
                        sender_id: { open_id: item.sender?.id || ev.sender_id || '' },
                    },
                    message: {
                        message_id: item.message_id || messageId,
                        chat_id: item.chat_id || ev.chat_id,
                        chat_type: ev.chat_type,
                        message_type: item.msg_type || ev.message_type,
                        content: item.body?.content ?? '',
                        mentions: (item.mentions || []).map((m: any) => ({
                            key: m.key,
                            id: { open_id: m.id },
                            name: m.name,
                        })),
                        parent_id: item.parent_id,
                        root_id: item.root_id,
                    },
                };
            }
        } catch (err) {
            debugLog('[FeishuBot] Failed to fetch full message, using flattened event:', err instanceof Error ? err.message : err);
        }

        if (!event) {
            // Fallback: build a minimal event from the flattened payload
            event = {
                sender: { sender_type: 'user', sender_id: { open_id: ev.sender_id || '' } },
                message: {
                    message_id: messageId,
                    chat_id: ev.chat_id,
                    chat_type: ev.chat_type,
                    message_type: ev.message_type,
                    content: ev.content ?? '',
                    mentions: [],
                },
            };
        }

        await this.handleMessageEvent(event);
    }

    private async handleMessageEvent(event: any): Promise<void> {
        this.lastEventTime = Date.now();

        const sender = event.sender;
        const message = event.message;

        if (!sender || !message) return;

        debugLog(
            `[FeishuBot] Received message: type=${message.message_type}, chatType=${message.chat_type}, chatId=${message.chat_id}, content=${message.content?.substring(0, 200)}`
        );

        // 忽略机器人自己的消息
        if (sender.sender_type === 'app') return;

        const userId = sender.sender_id?.open_id || '';
        const chatId = message.chat_id;
        const chatType = message.chat_type; // 'p2p' | 'group'
        const messageId = message.message_id;
        const messageType = message.message_type;
        const isGroup = chatType === 'group';

        let text = '';
        const imagePaths: string[] = [];

        // 解析消息内容
        try {
            const content = JSON.parse(message.content || '{}');

            if (messageType === 'text') {
                text = content.text || '';
            } else if (messageType === 'image') {
                // 下载图片
                const imageKey = content.image_key;
                debugLog(`[FeishuBot] Image message received, image_key=${imageKey}`);
                if (imageKey) {
                    const localPath = await this.downloadImage(imageKey, messageId);
                    debugLog(`[FeishuBot] Image downloaded: ${localPath}`);
                    if (localPath) imagePaths.push(localPath);
                }
                text = '[图片]';
            } else if (messageType === 'file') {
                text = `[文件: ${content.file_name || 'unknown'}]`;
            } else if (messageType === 'post') {
                // 富文本消息，提取文本和图片
                const postContent = this.extractPostContent(content);
                text = postContent.text;
                for (const imgKey of postContent.imageKeys) {
                    debugLog(`[FeishuBot] Post image found, image_key=${imgKey}`);
                    const localPath = await this.downloadImage(imgKey, messageId);
                    debugLog(`[FeishuBot] Post image downloaded: ${localPath}`);
                    if (localPath) imagePaths.push(localPath);
                }
                if (!text && imagePaths.length > 0) text = '[图片]';
            } else {
                text = `[${messageType}]`;
            }
        } catch {
            text = message.content || '';
        }

        // 群聊：检查是否 @了机器人
        if (isGroup) {
            const mentions = message.mentions || [];
            const isMentioned = mentions.some((m: any) => m.id?.open_id === this.botOpenId || m.name === 'Alma');
            const isNameMentioned = text.toLowerCase().includes('alma');

            // 去除 @mention 标记
            for (const mention of mentions) {
                text = text.replace(mention.key, '').trim();
            }

            const senderName = mentions.find((m: any) => m.id?.open_id === userId)?.name || userId;

            // 记录群聊历史
            this.addToGroupHistory(chatId, senderName, text || '[media]', false, undefined, userId, messageId);

            if (!isMentioned && !isNameMentioned) {
                // 未被 @ 且未提到名字，不响应 — track as skipped for heartbeat patrol
                if (!this.skippedMessages.has(chatId)) this.skippedMessages.set(chatId, []);
                const skippedList = this.skippedMessages.get(chatId)!;
                skippedList.push({ from: senderName, text: text || '[media]', isBot: false, timestamp: Date.now() });
                while (skippedList.length > 20) skippedList.shift();
                return;
            }

            // 添加发送者标识
            const userIdTag = ` [id:${userId}]`;
            const msgIdTag = ` [msg:${messageId}]`;
            text = `[From: ${senderName}${userIdTag}${msgIdTag}] ${text}`;
        } else {
            text = `[msg:${messageId}] ${text}`;
        }

        // 处理命令
        if (text.startsWith('/') || text.startsWith('!')) {
            const cmdText = text.replace(/^\[.*?\]\s*/, '').trim(); // 移除前缀
            if (cmdText.startsWith('/') || cmdText.startsWith('!')) {
                const rest = cmdText.substring(1);
                const spaceIdx = rest.indexOf(' ');
                const command = spaceIdx > 0 ? rest.substring(0, spaceIdx) : rest;
                const args = spaceIdx > 0 ? rest.substring(spaceIdx + 1).trim() : '';
                this.onCommand(chatId, userId, command.toLowerCase(), args);
                return;
            }
        }

        // Reply context: if the user is replying to a message, include the replied message id
        const replyToMessageId = message.parent_id || message.root_id;

        // If replying, try to include the quoted message content in the prompt
        if (replyToMessageId) {
            const history = this.groupHistory.get(chatId) || [];
            const replied = history.find(m => m.messageId === replyToMessageId);
            if (replied?.text) {
                text = `${text}\n\n[Replying to ${replied.from}'s message: "${replied.text}"]`;
            }
        }

        this.onMessage(chatId, userId, text, undefined, messageId, imagePaths.length > 0 ? imagePaths : undefined, isGroup, replyToMessageId);
    }

    private extractPostContent(content: any): { text: string; imageKeys: string[] } {
        // 富文本 post 格式: { title, content: [[{tag, text}, ...], ...] }
        const parts: string[] = [];
        const imageKeys: string[] = [];
        if (content.title) parts.push(content.title);
        if (Array.isArray(content.content)) {
            for (const line of content.content) {
                if (Array.isArray(line)) {
                    for (const item of line) {
                        if (item.tag === 'text' && item.text) parts.push(item.text);
                        else if (item.tag === 'at' && item.user_name) parts.push(`@${item.user_name}`);
                        else if (item.tag === 'a' && item.text) parts.push(item.text);
                        else if (item.tag === 'img' && item.image_key) imageKeys.push(item.image_key);
                    }
                }
            }
        }
        return { text: parts.join(' ').trim(), imageKeys };
    }

    // ── Image Download ──

    private async downloadImage(imageKey: string, messageId?: string): Promise<string | null> {
        try {
            const mediaDir = path.join(os.homedir(), '.config', 'alma', 'groups', 'media');
            if (!fs.existsSync(mediaDir)) fs.mkdirSync(mediaDir, { recursive: true });
            const fileName = `feishu_${Date.now()}_${imageKey}.jpg`;
            const localPath = path.join(mediaDir, fileName);

            // For user-sent images, use the message-resource download (relative
            // output path required by lark-cli — run with cwd = mediaDir)
            if (messageId) {
                try {
                    await this.shortcut(
                        [
                            'im',
                            '+messages-resources-download',
                            '--message-id',
                            messageId,
                            '--file-key',
                            imageKey,
                            '--type',
                            'image',
                            '--output',
                            fileName,
                            '--as',
                            'bot',
                        ],
                        { cwd: mediaDir }
                    );
                    if (fs.existsSync(localPath)) return localPath;
                } catch (err) {
                    debugLog('[FeishuBot] message-resource download failed:', err instanceof Error ? err.message : err);
                }
            }

            // Fallback: image API (only works for bot-uploaded images)
            await this.api('GET', `/open-apis/im/v1/images/${imageKey}`, { cwd: mediaDir, output: fileName });
            return fs.existsSync(localPath) ? localPath : null;
        } catch (err) {
            debugLog('[FeishuBot] Image download error:', err instanceof Error ? err.message : err);
            return null;
        }
    }

    // ── Send Methods ──

    async sendMessage(chatId: string, text: string, replyToMessageId?: string): Promise<string | null> {
        try {
            let data: any;
            if (replyToMessageId) {
                data = await this.api('POST', `/open-apis/im/v1/messages/${replyToMessageId}/reply`, {
                    data: { msg_type: 'text', content: JSON.stringify({ text }) },
                });
            } else {
                data = await this.api('POST', '/open-apis/im/v1/messages', {
                    params: { receive_id_type: 'chat_id' },
                    data: { receive_id: chatId, msg_type: 'text', content: JSON.stringify({ text }) },
                });
            }

            const sentMessageId = data?.message_id || null;
            this.addToGroupHistory(chatId, 'Alma', text.substring(0, 200), true, undefined, undefined, sentMessageId || undefined);
            this.lastBotReplyTime.set(chatId, Date.now());
            this.saveState();
            return sentMessageId;
        } catch (err) {
            debugLog('[FeishuBot] sendMessage error:', err instanceof Error ? err.message : err);
            return null;
        }
    }

    async sendPhoto(chatId: string, filePath: string, caption?: string): Promise<string | null> {
        try {
            // lark-cli uploads the local image and sends it in one step
            // (paths must be cwd-relative — run with cwd = file's directory)
            const data = await this.shortcut(['im', '+messages-send', '--chat-id', chatId, '--image', path.basename(filePath), '--as', 'bot'], {
                cwd: path.dirname(filePath),
            });

            // 如果有 caption，额外发送文字消息
            if (caption) {
                await this.sendMessage(chatId, caption);
            }

            this.addToGroupHistory(chatId, 'Alma', caption || '[photo]', true);
            return data?.message_id || null;
        } catch (err) {
            debugLog('[FeishuBot] sendPhoto error:', err instanceof Error ? err.message : err);
            return null;
        }
    }

    async sendFile(chatId: string, filePath: string, caption?: string): Promise<string | null> {
        const fileName = path.basename(filePath);
        try {
            const data = await this.shortcut(['im', '+messages-send', '--chat-id', chatId, '--file', fileName, '--as', 'bot'], {
                cwd: path.dirname(filePath),
            });

            if (caption) {
                await this.sendMessage(chatId, caption);
            }

            this.addToGroupHistory(chatId, 'Alma', caption || `[file: ${fileName}]`, true);
            debugLog(`[FeishuBot] File sent: ${fileName}`);
            return data?.message_id || null;
        } catch (err) {
            debugLog('[FeishuBot] sendFile error:', err instanceof Error ? err.message : err);
            // Fallback to text message with filename
            return this.sendMessage(chatId, caption ? `${caption}\n📎 ${fileName}` : `📎 ${fileName}`);
        }
    }

    async setReaction(messageId: string, emojiType: string): Promise<boolean> {
        try {
            await this.api('POST', `/open-apis/im/v1/messages/${messageId}/reactions`, {
                data: { reaction_type: { emoji_type: emojiType } },
            });
            return true;
        } catch (err) {
            debugLog('[FeishuBot] setReaction error:', err instanceof Error ? err.message : err);
            return false;
        }
    }

    // ── Group History ──

    addToGroupHistory(chatId: string, senderName: string, text: string, isBot: boolean, username?: string, userId?: string, messageId?: string): void {
        const history = this.groupHistory.get(chatId) || [];
        history.push({
            from: senderName,
            text: text.substring(0, 500),
            isBot,
            timestamp: Date.now(),
            messageId,
            username,
            userId,
        });

        const now = Date.now();
        const filtered = history.filter(m => now - m.timestamp < FeishuBot.GROUP_HISTORY_TTL_MS).slice(-FeishuBot.GROUP_HISTORY_MAX);
        this.groupHistory.set(chatId, filtered);
        this.saveState();
    }

    getRecentGroupMessages(chatId: string, limit = 20): GroupMessage[] {
        const history = this.groupHistory.get(chatId) || [];
        return history.slice(-limit);
    }

    getGroupChatStatus(): Array<{
        chatId: string;
        platform: 'feishu';
        skippedCount: number;
        recentMessages: GroupMessage[];
        lastBotReply: number | null;
        minutesSinceLastBotReply: number | null;
        minutesSinceLastMessage: number | null;
    }> {
        const now = Date.now();
        const result: Array<{
            chatId: string;
            platform: 'feishu';
            skippedCount: number;
            recentMessages: GroupMessage[];
            lastBotReply: number | null;
            minutesSinceLastBotReply: number | null;
            minutesSinceLastMessage: number | null;
        }> = [];

        const allChatIds = new Set([...Array.from(this.groupHistory.keys()), ...Array.from(this.skippedMessages.keys())]);

        for (const channelId of Array.from(allChatIds)) {
            const history = this.groupHistory.get(channelId) || [];
            const skipped = this.skippedMessages.get(channelId) || [];
            const lastBotReply = this.lastBotReplyTime.get(channelId) || null;
            const lastMsg = history.length > 0 ? history[history.length - 1].timestamp : null;

            result.push({
                chatId: channelId,
                platform: 'feishu',
                skippedCount: skipped.length,
                recentMessages: history.slice(-10),
                lastBotReply,
                minutesSinceLastBotReply: lastBotReply ? Math.floor((now - lastBotReply) / 60000) : null,
                minutesSinceLastMessage: lastMsg ? Math.floor((now - lastMsg) / 60000) : null,
            });
        }
        return result;
    }

    clearSkippedMessages(chatId: string): void {
        this.skippedMessages.delete(chatId);
    }

    // ── State Persistence ──

    private loadState(): void {
        try {
            if (!fs.existsSync(FeishuBot.STATE_FILE)) return;
            const raw = JSON.parse(fs.readFileSync(FeishuBot.STATE_FILE, 'utf-8'));
            const now = Date.now();

            if (raw.lastBotReplyTime) {
                for (const [k, v] of Object.entries(raw.lastBotReplyTime)) {
                    this.lastBotReplyTime.set(k, v as number);
                }
            }

            if (raw.groupHistory) {
                for (const [k, msgs] of Object.entries(raw.groupHistory)) {
                    const valid = (msgs as GroupMessage[]).filter(m => now - m.timestamp < FeishuBot.GROUP_HISTORY_TTL_MS);
                    if (valid.length > 0) {
                        this.groupHistory.set(k, valid);
                    }
                }
            }
            debugLog(`[FeishuBot] Loaded state: ${this.lastBotReplyTime.size} reply times, ${this.groupHistory.size} histories`);
        } catch (err) {
            debugLog('[FeishuBot] Failed to load state:', err);
        }
    }

    private saveState(): void {
        if (this.stateSaveTimer) clearTimeout(this.stateSaveTimer);
        this.stateSaveTimer = setTimeout(() => {
            try {
                const dir = path.dirname(FeishuBot.STATE_FILE);
                if (!fs.existsSync(dir)) fs.mkdirSync(dir, { recursive: true });

                const state = {
                    lastBotReplyTime: Object.fromEntries(this.lastBotReplyTime),
                    groupHistory: Object.fromEntries(Array.from(this.groupHistory.entries()).map(([k, v]) => [k, v.slice(-30)])),
                    savedAt: new Date().toISOString(),
                };
                fs.writeFileSync(FeishuBot.STATE_FILE, JSON.stringify(state, null, 2));
            } catch (err) {
                debugLog('[FeishuBot] Failed to save state:', err);
            }
        }, 2000);
    }

    // ── Event Consumer (lark-cli event bus) ──

    private startEventConsumer(): void {
        if (!this.running) return;
        const cli = larkCliManager.findCli();
        if (!cli) {
            debugLog('[FeishuBot] lark-cli not found, cannot consume events');
            return;
        }

        this.stopEventConsumer();

        const child = spawn(cli, ['event', 'consume', 'im.message.receive_v1', '--as', 'bot', '--quiet'], {
            env: (() => {
                const env = { ...process.env };
                delete env.OPENCLAW_HOME;
                delete env.HERMES_HOME;
                return env;
            })(),
            stdio: ['pipe', 'pipe', 'pipe'],
        });
        this.consumerProcess = child;

        let lineBuffer = '';
        child.stdout?.on('data', (d: Buffer) => {
            lineBuffer += d.toString();
            let idx: number;
            while ((idx = lineBuffer.indexOf('\n')) >= 0) {
                const line = lineBuffer.slice(0, idx).trim();
                lineBuffer = lineBuffer.slice(idx + 1);
                if (!line) continue;
                try {
                    const ev = JSON.parse(line);
                    // Healthy stream — reset restart backoff
                    this.consumerRestartDelayMs = 5_000;
                    this.handleConsumeEvent(ev).catch(err => debugLog('[FeishuBot] Event handling error:', err instanceof Error ? err.message : err));
                } catch {
                    debugLog('[FeishuBot] Non-JSON consumer line:', line.slice(0, 200));
                }
            }
        });
        child.stderr?.on('data', (d: Buffer) => {
            const msg = d.toString().trim();
            if (msg) debugLog('[FeishuBot] consumer stderr:', msg.slice(0, 500));
        });

        child.on('error', err => {
            debugLog('[FeishuBot] consumer spawn error:', err.message);
            this.scheduleConsumerRestart();
        });
        child.on('exit', code => {
            if (this.consumerProcess === child) this.consumerProcess = null;
            debugLog(`[FeishuBot] Event consumer exited with code ${code}`);
            this.scheduleConsumerRestart();
        });

        debugLog('[FeishuBot] Event consumer started (im.message.receive_v1)');
    }

    private scheduleConsumerRestart(): void {
        if (!this.running) return;
        if (this.consumerRestartTimer) return;
        const delay = this.consumerRestartDelayMs;
        this.consumerRestartDelayMs = Math.min(this.consumerRestartDelayMs * 2, FeishuBot.MAX_CONSUMER_RESTART_DELAY_MS);
        debugLog(`[FeishuBot] Restarting event consumer in ${delay}ms`);
        this.consumerRestartTimer = setTimeout(() => {
            this.consumerRestartTimer = null;
            this.startEventConsumer();
        }, delay);
    }

    private stopEventConsumer(): void {
        if (this.consumerRestartTimer) {
            clearTimeout(this.consumerRestartTimer);
            this.consumerRestartTimer = null;
        }
        if (this.consumerProcess) {
            const proc = this.consumerProcess;
            this.consumerProcess = null;
            try {
                proc.kill('SIGTERM');
            } catch {
                /* ignore */
            }
        }
    }

    // ── Health Check ──

    private startHealthCheck(): void {
        if (this.healthCheckTimer) clearInterval(this.healthCheckTimer);
        this.consecutiveHealthFailures = 0;

        this.healthCheckTimer = setInterval(async () => {
            if (!this.running) return;

            // Consumer process died and restart loop stalled? Kick it.
            if (!this.consumerProcess && !this.consumerRestartTimer) {
                debugLog('[FeishuBot] Event consumer not running, restarting...');
                this.startEventConsumer();
                return;
            }

            const now = Date.now();
            const silenceMs = this.lastEventTime ? now - this.lastEventTime : now - (this.startedAt || now);

            // If we've received events recently, connection is alive
            if (silenceMs < FeishuBot.MAX_SILENCE_MS) {
                this.consecutiveHealthFailures = 0;
                return;
            }

            // Long silence — verify connectivity with a lightweight API call
            debugLog(`[FeishuBot] No events for ${Math.round(silenceMs / 1000)}s, checking connectivity...`);
            try {
                const data = await this.api('GET', '/open-apis/bot/v3/info', { timeoutMs: 20_000 });
                if (data?.bot || data) {
                    this.consecutiveHealthFailures = 0;
                    debugLog('[FeishuBot] Health check passed (API reachable, connection likely idle)');
                    return;
                }
                this.consecutiveHealthFailures++;
            } catch (err) {
                this.consecutiveHealthFailures++;
                debugLog(`[FeishuBot] Health check failed: ${err instanceof Error ? err.message : err}, failures=${this.consecutiveHealthFailures}`);
            }

            // After 3 consecutive failures, restart the event consumer
            if (this.consecutiveHealthFailures >= 3) {
                debugLog('[FeishuBot] 3 consecutive health check failures, restarting event consumer...');
                this.consecutiveHealthFailures = 0;
                this.startEventConsumer();
            }
        }, FeishuBot.HEALTH_CHECK_INTERVAL_MS);
    }

    // ── Lifecycle ──

    async start(): Promise<void> {
        if (this.running && this.consumerProcess) return;
        this.running = true;
        this.startedAt = Date.now();

        // 获取机器人自身信息（也验证 lark-cli 连接是否就绪）
        try {
            const data = await this.api('GET', '/open-apis/bot/v3/info', { timeoutMs: 30_000 });
            const bot = data?.bot || data;
            if (bot?.open_id) {
                this.botOpenId = bot.open_id;
                debugLog(`[FeishuBot] Bot info: ${bot.app_name || ''} (open_id: ${this.botOpenId})`);
            }
        } catch (err) {
            debugLog('[FeishuBot] Failed to get bot info:', err instanceof Error ? err.message : err);
        }

        this.startEventConsumer();
        this.startHealthCheck();

        debugLog('[FeishuBot] Started via lark-cli event bus (health check enabled)');
    }

    async stop(): Promise<void> {
        this.running = false;

        if (this.healthCheckTimer) {
            clearInterval(this.healthCheckTimer);
            this.healthCheckTimer = null;
        }

        this.stopEventConsumer();

        // Stop the CLI's background event bus daemon as well
        try {
            await larkCliManager.run(['event', 'stop'], { timeoutMs: 15_000 });
        } catch {
            /* ignore */
        }

        debugLog('[FeishuBot] Stopped');
    }

    isRunning(): boolean {
        if (!this.running) return false;
        // Consumer may be mid-restart; treat "running with restart pending" as alive
        return this.consumerProcess !== null || this.consumerRestartTimer !== null;
    }

    getBotOpenId(): string | null {
        return this.botOpenId;
    }

    getStatus(): {
        running: boolean;
        startedAt: number | null;
        lastEventTime: number | null;
        wsConnected: boolean;
        consecutiveHealthFailures: number;
        logFile: string;
    } {
        const date = new Date().toISOString().slice(0, 10);
        const logFile = path.join(os.tmpdir(), 'alma-logs', `feishu-bot-${date}.log`);
        return {
            running: this.running,
            startedAt: this.startedAt,
            lastEventTime: this.lastEventTime,
            wsConnected: this.consumerProcess !== null,
            consecutiveHealthFailures: this.consecutiveHealthFailures,
            logFile,
        };
    }
}
