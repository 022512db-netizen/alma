/**
 * 团队主机 (team host) — the host-side ledger.
 *
 * One Alma instance is the venue; other people's Almas connect to it. This
 * module owns the tables that make that possible and nothing else:
 *
 *   team_members   who may talk to the member listener (token = sha256 only)
 *   team_invites   one-shot invite codes minted by the organizer
 *   team_channels  which chat_threads are team channels — the ONLY threads
 *                  the member listener can ever see. A thread not listed here
 *                  does not exist as far as members are concerned, which is
 *                  what keeps the organizer's private chats out of a team API
 *                  even if a route has a bug.
 *   team_membership the member-side record when THIS instance joined someone
 *                  else's host (single row).
 *   team_audit     append-only log of member actions.
 *
 * See docs/team-workspace-design.md.
 */
import crypto from 'crypto';
import type Database from 'better-sqlite3';
import { databaseService } from '../database-sqlite';

export type TeamRole = 'organizer' | 'member';

export interface TeamMember {
    id: string;
    name: string;
    role: TeamRole;
    status: 'active' | 'revoked';
    invitedAt: string;
    joinedAt: string | null;
    revokedAt: string | null;
    lastSeenAt: string | null;
}

export interface TeamChannel {
    threadId: string;
    name: string;
    createdAt: string;
}

export interface TeamMembership {
    hostUrl: string;
    token: string;
    memberId: string;
    name: string;
    teamName: string;
    joinedAt: string;
}

export interface TeamAuthor {
    memberId: string;
    name: string;
}

export const ORGANIZER_ID = 'organizer';

interface MemberRow {
    id: string;
    name: string;
    role: TeamRole;
    status: 'active' | 'revoked';
    token_hash: string | null;
    invited_at: string;
    joined_at: string | null;
    revoked_at: string | null;
    last_seen_at: string | null;
}

function db(): Database.Database {
    const sqlite = databaseService.getSqlite();
    if (!sqlite) throw new Error('Database not initialized');
    return sqlite;
}

export function ensureTeamTables(): void {
    const s = db();
    s.exec(`
        CREATE TABLE IF NOT EXISTS team_members (
            id TEXT PRIMARY KEY,
            name TEXT NOT NULL,
            role TEXT NOT NULL DEFAULT 'member',
            status TEXT NOT NULL DEFAULT 'active',
            token_hash TEXT,
            invited_at TEXT NOT NULL,
            joined_at TEXT,
            revoked_at TEXT,
            last_seen_at TEXT
        )
    `);
    s.exec(`
        CREATE TABLE IF NOT EXISTS team_invites (
            code_hash TEXT PRIMARY KEY,
            name TEXT,
            created_at TEXT NOT NULL,
            expires_at TEXT NOT NULL,
            used_by TEXT,
            used_at TEXT
        )
    `);
    s.exec(`
        CREATE TABLE IF NOT EXISTS team_channels (
            thread_id TEXT PRIMARY KEY,
            name TEXT NOT NULL,
            created_at TEXT NOT NULL
        )
    `);
    s.exec(`
        CREATE TABLE IF NOT EXISTS team_membership (
            id INTEGER PRIMARY KEY CHECK (id = 1),
            host_url TEXT NOT NULL,
            token TEXT NOT NULL,
            member_id TEXT NOT NULL,
            name TEXT NOT NULL,
            team_name TEXT NOT NULL DEFAULT '',
            joined_at TEXT NOT NULL
        )
    `);
    s.exec(`
        CREATE TABLE IF NOT EXISTS team_audit (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            ts TEXT NOT NULL,
            actor TEXT NOT NULL,
            action TEXT NOT NULL,
            detail TEXT
        )
    `);
}

const sha256 = (s: string) => crypto.createHash('sha256').update(s).digest('hex');
const now = () => new Date().toISOString();

