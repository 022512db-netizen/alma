import { describe, expect, it, vi } from 'vitest';

// B38: the ops behind Go's team write routes (writeTeamForGo) and the
// listener's POST join / me (readTeamListenerForGo). The service module is
// the team tables; a fake stands in for it.
const svc = vi.hoisted(() => ({
    ORGANIZER_ID: 'organizer',
    TEAM_ALMA_MODES: ['silent', 'on_mention', 'topics'],
    membership: null as null | { memberId: string; avatar: string | null },
    getMembership: vi.fn(() => svc.membership),
    createInvite: vi.fn((name?: string) => ({ code: 'K', name: name ?? null })),
    revokeInvite: vi.fn((id: string) => id === 'open'),
    redeemInvite: vi.fn((code: string, name: string, avatar: string | null) => {
        if (code === 'used') throw Object.assign(new Error('Invite already used'), { status: 403 });
        return { token: 'tok', member: { id: 'm1', name, avatar } };
    }),
    authenticateToken: vi.fn((t: string | null) => (t === 'good' ? { id: 'm1', name: 'Ann' } : null)),
    touchMember: vi.fn(),
    updateMemberProfile: vi.fn((id: string, patch: object) => ({ id, ...patch })),
    audit: vi.fn(),
}));
vi.mock('./team/service', () => svc);
// The listener module's only runtime need from core is two limits.
vi.mock('./team/core', () => ({ MAX_TEAM_FILES: 4, MAX_TEAM_FILE_BYTES: 1024 }));

import { writeTeamForGo, type TeamApiDeps } from './team/api';
import { readTeamListenerForGo } from './team/host';
import type { TeamCore } from './team/core';

function deps(hosting: boolean) {
    let host = { enabled: hosting, port: 4000, name: 'Crew', email: 'e', avatar: null, relay: false, relayCode: '' };
    const core = {
        isHosting: hosting,
        membersChanged: vi.fn(),
        hostName: () => 'Crew',
        teamName: () => 'Crew',
        hostStatus: () => ({ running: hosting, port: 4000 }),
        assertChannel: vi.fn((id: string) => {
            if (id !== 't1') throw Object.assign(new Error('Not a team channel'), { status: 404 });
        }),
        proposeDraft: vi.fn((d: object) => ({ ...d, at: 1 })),
        clearDraft: vi.fn(),
        setPolicy: vi.fn((p: object) => ({ mode: 'silent', ...p })),
        revokeMember: vi.fn((id: string) => (id === 'm1' ? { id } : null)),
        setChannelArchived: vi.fn((id: string, archived: boolean) => ({ threadId: id, archived })),
        unshareThread: vi.fn(),
    };
    const client = { leave: vi.fn(), status: () => ({ state: 'none' }), join: vi.fn(async () => ({ state: 'connected' })) };
    const d = {
        core,
        client,
        readHostSettings: () => host,
        writeHostSettings: vi.fn(async (patch: object) => (host = { ...host, ...patch })),
        relayStatus: () => ({ enabled: false, signedIn: false, url: null, state: 'stopped', lastError: null }),
        beginRelaySignIn: () => ({ url: 'https://auth.invalid', state: 's' }),
    } as unknown as TeamApiDeps;
    return { d, core, client };
}

