/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * Feishu (飞书/Lark) Bot Adapter for Alma
 *
 * HTTP webhook-based bot for Feishu. Receives events via Express route,
 * sends messages via Feishu Open API.
 */

import * as fs from 'fs';
import * as path from 'path';
import * as os from 'os';
import * as crypto from 'crypto';
import type { Application, Request, Response } from 'express';

export interface FeishuSettings {
    enabled: boolean;
    appId: string;
    appSecret: string;
    verificationToken?: string;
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

interface TokenCache {
    token: string;
    expiresAt: number;
}

function debugLog(msg: string, ...args: unknown[]) {
    const line = `${new Date().toISOString()} ${msg} ${args.map(a => (typeof a === 'object' ? JSON.stringify(a) : String(a))).join(' ')}\n`;
    try {
        fs.appendFileSync('/tmp/alma-feishu-bridge-debug.log', line);
    } catch {
        /* ignore */
    }
    console.log(msg, ...args);
}

export class FeishuBot {
    private appId: string;
    private appSecret: string;
    private encryptKey?: string;
    private tokenCache: TokenCache | null = null;
    private botOpenId: string | null = null;
    private running = false;
    private groupHistory: Map<string, GroupMessage[]> = new Map();
    private lastBotReplyTime: Map<string, number> = new Map();
    private skippedMessages: Map<string, GroupMessage[]> = new Map();
    private processedEvents: Set<string> = new Set(); // 去重
    private static readonly GROUP_HISTORY_MAX = 50;
    private static readonly GROUP_HISTORY_TTL_MS = 2 * 60 * 60 * 1000;
    private static readonly STATE_FILE = path.join(os.homedir(), '.config', 'alma', 'groups', 'feishu-state.json');
    private stateSaveTimer: ReturnType<typeof setTimeout> | null = null;

    private onMessage: (chatId: string, userId: string, text: string, username?: string, messageId?: string, imagePaths?: string[]) => void;
    private onCommand: (chatId: string, userId: string, command: string, args: string) => void;

    constructor(
        settings: FeishuSettings,
        opts: {
            onMessage: (chatId: string, userId: string, text: string, username?: string, messageId?: string, imagePaths?: string[]) => void;
            onCommand: (chatId: string, userId: string, command: string, args: string) => void;
        }
    ) {
        this.appId = settings.appId;
        this.appSecret = settings.appSecret;
        this.encryptKey = settings.encryptKey;
        this.onMessage = opts.onMessage;
        this.onCommand = opts.onCommand;
        this.loadState();
    }

    // ── Token Management ──

    private async getTenantAccessToken(): Promise<string> {
        if (this.tokenCache && Date.now() < this.tokenCache.expiresAt) {
            return this.tokenCache.token;
        }

        const resp = await fetch('https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ app_id: this.appId, app_secret: this.appSecret }),
        });
        const data = await resp.json();
        if (data.code !== 0) {
            throw new Error(`Failed to get tenant_access_token: ${data.msg}`);
        }

        this.tokenCache = {
            token: data.tenant_access_token,
            expiresAt: Date.now() + (data.expire - 300) * 1000, // 提前5分钟刷新
        };
        debugLog('[FeishuBot] Got tenant_access_token, expires in', data.expire, 'seconds');
        return this.tokenCache.token;
    }

    // ── Event Decryption ──

    private decryptEvent(encrypt: string): any {
        if (!this.encryptKey) return null;
        const key = crypto.createHash('sha256').update(this.encryptKey).digest();
        const encryptBuffer = Buffer.from(encrypt, 'base64');
        const iv = encryptBuffer.subarray(0, 16);
        const encrypted = encryptBuffer.subarray(16);
        const decipher = crypto.createDecipheriv('aes-256-cbc', key, iv);
        let decrypted = decipher.update(encrypted, undefined, 'utf-8');
        decrypted += decipher.final('utf-8');
        return JSON.parse(decrypted);
    }

    // ── Webhook Handler ──

    registerRoutes(app: Application): void {
        app.post('/api/feishu/webhook', (req: Request, res: Response) => {
            this.handleWebhook(req, res);
        });
    }

