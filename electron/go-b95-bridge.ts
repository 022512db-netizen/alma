// go-bridge(b95): the /api/feishu/* and /api/weixin/* routes (server-go/PLAN.md
// "B95"). Go runs each route — the lark-cli connect flow (config init, the
// user device flow, profile list/remove), the bot's sends through lark-cli,
// the WeChat QR login against ilinkai, the credentials file — and the
// answers. What lives only in this process is the bots: the event consumer,
// the message loop and their in-memory bookkeeping. They come through these
// single-purpose ops:
//
// POST /__alma_go/feishu
//   {op:'env'}               → {resourcesPath, cwd}: where findLarkCli looks
//   {op:'bridges'}           → per brand: null (no bridge) | {bot:false} |
//                               {bot:true, profileArgs} (the bot's lark-cli scope)
//   {op:'done', brand, records:[{kind:'reply'|'history', chatId, text, messageId?}]}
//                            → the bot's history / reply-time bookkeeping for
//                               the sends Go made, in order
//   {op:'connected', brand}  → restartFeishuBot (a connect flow finished)
//   {op:'stop', brand}       → stop and drop the brand's bridge (disconnect)
//
// POST /__alma_go/weixin
//   {op:'prepare'}           → the bridge (lazily, as /api/weixin/qrcode did)
//                               and its bot; {loggedIn}
//   {op:'start'}             → the bot adopts the credentials Go saved, the
//                               bridge's WebSocket, the message loop
//   {op:'logout'}            → the bot stops and forgets its login; {bot}

import type express from 'express';

export type FeishuBrandName = 'feishu' | 'lark';

export interface FeishuGoBot {
    getProfileArgs(): string[];
    recordGoReply(chatId: string, text: string, messageId: string | null): void;
    addToGroupHistory(chatId: string, senderName: string, text: string, isBot: boolean): void;
}

export interface FeishuGoBridge {
    getBotForGo(): FeishuGoBot | null;
}

export interface WeixinGoBot {
    isUserLoggedIn(): boolean;
    isTokenStale(): boolean;
    adoptGoLogin(): Promise<void>;
    forgetLoginForGo(): Promise<void>;
}

export interface WeixinGoBridge {
    ensureBotForGo(): WeixinGoBot;
    getBotForGo(): WeixinGoBot | null;
    connectForGo(): void;
}

export interface B95Deps {
    resourcesPath: () => string;
    cwd: () => string;
    feishuBridge: (brand: FeishuBrandName) => FeishuGoBridge | null;
    restartFeishu: (brand: FeishuBrandName) => void;
    stopFeishu: (brand: FeishuBrandName) => Promise<void>;
    /** The WeChat bridge, created when create is set and there is none. */
    weixinBridge: (create: boolean) => WeixinGoBridge | null;
}

const brandOf = (v: unknown): FeishuBrandName => (v === 'lark' ? 'lark' : 'feishu');
const str = (v: unknown): string => (typeof v === 'string' ? v : '');

function bridgeState(d: B95Deps, brand: FeishuBrandName) {
    const bridge = d.feishuBridge(brand);
    if (!bridge) return null;
    const bot = bridge.getBotForGo();
    if (!bot) return { bot: false };
    return { bot: true, profileArgs: bot.getProfileArgs() };
}

function done(d: B95Deps, b: Record<string, any>) {
    const bot = d.feishuBridge(brandOf(b.brand))?.getBotForGo();
    if (!bot) return {};
    for (const r of Array.isArray(b.records) ? b.records : []) {
        try {
            if (r?.kind === 'reply') bot.recordGoReply(str(r.chatId), str(r.text), r.messageId ?? null);
            else if (r?.kind === 'history') bot.addToGroupHistory(str(r.chatId), 'Alma', str(r.text), true);
        } catch {
            // Best effort, as the bot's own bookkeeping is
        }
    }
    return {};
}

export function registerB95GoBridge(app: express.Express, authorized: (req: express.Request) => boolean, deps: B95Deps): void {
    app.post('/__alma_go/feishu', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const b = (req.body ?? {}) as Record<string, any>;
        try {
            switch (b.op) {
                case 'env':
                    return res.json({ resourcesPath: deps.resourcesPath(), cwd: deps.cwd() });
                case 'bridges':
                    return res.json({ feishu: bridgeState(deps, 'feishu'), lark: bridgeState(deps, 'lark') });
                case 'done':
                    return res.json(done(deps, b));
                case 'connected':
                    deps.restartFeishu(brandOf(b.brand));
                    return res.json({});
                case 'stop':
                    await deps.stopFeishu(brandOf(b.brand));
                    return res.json({});
            }
            res.status(400).json({ error: 'unknown op' });
        } catch (e) {
            res.status(500).json({ error: String(e) });
        }
    });

    app.post('/__alma_go/weixin', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const b = (req.body ?? {}) as Record<string, any>;
        try {
            switch (b.op) {
                case 'prepare': {
                    const bot = deps.weixinBridge(true)!.ensureBotForGo();
                    return res.json({ loggedIn: bot.isUserLoggedIn() && !bot.isTokenStale() });
                }
                case 'start': {
                    const bridge = deps.weixinBridge(true)!;
                    const bot = bridge.ensureBotForGo();
                    bridge.connectForGo();
                    await bot.adoptGoLogin();
                    return res.json({});
                }
                case 'logout': {
                    const bot = deps.weixinBridge(false)?.getBotForGo();
                    if (bot) await bot.forgetLoginForGo();
                    return res.json({ bot: !!bot });
                }
            }
            res.status(400).json({ error: 'unknown op' });
        } catch (e) {
            res.status(500).json({ error: String(e) });
        }
    });
}
