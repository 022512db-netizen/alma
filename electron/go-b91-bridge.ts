// go-bridge(b91): the /api/discord/* routes (server-go/PLAN.md "B91"). Go
// runs each route — the checks, the discord.js object-model decisions, the
// REST requests (through the same Go REST manager the bot's own requests
// use), the payloads and the answers. What lives only in this process comes
// through one op:
//
// POST /__alma_go/discord-route
//   {op:'state', route, channelId?, messageId?, userId?, text?, replyTo?}
//     → what discord.js's caches hold for the route, the REST manager's id,
//       options and headers; for send, the bridge's dedup claim
//   {op:'done', route, adds:[...], record?, unauthorized?}
//     → replays the cache _add()s discord.js would have made from the
//       responses Go got, in order, then the bot's history for a send;
//       answers the fetched messages' authors (from the patched cache)
//   {op:'release', channelId, text, replyTo, claim}
//     → gives a dedup claim back when Go defers the send to this side
// A send's state says dedupGo instead of a claim when the bot's brain keeps
// the dedup in Go (G20c): Go claims from its own table.

import type express from 'express';
import { goDiscordRestOf } from './channels/discord-wire';

type SendKind = 'send' | 'sticker' | 'photo' | 'file' | 'dm';

export interface DiscordRouteBot {
    getClient(): any;
    recordGoSend(kind: SendKind, channelId: string, text: string, firstId?: string): void;
}

export interface DiscordRouteBridge {
    getBotForGo(): DiscordRouteBot | null;
    claimSendForGo(channelId: string, text: string, replyTo?: string | null): number | null;
    releaseSendForGo(channelId: string, text: string, replyTo: string | null | undefined, claim: number): void;
    /** G20c: the send dedup lives in Go (the brain's start answered send). */
    goSendDedup?(): boolean;
    recordDmInThread(dmChannelId: string, userId: string, text: string): void;
}

export interface DiscordRouteDeps {
    bridge: () => DiscordRouteBridge | null;
    /** The wired REST manager of a client (discord-wire's goDiscordRestOf). */
    restOf?: (client: any) => { restId: string; timeout: number } | null;
    /** discord.js (resolvePartialEmoji, ShardClientUtil). */
    djs: () => any;
}

const str = (v: unknown): string | undefined => (typeof v === 'string' ? v : undefined);

function guildState(guild: any, withChannels: boolean) {
    return {
        id: guild.id,
        name: guild.name,
        memberCount: guild.memberCount,
        channels: withChannels ? Array.from(guild.channels?.cache?.values?.() ?? []).map((ch: any) => ({ id: ch.id, name: ch.name, type: ch.type })) : [],
    };
}

/**
 * The client's REST identity Go's requests go out under: the wired REST
 * manager's id and timeout, the options, the headers resolveRequest makes.
 * null: this side must make the request (not wired, or no token).
 */
export async function restIdentity(client: any, restOf?: DiscordRouteDeps['restOf']): Promise<Record<string, unknown> | null> {
    const wired = (restOf ?? goDiscordRestOf)(client);
    const rest = client?.rest;
    if (!wired || !rest) return null;
    let headers: [string, string][];
    try {
        const { fetchOptions } = await rest.resolveRequest({ fullRoute: '/', method: 'GET' });
        headers = Object.entries(fetchOptions.headers as Record<string, string>).map(([k, v]) => [k, String(v)]);
    } catch {
        return null; // no token: this side's request throws its own error
    }
    return { restId: wired.restId, api: rest.options?.api, version: rest.options?.version, timeout: wired.timeout, headers };
}

/** A channel's cache entry as op 'state' reports it. */
export function channelState(client: any, channelId: string): { type: unknown; partial: boolean } | null {
    const ch = client?.channels?.cache?.get(channelId);
    return ch ? { type: ch.type, partial: !!ch.partial } : null;
}

async function state(d: DiscordRouteDeps, b: Record<string, unknown>): Promise<Record<string, unknown>> {
    const bridge = d.bridge();
    if (!bridge) return { inactive: true };
    const bot = bridge.getBotForGo();
    if (!bot) return { noBot: true };
    const client = bot.getClient();
    const identity = await restIdentity(client, d.restOf);
    if (!identity) return { defer: true };
    const out: Record<string, unknown> = {
        ...identity,
        guildIds: Array.from(client.guilds?.cache?.keys?.() ?? []),
    };
    const route = b.route;
    const channelId = str(b.channelId);
    if (channelId !== undefined) {
        const ch = client.channels?.cache?.get(channelId);
        out.channel = channelState(client, channelId);
        const messageId = str(b.messageId);
        if (messageId !== undefined) {
            const msg = ch?.messages?.cache?.get(messageId);
            out.message = !!msg && !msg.partial;
        }
    }
    if (route === 'dm') {
        const userId = str(b.userId) ?? '';
        const user = client.users?.cache?.get(userId);
        out.user = !!user && !user.partial;
        const dm = client.users?.dmChannel?.(userId);
        out.dmChannel = dm ? { id: dm.id, partial: !!dm.partial } : null;
        out.channelIds = Array.from(client.channels?.cache?.keys?.() ?? []);
    }
    if (route === 'servers' || route === 'stickers') {
        out.guilds = Array.from(client.guilds?.cache?.values?.() ?? []).map((g: any) => guildState(g, route === 'servers'));
        if (route === 'servers') {
            out.channelIds = Array.from(client.channels?.cache?.keys?.() ?? []);
            out.locale = new Intl.Collator().resolvedOptions().locale;
        }
    }
    if (route === 'send' && bridge.goSendDedup?.()) {
        out.dedupGo = true; // G20c: the dedup is Go's (server-go/internal/discord/dedup.go)
    } else if (route === 'send') {
        const text = str(b.text) ?? '';
        const replyTo = b.replyTo as string | null | undefined;
        const claim = bridge.claimSendForGo(channelId ?? '', text, replyTo);
        if (claim === null) return { suppressed: true };
        out.claim = claim;
    }
    return out;
}