    private async handleWebhook(req: Request, res: Response): Promise<void> {
        try {
            let body = req.body;

            // 处理加密事件
            if (body.encrypt) {
                body = this.decryptEvent(body.encrypt);
                if (!body) {
                    res.status(400).json({ error: 'Decryption failed' });
                    return;
                }
            }

            // URL 验证 challenge
            if (body.type === 'url_verification') {
                debugLog('[FeishuBot] URL verification challenge');
                res.json({ challenge: body.challenge });
                return;
            }

            // 立即返回 200，避免飞书重试
            res.json({ code: 0 });

            // Schema 2.0 事件
            if (body.schema === '2.0' && body.header) {
                const eventId = body.header.event_id;

                // 事件去重
                if (this.processedEvents.has(eventId)) {
                    debugLog('[FeishuBot] Duplicate event ignored:', eventId);
                    return;
                }
                this.processedEvents.add(eventId);
                // 清理旧事件 ID（保留最近 1000 条）
                if (this.processedEvents.size > 1000) {
                    const arr = Array.from(this.processedEvents);
                    this.processedEvents = new Set(arr.slice(-500));
                }

                const eventType = body.header.event_type;
                if (eventType === 'im.message.receive_v1') {
                    await this.handleMessageEvent(body.event);
                }
            }
        } catch (err) {
            debugLog('[FeishuBot] Webhook error:', err instanceof Error ? err.message : err);
        }
    }

    private async handleMessageEvent(event: any): Promise<void> {
        const sender = event.sender;
        const message = event.message;

        if (!sender || !message) return;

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
                if (imageKey) {
                    const localPath = await this.downloadImage(imageKey);
                    if (localPath) imagePaths.push(localPath);
                }
                text = '[图片]';
            } else if (messageType === 'file') {
                text = `[文件: ${content.file_name || 'unknown'}]`;
            } else if (messageType === 'post') {
                // 富文本消息，提取纯文本
                text = this.extractPostText(content);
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

        this.onMessage(chatId, userId, text, undefined, messageId, imagePaths.length > 0 ? imagePaths : undefined);
    }

    private extractPostText(content: any): string {
        // 富文本 post 格式: { title, content: [[{tag, text}, ...], ...] }
        const parts: string[] = [];
        if (content.title) parts.push(content.title);
        if (Array.isArray(content.content)) {
            for (const line of content.content) {
                if (Array.isArray(line)) {
                    for (const item of line) {
                        if (item.tag === 'text' && item.text) parts.push(item.text);
                        else if (item.tag === 'at' && item.user_name) parts.push(`@${item.user_name}`);
                        else if (item.tag === 'a' && item.text) parts.push(item.text);
                    }
                }
            }
        }
        return parts.join(' ').trim();
    }

    // ── Image Download ──

    private async downloadImage(imageKey: string): Promise<string | null> {
        try {
            const token = await this.getTenantAccessToken();
            const mediaDir = path.join(os.homedir(), '.config', 'alma', 'groups', 'media');
            if (!fs.existsSync(mediaDir)) fs.mkdirSync(mediaDir, { recursive: true });

            const resp = await fetch(`https://open.feishu.cn/open-apis/im/v1/images/${imageKey}`, {
                headers: { Authorization: `Bearer ${token}` },
            });

            if (!resp.ok) {
                debugLog('[FeishuBot] Failed to download image:', resp.status);
                return null;
            }

            const buffer = Buffer.from(await resp.arrayBuffer());
            const localPath = path.join(mediaDir, `feishu_${Date.now()}_${imageKey}.jpg`);
            fs.writeFileSync(localPath, buffer);
            return localPath;
        } catch (err) {
            debugLog('[FeishuBot] Image download error:', err instanceof Error ? err.message : err);
            return null;
        }
    }

    // ── Send Methods ──

