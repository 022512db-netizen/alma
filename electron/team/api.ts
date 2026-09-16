/**
 * Loopback `/api/team/*` — what the renderer and `alma team` talk to.
 *
 * The routes are scope-agnostic: on a hosting instance they read the local
 * ledger (the organizer is a member too, no network hop); on a joined
 * instance they relay to the host through TeamClient. The UI never has to
 * know which it is.
 */
import os from 'os';
import type { Application, Request, Response } from 'express';
import type { TeamCore } from './core';
import type { TeamClient } from './client';
import * as svc from './service';

export interface TeamHostSettings {
    enabled: boolean;
    port: number;
    name: string;
    /** Publish the host through the Alma relay so members outside the LAN can join (default on). */
    relay: boolean;
    /** Relay connect code; the public base becomes `<relay>/c/<relayCode>`. Generated on first use. */
    relayCode: string;
}

/** Live view of the relay tunnel in front of the team host. */
export interface TeamRelayStatus {
    enabled: boolean;
    signedIn: boolean;
    accountEmail: string | null;
    /** Public base URL members can join through; null until the tunnel is up. */
    url: string | null;
    state: 'stopped' | 'connecting' | 'connected' | 'error';
    lastError: string | null;
}

export const DEFAULT_TEAM_PORT = 23111;

export interface TeamApiDeps {
    core: TeamCore;
    client: TeamClient;
    readHostSettings: () => TeamHostSettings;
    writeHostSettings: (patch: Partial<TeamHostSettings>) => Promise<TeamHostSettings>;
    relayStatus: () => TeamRelayStatus;
    /** Start the browser sign-in that mints the relay token (community account). */
    beginRelaySignIn: () => { url: string; state: string };
}

/**
 * One string the organizer hands out: `<hostUrl>#<code>`. The code rides in
 * the fragment so it never reaches the relay if someone opens it in a browser.
 */