/** Replay one cache add Go reports; returns what 'done' answers for it. */
function applyAdd(client: any, d: DiscordRouteDeps, a: Record<string, any>, out: Record<string, unknown>): void {
    const channelOf = (id: unknown) => client.channels.cache.get(id);
    switch (a.t) {
        case 'channel': // channels.fetch / users.createDM
            client.channels._add(a.data, null, { cache: true, allowUnknownGuild: false });
            return;
        case 'guildChannels': {
            // guild.channels.fetch()
            const guild = client.guilds.cache.get(a.guildId);
            for (const ch of a.data as any[]) client.channels._add(ch, guild, { cache: true });
            return;
        }
        case 'message': // messages.fetch(id)
            channelOf(a.channelId)?.messages?._add(a.data);
            return;
        case 'messages': {
            // messages.fetch({limit, around}), then each message's author
            const msgs = (a.data as any[]).map(m => channelOf(a.channelId)?.messages?._add(m));
            out.authors = msgs.map(m => ({ id: m?.author?.id, username: m?.author?.username, globalName: m?.author?.globalName }));
            return;
        }
        case 'sent': {
            // TextBasedChannel.send: cache.get(d.id) ?? _add(d)
            const messages = channelOf(a.channelId)?.messages;
            if (messages && !messages.cache.get(a.data?.id)) messages._add(a.data);
            return;
        }
        case 'user': // users.fetch
            client.users._add(a.data);
            return;
        case 'guild': {
            // guilds.fetch(id) / OAuth2Guild.fetch()
            const djs = d.djs();
            a.data.shardId = djs.ShardClientUtil.shardIdForGuildId(a.data.id, client.options.shardCount);
            client.guilds._add(a.data);
            return;
        }
        case 'stickers': {
            // guild.stickers.fetch()
            const guild = client.guilds.cache.get(a.guildId);
            for (const s of a.data as any[]) guild?.stickers?._add(s);
            return;
        }
        case 'react': {
            // Message#react's MessageReactionAdd.handle on the cached message
            const djs = d.djs();
            const ch = channelOf(a.channelId);
            const msg = ch?.messages?.cache?.get(a.messageId);
            if (!msg) return;
            const actions = client.actions;
            actions.MessageReactionAdd.handle(
                {
                    [actions.injectedUser]: client.user,
                    [actions.injectedChannel]: ch,
                    [actions.injectedMessage]: msg,
                    emoji: djs.resolvePartialEmoji(a.emoji),
                },
                true
            );
            return;
        }
    }
}

function done(d: DiscordRouteDeps, b: Record<string, any>): Record<string, unknown> {
    const out: Record<string, unknown> = {};
    const bridge = d.bridge();
    const bot = bridge?.getBotForGo();
    const client = bot?.getClient();
    if (!bridge || !bot || !client) return out;
    for (const a of Array.isArray(b.adds) ? b.adds : []) {
        try {
            applyAdd(client, d, a, out);
        } catch (err) {
            console.error('[DiscordBot] go-route cache add failed:', a?.t, err);
        }
    }
    const r = b.record;
    if (r && typeof r === 'object') {
        const kind = r.kind as SendKind;
        const firstId = str(r.ids?.[0]);
        bot.recordGoSend(kind, r.channelId, r.text, firstId);
        if (kind === 'dm' && firstId) {
            try {
                bridge.recordDmInThread(r.channelId, r.userId, r.text);
            } catch {
                // Best effort — don't fail the DM send
            }
        }
    }
    // A 401: @discordjs/rest drops the token.
    if (b.unauthorized) client.rest?.setToken?.(null);
    return out;
}

export function registerB91GoBridge(app: express.Express, authorized: (req: express.Request) => boolean, deps: DiscordRouteDeps): void {
    app.post('/__alma_go/discord-route', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const b = (req.body ?? {}) as Record<string, any>;
        try {
            switch (b.op) {
                case 'state':
                    return res.json(await state(deps, b));
                case 'done':
                    return res.json(done(deps, b));
                case 'release': {
                    const claim = b.claim;
                    if (typeof claim === 'number') deps.bridge()?.releaseSendForGo(str(b.channelId) ?? '', str(b.text) ?? '', b.replyTo, claim);
                    return res.json({});
                }
            }
            res.status(400).json({ error: 'unknown op' });
        } catch (e) {
            res.status(500).json({ error: String(e) });
        }
    });
}
