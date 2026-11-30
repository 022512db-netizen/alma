// go-bridge(chat-send, B93): Go serves POST /api/chat/:chatId/send-{photo,
// document,video,voice,audio,text} (server-go/internal/chatsend): the body
// checks, the platform lookup, WeChat's refusals and the chat id parse. The
// bots live here, so Go hands this endpoint one decided send and gets back
// whether that platform's bot is running and what the send returned or
// threw. It always answers 200 with an explicit shape, so a non-200 means
// "bridge failed" to Go.

import { promises as fs } from 'node:fs';
import type express from 'express';

type Id = number | string | null | undefined;

export interface GoChatSendTelegram {
    sendGroupPhoto(chatId: number, filePath: string, caption?: string): Promise<Id>;
    sendGroupDocument(chatId: number, filePath: string, caption?: string): Promise<Id>;
    sendGroupVideo(chatId: number, filePath: string, caption?: string): Promise<Id>;
    sendGroupVoice(chatId: number, audio: Buffer): Promise<Id>;
    sendGroupMessage(chatId: number, text: string): Promise<Id>;
}

export interface GoChatSendBot {
    sendPhoto(chatId: string, filePath: string, caption?: string): Promise<Id>;
    sendFile(chatId: string, filePath: string, caption?: string): Promise<Id>;
    sendMessage(chatId: string, text: string): Promise<Id>;
}

/** The WeChat bot: a chat id is the user id; nothing comes back as a message id. */
export interface GoChatSendWeixin {
    sendMediaMessage(userId: string, filePath: string, caption?: string): Promise<void>;
    sendVoiceMessage(userId: string, audio: Buffer): Promise<void>;
    sendTextMessage(userId: string, text: string): Promise<void>;
}

export interface GoChatSendHost {
    telegram: () => GoChatSendTelegram | null | undefined;
    discord: () => GoChatSendBot | null | undefined;
    feishu: () => GoChatSendBot | null | undefined;
    lark: () => GoChatSendBot | null | undefined;
    /** null unless the WeChat bot is logged in. */
    weixin?: () => GoChatSendWeixin | null | undefined;
    /** tts-utils convertToOpus (ffmpeg). */
    convertToOpus: (input: Buffer) => Promise<Buffer>;
}

/** The send the server.ts routes make once their checks passed. */
export async function chatSend(host: GoChatSendHost, b: Record<string, any>): Promise<{ inactive: true } | { sent: true; messageId?: Id }> {
    const { platform, kind, chatId, filePath, caption, text } = b;
    if (platform === 'discord' || platform === 'feishu' || platform === 'lark') {
        const bot = platform === 'discord' ? host.discord() : platform === 'lark' ? host.lark() : host.feishu();
        if (!bot) return { inactive: true };
        if (kind === 'text') {
            // The bridges' sendMessage answers null when nothing was sent.
            const messageId = await bot.sendMessage(String(chatId), String(text));
            if (messageId == null) throw new Error(`${platform} did not take the message (check the chat id and the bot's access)`);
            return { sent: true, messageId };
        }
        const messageId =
            kind === 'photo' ? await bot.sendPhoto(chatId, filePath, caption) : await bot.sendFile(chatId, filePath, kind === 'voice' ? undefined : caption);
        return { sent: true, messageId };
    }
    if (platform === 'weixin') {
        const wx = host.weixin?.();
        if (!wx) return { inactive: true };
        if (kind === 'text') await wx.sendTextMessage(String(chatId), String(text));
        else if (kind === 'voice') await wx.sendVoiceMessage(String(chatId), await fs.readFile(filePath));
        else await wx.sendMediaMessage(String(chatId), filePath, caption);
        return { sent: true };
    }
    const tg = host.telegram();
    if (!tg) return { inactive: true };
    let messageId: Id;
    switch (kind) {
        case 'text':
            messageId = await tg.sendGroupMessage(chatId, String(text));
            if (messageId == null) throw new Error("Telegram did not take the message (check the chat id and the bot's access)");
            break;
        case 'photo':
            messageId = await tg.sendGroupPhoto(chatId, filePath, caption);
            break;
        case 'document':
            messageId = await tg.sendGroupDocument(chatId, filePath, caption);
            break;
        case 'video':
            messageId = await tg.sendGroupVideo(chatId, filePath, caption);
            break;
        case 'voice':
            messageId = await tg.sendGroupVoice(chatId, await fs.readFile(filePath));
            break;
        case 'audio': {
            // Send audio as a voice bubble (OGG/Opus first; the raw file when that fails).
            let audio: Buffer;
            try {
                audio = await host.convertToOpus(await fs.readFile(filePath));
            } catch {
                audio = await fs.readFile(filePath);
            }
            messageId = await tg.sendGroupVoice(chatId, audio);
            break;
        }
        default:
            throw new Error(`unknown kind ${String(kind)}`);
    }
    return { sent: true, messageId };
}

export function registerChatSendGoBridge(app: express.Express, authorized: (req: express.Request) => boolean, host: GoChatSendHost): void {
    app.post('/__alma_go/chat-send', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        try {
            res.json(await chatSend(host, req.body ?? {}));
        } catch (error: any) {
            // The routes' res.status(500).json({ error: error.message }).
            res.json({ failed: true, message: error?.message });
        }
    });
}