    async sendMessage(chatId: string, text: string, replyToMessageId?: string): Promise<string | null> {
        try {
            const token = await this.getTenantAccessToken();
            const url = replyToMessageId
                ? `https://open.feishu.cn/open-apis/im/v1/messages/${replyToMessageId}/reply`
                : `https://open.feishu.cn/open-apis/im/v1/messages?receive_id_type=chat_id`;

            const body: any = {
                msg_type: 'text',
                content: JSON.stringify({ text }),
            };

            if (!replyToMessageId) {
                body.receive_id = chatId;
            }

            const resp = await fetch(url, {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                    Authorization: `Bearer ${token}`,
                },
                body: JSON.stringify(body),
            });

            const data = await resp.json();
            if (data.code !== 0) {
                debugLog('[FeishuBot] sendMessage error:', data.msg);
                return null;
            }

            const sentMessageId = data.data?.message_id;
            this.addToGroupHistory(chatId, 'Alma', text.substring(0, 200), true, undefined, undefined, sentMessageId);
            this.lastBotReplyTime.set(chatId, Date.now());
            this.saveState();
            return sentMessageId || null;
        } catch (err) {
            debugLog('[FeishuBot] sendMessage error:', err instanceof Error ? err.message : err);
            return null;
        }
    }

    async sendPhoto(chatId: string, filePath: string, caption?: string): Promise<string | null> {
        try {
            const token = await this.getTenantAccessToken();

            // 先上传图片获取 image_key
            const imageBuffer = fs.readFileSync(filePath);
            const formData = new FormData();
            formData.append('image_type', 'message');
            formData.append('image', new Blob([imageBuffer]), path.basename(filePath));

            const uploadResp = await fetch('https://open.feishu.cn/open-apis/im/v1/images', {
                method: 'POST',
                headers: { Authorization: `Bearer ${token}` },
                body: formData,
            });
            const uploadData = await uploadResp.json();
            if (uploadData.code !== 0) {
                debugLog('[FeishuBot] Image upload error:', uploadData.msg);
                return null;
            }

            const imageKey = uploadData.data?.image_key;
            if (!imageKey) return null;

            // 发送图片消息
            const resp = await fetch('https://open.feishu.cn/open-apis/im/v1/messages?receive_id_type=chat_id', {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                    Authorization: `Bearer ${token}`,
                },
                body: JSON.stringify({
                    receive_id: chatId,
                    msg_type: 'image',
                    content: JSON.stringify({ image_key: imageKey }),
                }),
            });

            const data = await resp.json();
            if (data.code !== 0) {
                debugLog('[FeishuBot] sendPhoto error:', data.msg);
                return null;
            }

            // 如果有 caption，额外发送文字消息
            if (caption) {
                await this.sendMessage(chatId, caption);
            }

            this.addToGroupHistory(chatId, 'Alma', caption || '[photo]', true);
            return data.data?.message_id || null;
        } catch (err) {
            debugLog('[FeishuBot] sendPhoto error:', err instanceof Error ? err.message : err);
            return null;
        }
    }

    async sendFile(chatId: string, filePath: string, caption?: string): Promise<string | null> {
        // 飞书文件发送需要先上传到文件平台，这里简化为发送文件路径文本
        const fileName = path.basename(filePath);
        const text = caption ? `${caption}\n📎 ${fileName}` : `📎 ${fileName}`;
        return this.sendMessage(chatId, text);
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

    // ── Lifecycle ──

    async start(expressApp: Application): Promise<void> {
        if (this.running) return;
        this.running = true;
        this.registerRoutes(expressApp);

        // 获取机器人自身信息
        try {
            const token = await this.getTenantAccessToken();
            const resp = await fetch('https://open.feishu.cn/open-apis/bot/v3/info', {
                headers: { Authorization: `Bearer ${token}` },
            });
            const data = await resp.json();
            if (data.code === 0 && data.bot) {
                this.botOpenId = data.bot.open_id || null;
                debugLog(`[FeishuBot] Bot info: ${data.bot.app_name} (open_id: ${this.botOpenId})`);
            }
        } catch (err) {
            debugLog('[FeishuBot] Failed to get bot info:', err instanceof Error ? err.message : err);
        }

        debugLog('[FeishuBot] Started');
    }

    async stop(): Promise<void> {
        this.running = false;
        debugLog('[FeishuBot] Stopped');
    }

    isRunning(): boolean {
        return this.running;
    }

    getBotOpenId(): string | null {
        return this.botOpenId;
    }
}