export function parseInviteLink(raw: string): { hostUrl: string; code: string } | null {
    const m = /^(https?:\/\/[^#\s]+)#([A-Za-z0-9_-]+)$/.exec(raw.trim());
    return m ? { hostUrl: m[1], code: m[2] } : null;
}

function fail(res: Response, err: unknown): void {
    const e = err as { message?: string; status?: number };
    res.status(typeof e.status === 'number' ? e.status : 500).json({ error: e.message ?? String(err) });
}

function lanAddresses(): string[] {
    const out: string[] = [];
    for (const list of Object.values(os.networkInterfaces())) {
        for (const iface of list ?? []) {
            if (iface.family === 'IPv4' && !iface.internal) out.push(iface.address);
        }
    }
    return out;
}

export function registerTeamRoutes(app: Application, deps: TeamApiDeps): void {
    const { core, client } = deps;
    const mode = (): 'host' | 'member' | 'none' => (core.isHosting ? 'host' : svc.getMembership() ? 'member' : 'none');

    app.get('/api/team/status', (_req: Request, res: Response) => {
        const m = mode();
        const hostSettings = deps.readHostSettings();
        const hostStatus = core.hostStatus();
        res.json({
            mode: m,
            host: { ...hostSettings, ...hostStatus, port: hostStatus.port ?? hostSettings.port, lanAddresses: lanAddresses(), relay: deps.relayStatus() },
            client: client.status(),
            me:
                m === 'host'
                    ? { id: svc.ORGANIZER_ID, name: core.hostName() }
                    : m === 'member'
                      ? { id: svc.getMembership()!.memberId, name: svc.getMembership()!.name }
                      : null,
        });
    });

    // ------------------------------------------------------------ member-facing (either scope)

    app.get('/api/team/channels', async (_req, res) => {
        try {
            if (core.isHosting) return res.json({ channels: core.channelsView() });
            res.json(await client.request('GET', '/api/team/channels'));
        } catch (err) {
            fail(res, err);
        }
    });

    app.get('/api/team/channels/:id/messages', async (req, res) => {
        try {
            if (core.isHosting) return res.json({ messages: core.messagesView(req.params.id) });
            res.json(await client.request('GET', `/api/team/channels/${encodeURIComponent(req.params.id)}/messages`));
        } catch (err) {
            fail(res, err);
        }
    });

    app.post('/api/team/channels/:id/submit', async (req, res) => {
        try {
            const { text, replyToSlotId, askTeamAlma } = (req.body ?? {}) as { text?: string; replyToSlotId?: string | null; askTeamAlma?: boolean };
            if (core.isHosting) {
                const result = await core.submit(
                    req.params.id,
                    { memberId: svc.ORGANIZER_ID, name: core.hostName() },
                    { text: text ?? '', replyToSlotId: replyToSlotId ?? null, askTeamAlma: askTeamAlma === true }
                );
                return res.json(result);
            }
            res.json(await client.request('POST', `/api/team/channels/${encodeURIComponent(req.params.id)}/submit`, { text, replyToSlotId, askTeamAlma }));
        } catch (err) {
            fail(res, err);
        }
    });

    // A draft is how the LOCAL Alma (a tool call under ALMA_TOOL_CALL_ID)
    // gets a submission in front of the person: it lands in the Team page
    // composer, and the person posts it — or not. Loopback only; nothing
    // here talks to the host.
    app.post('/api/team/drafts', async (req, res) => {
        try {
            const { threadId, text, replyToSlotId } = (req.body ?? {}) as { threadId?: string; text?: string; replyToSlotId?: string | null };
            if (typeof threadId !== 'string' || !threadId) throw Object.assign(new Error('threadId required'), { status: 400 });
            if (core.isHosting) {
                core.assertChannel(threadId);
            } else {
                const r = (await client.request('GET', '/api/team/channels')) as { channels?: Array<{ threadId: string }> };
                if (!r.channels?.some(c => c.threadId === threadId)) throw Object.assign(new Error('Not a team channel'), { status: 404 });
            }
            res.json({ draft: core.proposeDraft({ threadId, text: text ?? '', replyToSlotId: replyToSlotId ?? null }) });
        } catch (err) {
            fail(res, err);
        }
    });

    app.get('/api/team/drafts', (_req, res) => {
        res.json({ draft: core.currentDraft() });
    });

    app.delete('/api/team/drafts', (_req, res) => {
        core.clearDraft();
        res.json({ draft: null });
    });

    app.get('/api/team/policy', async (_req, res) => {
        try {
            if (core.isHosting) return res.json({ policy: core.policy() });
            res.json(await client.request('GET', '/api/team/policy'));
        } catch (err) {
            fail(res, err);
        }
    });

    app.put('/api/team/policy', (req, res) => {
        try {
            if (!core.isHosting) throw Object.assign(new Error('Only the organizer sets the policy'), { status: 409 });
            const { mode, topics, rate } = (req.body ?? {}) as { mode?: unknown; topics?: unknown; rate?: unknown };
            const patch: Partial<Pick<svc.TeamPolicy, 'mode' | 'topics' | 'rate'>> = {};
            if (mode !== undefined) {
                if (!svc.TEAM_ALMA_MODES.includes(mode as svc.TeamAlmaMode)) {
                    throw Object.assign(new Error(`mode must be one of ${svc.TEAM_ALMA_MODES.join(', ')}`), { status: 400 });
                }
                patch.mode = mode as svc.TeamAlmaMode;
            }
            if (topics !== undefined) {
                if (!Array.isArray(topics)) throw Object.assign(new Error('topics must be an array of strings'), { status: 400 });
                patch.topics = topics.filter((t): t is string => typeof t === 'string');
            }
            if (rate !== undefined) {
                if (!rate || typeof rate !== 'object') throw Object.assign(new Error('rate must be an object'), { status: 400 });
                patch.rate = rate as svc.TeamPolicy['rate'];
            }
            res.json({ policy: core.setPolicy(patch) });
        } catch (err) {
            fail(res, err);
        }
    });

    app.get('/api/team/members', async (_req, res) => {
        try {
            if (core.isHosting) {
                const online = new Set(core.hostStatus().connectedMembers);
                return res.json({
                    organizer: { id: svc.ORGANIZER_ID, name: core.hostName() },
                    members: svc.listMembers().map(m => ({ id: m.id, name: m.name, status: m.status, online: online.has(m.id) })),
                });
            }
            res.json(await client.request('GET', '/api/team/members'));
        } catch (err) {
            fail(res, err);
        }
    });

    // ------------------------------------------------------------ joining a host

    app.post('/api/team/join', async (req, res) => {
        try {
            if (core.isHosting) throw Object.assign(new Error('This instance is hosting a team; disable hosting to join another'), { status: 409 });
            const body = (req.body ?? {}) as { hostUrl?: string; code?: string; name?: string; invite?: string };
            // Either an invite link (one string) or hostUrl + code.
            const parsed =
                typeof body.invite === 'string'
                    ? parseInviteLink(body.invite)
                    : typeof body.hostUrl === 'string' && !body.code
                      ? parseInviteLink(body.hostUrl)
                      : null;
            const hostUrl = parsed?.hostUrl ?? body.hostUrl;
            const code = parsed?.code ?? body.code;
            if (typeof hostUrl !== 'string' || typeof code !== 'string' || !code.trim())
                throw Object.assign(new Error(typeof body.invite === 'string' ? 'Invite link not recognized' : 'hostUrl and code required'), { status: 400 });
            const status = await client.join(hostUrl, code.trim(), (body.name ?? os.userInfo().username).trim());
            res.json(status);
        } catch (err) {
            fail(res, err);
        }
    });

    app.post('/api/team/leave', (_req, res) => {
        client.leave();
        res.json(client.status());
    });

    // ------------------------------------------------------------ organizer

    app.post('/api/team/host/enable', async (req, res) => {
        try {
            if (svc.getMembership()) throw Object.assign(new Error('This instance is a member of another team; leave it first'), { status: 409 });
            const { port, name, relay } = (req.body ?? {}) as { port?: number; name?: string; relay?: boolean };
            const patch: Partial<TeamHostSettings> = { enabled: true };
            if (typeof port === 'number' && port > 0 && port < 65536) patch.port = Math.floor(port);
            if (typeof name === 'string' && name.trim()) patch.name = name.trim().slice(0, 64);
            if (typeof relay === 'boolean') patch.relay = relay;
            await deps.writeHostSettings(patch);
            res.json({ ...deps.readHostSettings(), ...core.hostStatus(), lanAddresses: lanAddresses(), relay: deps.relayStatus() });
        } catch (err) {
            fail(res, err);
        }
    });

    app.post('/api/team/host/disable', async (_req, res) => {
        try {
            await deps.writeHostSettings({ enabled: false });
            res.json({ ...deps.readHostSettings(), ...core.hostStatus() });
        } catch (err) {
            fail(res, err);
        }
    });

    app.post('/api/team/host/invites', (req, res) => {
        try {
            if (!core.isHosting) throw Object.assign(new Error('Enable hosting first'), { status: 409 });
            const { name } = (req.body ?? {}) as { name?: string };
            const invite = svc.createInvite(typeof name === 'string' ? name.trim().slice(0, 64) : undefined);
            const port = core.hostStatus().port;
            // Relay first: it works from anywhere; LAN addresses only from the same network.
            const relayUrl = deps.relayStatus().url;
            const hostUrls = [...(relayUrl ? [relayUrl] : []), ...lanAddresses().map(ip => `http://${ip}:${port}`)];
            res.json({ ...invite, hostUrls, link: hostUrls[0] ? `${hostUrls[0]}#${invite.code}` : null });
        } catch (err) {
            fail(res, err);
        }
    });

    // Relay: publish the host through relay.alma.now so nobody has to open a
    // port. Needs the organizer's community sign-in (same token as Remote Access).
    app.put('/api/team/host/relay', async (req, res) => {
        try {
            const { enabled } = (req.body ?? {}) as { enabled?: boolean };
            if (typeof enabled !== 'boolean') throw Object.assign(new Error('enabled must be a boolean'), { status: 400 });
            await deps.writeHostSettings({ relay: enabled });
            res.json({ ...deps.readHostSettings(), ...core.hostStatus(), lanAddresses: lanAddresses(), relay: deps.relayStatus() });
        } catch (err) {
            fail(res, err);
        }
    });

    app.post('/api/team/host/relay/sign-in', (_req, res) => {
        res.json(deps.beginRelaySignIn());
    });

    app.get('/api/team/host/invites', (_req, res) => {
        res.json({ invites: svc.listInvites() });
    });

    app.get('/api/team/host/members', (_req, res) => {
        const online = new Set(core.hostStatus().connectedMembers);
        res.json({ members: svc.listMembers().map(m => ({ ...m, online: online.has(m.id) })) });
    });

    app.post('/api/team/host/members/:id/revoke', (req, res) => {
        try {
            const member = core.revokeMember(req.params.id);
            if (!member) throw Object.assign(new Error('No such member'), { status: 404 });
            res.json({ member });
        } catch (err) {
            fail(res, err);
        }
    });

    app.post('/api/team/host/channels', (req, res) => {
        try {
            const { name, workspaceId } = (req.body ?? {}) as { name?: string; workspaceId?: string };
            if (typeof name !== 'string' || !name.trim()) throw Object.assign(new Error('name required'), { status: 400 });
            res.json({ channel: core.createChannel(name, typeof workspaceId === 'string' ? workspaceId : undefined) });
        } catch (err) {
            fail(res, err);
        }
    });
}
