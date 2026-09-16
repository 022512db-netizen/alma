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
}

export const DEFAULT_TEAM_PORT = 23111;

export interface TeamApiDeps {
    core: TeamCore;
    client: TeamClient;
    readHostSettings: () => TeamHostSettings;
    writeHostSettings: (patch: Partial<TeamHostSettings>) => Promise<TeamHostSettings>;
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
            host: { ...hostSettings, ...hostStatus, port: hostStatus.port ?? hostSettings.port, lanAddresses: lanAddresses() },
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
            const { hostUrl, code, name } = (req.body ?? {}) as { hostUrl?: string; code?: string; name?: string };
            if (typeof hostUrl !== 'string' || typeof code !== 'string') throw Object.assign(new Error('hostUrl and code required'), { status: 400 });
            const status = await client.join(hostUrl, code.trim(), (name ?? os.userInfo().username).trim());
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
            const { port, name } = (req.body ?? {}) as { port?: number; name?: string };
            const patch: Partial<TeamHostSettings> = { enabled: true };
            if (typeof port === 'number' && port > 0 && port < 65536) patch.port = Math.floor(port);
            if (typeof name === 'string' && name.trim()) patch.name = name.trim().slice(0, 64);
            await deps.writeHostSettings(patch);
            res.json({ ...deps.readHostSettings(), ...core.hostStatus(), lanAddresses: lanAddresses() });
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
            res.json({ ...invite, hostUrls: lanAddresses().map(ip => `http://${ip}:${port}`) });
        } catch (err) {
            fail(res, err);
        }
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
