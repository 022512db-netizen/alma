import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

import { type DiscordRouteBridge, registerB91GoBridge } from './go-b91-bridge';

/* eslint-disable @typescript-eslint/no-explicit-any -- stubbed discord.js objects */

function cache(entries: [string, any][] = []) {
    return new Map<string, any>(entries);
}

function makeClient() {
    const msgs = cache([['100', { id: '100', partial: false }]]);
    const channel = {
        id: '700',
        type: 0,
        partial: false,
        messages: {
            cache: msgs,
            _add: vi.fn((d: any) => {
                const m = { id: d.id, author: { id: d.author?.id, username: d.author?.username, globalName: d.author?.global_name ?? null } };
                msgs.set(d.id, m);
                return m;
            }),
        },
    };
    const guild = {
        id: '800',
        name: 'G',
        memberCount: 3,
        channels: { cache: cache([['700', { id: '700', name: 'general', type: 0 }]]) },
        stickers: { _add: vi.fn() },
    };
    const handle = vi.fn();
    const client: any = {
        options: { shardCount: 1 },
        user: { id: 'bot' },
        rest: {
            options: { api: 'https://discord.com/api', version: '10' },
            resolveRequest: vi.fn(async () => ({ fetchOptions: { headers: { 'User-Agent': 'DiscordBot (t)', Authorization: 'Bot fake-token' } } })),
            setToken: vi.fn(),
        },
        channels: { cache: cache([['700', channel]]), _add: vi.fn() },
        guilds: { cache: cache([['800', guild]]), _add: vi.fn() },
        users: { cache: cache(), _add: vi.fn(), dmChannel: vi.fn(() => null) },
        actions: { MessageReactionAdd: { handle }, injectedUser: Symbol('u'), injectedChannel: Symbol('c'), injectedMessage: Symbol('m') },
    };
    return { client, channel, guild, handle };
}