function rowToMember(r: MemberRow): TeamMember {
    return {
        id: r.id,
        name: r.name,
        role: r.role,
        status: r.status,
        invitedAt: r.invited_at,
        joinedAt: r.joined_at,
        revokedAt: r.revoked_at,
        lastSeenAt: r.last_seen_at,
    };
}

export function audit(actor: string, action: string, detail?: Record<string, unknown>): void {
    try {
        db()
            .prepare('INSERT INTO team_audit (ts, actor, action, detail) VALUES (?, ?, ?, ?)')
            .run(now(), actor, action, detail ? JSON.stringify(detail) : null);
    } catch (err) {
        console.warn('[Team] audit write failed:', err);
    }
}

// ---------------------------------------------------------------- invites

/** Mint a one-shot invite code. The code itself is returned exactly once. */
export function createInvite(name?: string, ttlMs = 7 * 24 * 3600_000): { code: string; expiresAt: string } {
    const code = crypto.randomBytes(9).toString('base64url'); // 12 chars, easy to paste
    const expiresAt = new Date(Date.now() + ttlMs).toISOString();
    db()
        .prepare('INSERT INTO team_invites (code_hash, name, created_at, expires_at) VALUES (?, ?, ?, ?)')
        .run(sha256(code), name ?? null, now(), expiresAt);
    audit(ORGANIZER_ID, 'invite.create', { name: name ?? null, expiresAt });
    return { code, expiresAt };
}

export function listInvites(): Array<{ name: string | null; createdAt: string; expiresAt: string; usedBy: string | null; usedAt: string | null }> {
    const rows = db().prepare('SELECT name, created_at, expires_at, used_by, used_at FROM team_invites ORDER BY created_at DESC').all() as Array<{
        name: string | null;
        created_at: string;
        expires_at: string;
        used_by: string | null;
        used_at: string | null;
    }>;
    return rows.map(r => ({ name: r.name, createdAt: r.created_at, expiresAt: r.expires_at, usedBy: r.used_by, usedAt: r.used_at }));
}

/**
 * Turn an invite code into a member + bearer token. The token is returned
 * exactly once; only its hash is stored.
 */
export function redeemInvite(code: string, requestedName: string): { token: string; member: TeamMember } {
    const s = db();
    const row = s.prepare('SELECT * FROM team_invites WHERE code_hash = ?').get(sha256(code)) as
        | { code_hash: string; name: string | null; expires_at: string; used_by: string | null }
        | undefined;
    if (!row) throw Object.assign(new Error('Invalid invite code'), { status: 403 });
    if (row.used_by) throw Object.assign(new Error('Invite code already used'), { status: 403 });
    if (row.expires_at < now()) throw Object.assign(new Error('Invite code expired'), { status: 403 });

    const name = (requestedName || row.name || '').trim().slice(0, 64) || 'member';
    const id = `m_${crypto.randomBytes(6).toString('hex')}`;
    const token = `alma_tm_${crypto.randomBytes(24).toString('hex')}`;
    const ts = now();
    const tx = s.transaction(() => {
        s.prepare('INSERT INTO team_members (id, name, role, status, token_hash, invited_at, joined_at) VALUES (?, ?, ?, ?, ?, ?, ?)').run(
            id,
            name,
            'member',
            'active',
            sha256(token),
            ts,
            ts
        );
        s.prepare('UPDATE team_invites SET used_by = ?, used_at = ? WHERE code_hash = ?').run(id, ts, row.code_hash);
    });
    tx();
    audit(id, 'member.join', { name });
    const member = s.prepare('SELECT * FROM team_members WHERE id = ?').get(id) as MemberRow;
    return { token, member: rowToMember(member) };
}

// ---------------------------------------------------------------- members

export function authenticateToken(token: string | undefined | null): TeamMember | null {
    if (!token || !token.startsWith('alma_tm_')) return null;
    const row = db().prepare("SELECT * FROM team_members WHERE token_hash = ? AND status = 'active'").get(sha256(token)) as MemberRow | undefined;
    return row ? rowToMember(row) : null;
}