describe('writeTeamForGo', () => {
    it('runs the scope check before the 4xx Go found', async () => {
        const { d, core } = deps(false);
        const invalid = { status: 400, message: 'mode must be one of silent, on_mention, topics' };
        expect(await writeTeamForGo(d, { op: 'policy', invalid })).toEqual({ error: { status: 409, message: 'Only the organizer sets the policy' } });
        expect(await writeTeamForGo(d, { op: 'archive', id: 't1', invalid: { status: 400, message: 'archived required' } })).toEqual({
            error: { status: 409, message: 'Enable hosting first' },
        });
        const host = deps(true);
        expect(await writeTeamForGo(host.d, { op: 'policy', invalid })).toEqual({ error: invalid });
        expect(await writeTeamForGo(host.d, { op: 'policy', patch: { mode: 'topics' } })).toEqual({ value: { mode: 'topics' } });
        expect(core.setPolicy).not.toHaveBeenCalled();
    });

    it('writes the host profile and composes the organizer', async () => {
        const { d, core } = deps(true);
        expect(await writeTeamForGo(d, { op: 'me', patch: { name: 'New' } })).toEqual({ value: { id: 'organizer', name: 'New', email: 'e', avatar: null } });
        expect(core.membersChanged).toHaveBeenCalledTimes(1);
    });

    it('renames the team and tells the members', async () => {
        const { d, core } = deps(true);
        const out = (await writeTeamForGo(d, { op: 'team-name', teamName: 'Night Shift' })) as any;
        expect(out.value.hostSettings.teamName).toBe('Night Shift');
        expect(Object.keys(out.value)).toEqual(['hostSettings', 'hostStatus']);
        expect(core.membersChanged).toHaveBeenCalledTimes(1);
    });

    it('drafts check the channel; join refuses while hosting', async () => {
        const { d } = deps(true);
        expect(await writeTeamForGo(d, { op: 'draft', threadId: 'nope' })).toEqual({ error: { status: 404, message: 'Not a team channel' } });
        expect(await writeTeamForGo(d, { op: 'draft', threadId: 't1', text: 'hi' })).toEqual({
            value: { threadId: 't1', text: 'hi', replyToSlotId: null, at: 1 },
        });
        expect((await writeTeamForGo(d, { op: 'join', hostUrl: 'http://h', code: 'c', lan: [] })).error).toMatchObject({ status: 409 });
    });

    it('join passes the parsed parts to the client', async () => {
        const { d, client } = deps(false);
        expect(await writeTeamForGo(d, { op: 'join', hostUrl: 'http://h', code: 'c', name: ' Ann ', lan: ['http://10.0.0.1:2'] })).toEqual({
            value: { state: 'connected' },
        });
        expect(client.join).toHaveBeenCalledWith('http://h', 'c', 'Ann', '', ['http://10.0.0.1:2']);
    });

    it('returns the host parts and invite parts', async () => {
        const { d } = deps(true);
        const enabled = (await writeTeamForGo(d, { op: 'enable', patch: { enabled: true, port: 4001 } })) as any;
        expect(enabled.value.hostSettings.port).toBe(4001);
        expect(Object.keys(enabled.value)).toEqual(['hostSettings', 'hostStatus', 'lanAddresses', 'relay']);
        expect(Object.keys(((await writeTeamForGo(d, { op: 'disable' })) as any).value)).toEqual(['hostSettings', 'hostStatus']);
        const invite = (await writeTeamForGo(d, { op: 'invite', name: 'x' })) as any;
        expect(invite.value).toMatchObject({ invite: { code: 'K', name: 'x' }, port: 4000 });
        expect(await writeTeamForGo(d, { op: 'revoke', id: 'zz' })).toEqual({ error: { status: 404, message: 'No such member' } });
        expect(await writeTeamForGo(d, { op: 'unshare', id: 't1' })).toEqual({ value: true });
        expect(await writeTeamForGo(d, { op: 'invite-revoke', id: 'open' })).toEqual({ value: true });
        expect(await writeTeamForGo(d, { op: 'invite-revoke', id: 'gone' })).toEqual({ error: { status: 404, message: 'No such open invite' } });
    });

    it('enable refuses for a member; an unknown op is a bridge error', async () => {
        svc.membership = { memberId: 'm9', avatar: null };
        try {
            const { d } = deps(false);
            expect((await writeTeamForGo(d, { op: 'enable', patch: {} })).error).toMatchObject({ status: 409 });
        } finally {
            svc.membership = null;
        }
        await expect(writeTeamForGo(deps(false).d, { op: 'nope' })).rejects.toThrow('unknown op nope');
    });
});

describe('readTeamListenerForGo writes', () => {
    const core = { hostName: () => 'Org', teamName: () => 'Crew', membersChanged: vi.fn() } as unknown as TeamCore;

    it('join redeems the invite or answers its error', () => {
        expect(readTeamListenerForGo(core, { op: 'join', code: 'c', name: 'Ann' })).toEqual({
            value: { token: 'tok', member: { id: 'm1', name: 'Ann', avatar: null }, teamName: 'Crew' },
        });
        expect(readTeamListenerForGo(core, { op: 'join', code: 'used' })).toEqual({ error: { status: 403, message: 'Invite already used' } });
    });

    it('me authenticates, touches and writes the patch', () => {
        expect(readTeamListenerForGo(core, { op: 'me', authorization: 'Bearer bad', name: 'x' })).toEqual({ member: null });
        expect(svc.updateMemberProfile).not.toHaveBeenCalled();
        const out = readTeamListenerForGo(core, { op: 'me', authorization: 'Bearer good', name: 'Ann B', avatar: null });
        expect(out).toEqual({ member: { id: 'm1', name: 'Ann' }, value: { member: { id: 'm1', name: 'Ann B', avatar: null }, teamName: 'Crew' } });
        expect(svc.touchMember).toHaveBeenCalledWith('m1');
        expect(svc.audit).toHaveBeenCalledWith('m1', 'member.profile', { name: 'Ann B', avatar: null });
        expect(core.membersChanged).toHaveBeenCalled();
    });
});