describe('discord routes in go mode (B91)', () => {
    let base = '';
    let server: import('node:http').Server;
    let current: DiscordRouteBridge | null = null;
    let fake: ReturnType<typeof makeClient>;
    let recordGoSend: ReturnType<typeof vi.fn>;
    let bridge: { [K in keyof DiscordRouteBridge]: ReturnType<typeof vi.fn> };
    let wired: { restId: string; timeout: number } | null;

    beforeEach(() => {
        fake = makeClient();
        recordGoSend = vi.fn();
        wired = { restId: 'r1', timeout: 15000 };
        const bot = { getClient: () => fake.client, recordGoSend };
        bridge = {
            getBotForGo: vi.fn(() => bot),
            claimSendForGo: vi.fn(() => 42),
            releaseSendForGo: vi.fn(),
            recordDmInThread: vi.fn(),
        };
        current = bridge as unknown as DiscordRouteBridge;
    });

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB91GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', {
            bridge: () => current,
            restOf: () => wired,
            djs: () => ({ ShardClientUtil: { shardIdForGuildId: () => 0 }, resolvePartialEmoji: (e: string) => ({ name: e }) }),
        });
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = async (body: unknown, secret = 's3cret') => {
        const res = await fetch(`${base}/__alma_go/discord-route`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });
        return { status: res.status, body: res.status === 403 ? null : await res.json() };
    };

    it('refuses a caller without the secret and an unknown op', async () => {
        expect((await post({ op: 'state' }, 'nope')).status).toBe(403);
        expect(await post({ op: 'x' })).toEqual({ status: 400, body: { error: 'unknown op' } });
    });

    it('says when there is no bridge, no bot, or no wired REST', async () => {
        current = null;
        expect((await post({ op: 'state', route: 'servers' })).body).toEqual({ inactive: true });
        current = bridge as any;
        bridge.getBotForGo.mockReturnValueOnce(null);
        expect((await post({ op: 'state', route: 'servers' })).body).toEqual({ noBot: true });
        wired = null;
        expect((await post({ op: 'state', route: 'servers' })).body).toEqual({ defer: true });
        wired = { restId: 'r1', timeout: 1 };
        fake.client.rest.resolveRequest.mockRejectedValueOnce(new Error('Expected token'));
        expect((await post({ op: 'state', route: 'servers' })).body).toEqual({ defer: true });
    });

    it('answers the caches a send needs and takes the dedup claim', async () => {
        const { body } = await post({ op: 'state', route: 'send', channelId: '700', text: 'hi', replyTo: null });
        expect(body).toEqual({
            restId: 'r1',
            api: 'https://discord.com/api',
            version: '10',
            timeout: 15000,
            headers: [
                ['User-Agent', 'DiscordBot (t)'],
                ['Authorization', 'Bot fake-token'],
            ],
            guildIds: ['800'],
            channel: { type: 0, partial: false },
            claim: 42,
        });
        expect(bridge.claimSendForGo).toHaveBeenCalledWith('700', 'hi', null);
        bridge.claimSendForGo.mockReturnValueOnce(null);
        expect((await post({ op: 'state', route: 'send', channelId: '700', text: 'hi' })).body).toEqual({ suppressed: true });
    });

    it('leaves the claim to Go when the dedup is in Go (dc send)', async () => {
        (bridge as any).goSendDedup = vi.fn(() => true);
        const { body } = await post({ op: 'state', route: 'send', channelId: '700', text: 'hi', replyTo: null });
        expect(body.dedupGo).toBe(true);
        expect(body.claim).toBeUndefined();
        expect(body.channel).toEqual({ type: 0, partial: false });
        expect(bridge.claimSendForGo).not.toHaveBeenCalled();
    });

    it('answers messages, users and guilds per route', async () => {
        const del = (await post({ op: 'state', route: 'delete', channelId: '700', messageId: '100' })).body;
        expect(del.message).toBe(true);
        const dm = (await post({ op: 'state', route: 'dm', userId: '42' })).body;
        expect(dm).toMatchObject({ user: false, dmChannel: null, channelIds: ['700'] });
        const servers = (await post({ op: 'state', route: 'servers' })).body;
        expect(servers.guilds).toEqual([{ id: '800', name: 'G', memberCount: 3, channels: [{ id: '700', name: 'general', type: 0 }] }]);
        expect(typeof servers.locale).toBe('string');
        const stickers = (await post({ op: 'state', route: 'stickers' })).body;
        expect(stickers.guilds).toEqual([{ id: '800', name: 'G', memberCount: 3, channels: [] }]);
    });

    it('replays the adds, records the send and answers the authors', async () => {
        const { body } = await post({
            op: 'done',
            route: 'messages',
            adds: [
                { t: 'messages', channelId: '700', data: [{ id: '5', author: { id: '1', username: 'a', global_name: 'A' } }] },
                { t: 'sent', channelId: '700', data: { id: '100' } }, // already cached: not added again
                { t: 'guild', data: { id: '801' } },
                { t: 'react', channelId: '700', messageId: '100', emoji: '👍' },
                { t: 'nope' },
            ],
        });
        expect(body).toEqual({ authors: [{ id: '1', username: 'a', globalName: 'A' }] });
        expect(fake.channel.messages._add).toHaveBeenCalledTimes(1);
        expect(fake.client.guilds._add).toHaveBeenCalledWith({ id: '801', shardId: 0 });
        expect(fake.handle).toHaveBeenCalledTimes(1);
        expect(fake.handle.mock.calls[0][0].emoji).toEqual({ name: '👍' });

        await post({ op: 'done', route: 'dm', adds: [], record: { kind: 'dm', channelId: '600', userId: '42', text: 'yo', ids: ['61'] } });
        expect(recordGoSend).toHaveBeenCalledWith('dm', '600', 'yo', '61');
        expect(bridge.recordDmInThread).toHaveBeenCalledWith('600', '42', 'yo');
    });

    it('drops the token after a 401 and gives a claim back', async () => {
        await post({ op: 'done', route: 'send', adds: [], unauthorized: true });
        expect(fake.client.rest.setToken).toHaveBeenCalledWith(null);
        await post({ op: 'release', channelId: '700', text: 'hi', replyTo: null, claim: 42 });
        expect(bridge.releaseSendForGo).toHaveBeenCalledWith('700', 'hi', null, 42);
    });
});