export function touchMember(id: string): void {
    try {
        db().prepare('UPDATE team_members SET last_seen_at = ? WHERE id = ?').run(now(), id);
    } catch {
        /* cosmetic */
    }
}

export function listMembers(): TeamMember[] {
    const rows = db().prepare('SELECT * FROM team_members ORDER BY invited_at ASC').all() as MemberRow[];
    return rows.map(rowToMember);
}

export function getMember(id: string): TeamMember | null {
    const row = db().prepare('SELECT * FROM team_members WHERE id = ?').get(id) as MemberRow | undefined;
    return row ? rowToMember(row) : null;
}

export function revokeMember(id: string): TeamMember | null {
    const s = db();
    s.prepare("UPDATE team_members SET status = 'revoked', revoked_at = ?, token_hash = NULL WHERE id = ? AND status = 'active'").run(now(), id);
    audit(ORGANIZER_ID, 'member.revoke', { id });
    return getMember(id);
}

// ---------------------------------------------------------------- channels

export function listChannels(): TeamChannel[] {
    const rows = db().prepare('SELECT thread_id, name, created_at FROM team_channels ORDER BY created_at ASC').all() as Array<{
        thread_id: string;
        name: string;
        created_at: string;
    }>;
    return rows.map(r => ({ threadId: r.thread_id, name: r.name, createdAt: r.created_at }));
}

export function getChannel(threadId: string): TeamChannel | null {
    const r = db().prepare('SELECT thread_id, name, created_at FROM team_channels WHERE thread_id = ?').get(threadId) as
        | { thread_id: string; name: string; created_at: string }
        | undefined;
    return r ? { threadId: r.thread_id, name: r.name, createdAt: r.created_at } : null;
}

export function isTeamChannel(threadId: string): boolean {
    return !!db().prepare('SELECT 1 FROM team_channels WHERE thread_id = ?').get(threadId);
}

/** Register an existing thread as a team channel. Creating the thread is the caller's job. */
export function registerChannel(threadId: string, name: string): TeamChannel {
    db().prepare('INSERT OR REPLACE INTO team_channels (thread_id, name, created_at) VALUES (?, ?, ?)').run(threadId, name, now());
    audit(ORGANIZER_ID, 'channel.create', { threadId, name });
    return getChannel(threadId)!;
}

export function unregisterChannel(threadId: string): void {
    db().prepare('DELETE FROM team_channels WHERE thread_id = ?').run(threadId);
    audit(ORGANIZER_ID, 'channel.remove', { threadId });
}

// ---------------------------------------------------------------- membership (member side)

export function getMembership(): TeamMembership | null {
    const r = db().prepare('SELECT * FROM team_membership WHERE id = 1').get() as
        | { host_url: string; token: string; member_id: string; name: string; team_name: string; joined_at: string }
        | undefined;
    if (!r) return null;
    return { hostUrl: r.host_url, token: r.token, memberId: r.member_id, name: r.name, teamName: r.team_name, joinedAt: r.joined_at };
}

export function setMembership(m: TeamMembership | null): void {
    const s = db();
    if (!m) {
        s.prepare('DELETE FROM team_membership WHERE id = 1').run();
        return;
    }
    s.prepare('INSERT OR REPLACE INTO team_membership (id, host_url, token, member_id, name, team_name, joined_at) VALUES (1, ?, ?, ?, ?, ?, ?)').run(
        m.hostUrl,
        m.token,
        m.memberId,
        m.name,
        m.teamName,
        m.joinedAt
    );
}

// ---------------------------------------------------------------- policy

/**
 * P0 team Alma policy: `on_mention`. The team's Alma answers only when a
 * submission addresses it by name (or the submitter asks explicitly).
 */
export function mentionsTeamAlma(text: string): boolean {
    return /(^|[\s(（,，:：])@alma\b/i.test(text);
}
