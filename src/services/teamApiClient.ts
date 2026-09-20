import type { APIServerInfo } from '@/types';
import type { UIMessage } from 'ai';
import { fetchWithTimeout } from './fetchWithTimeout';

/**
 * API client for the team host (团队主机). Mirrors the loopback `/api/team/*`
 * routes; the same routes serve a hosting instance (organizer) and a joined
 * instance (member) — the renderer never talks to the host machine directly.
 * `alma team` uses the same routes.
 */

/** The relay tunnel in front of the host — lets people outside the LAN join. */
export interface TeamRelayStatus {
    enabled: boolean;
    signedIn: boolean;
    accountEmail: string | null;
    url: string | null;
    state: 'stopped' | 'connecting' | 'connected' | 'error' | 'replaced';
    lastError: string | null;
}

export interface TeamStatus {
    mode: 'host' | 'member' | 'none';
    host: {
        enabled: boolean;
        port: number;
        name: string;
        email: string;
        avatar: string | null;
        running: boolean;
        connectedMembers: string[];
        channels: number;
        members: number;
        lanAddresses: string[];
        relay: TeamRelayStatus;
    };
    client: {
        joined: boolean;
        hostUrl: string | null;
        memberId: string | null;
        name: string | null;
        email: string | null;
        avatar: string | null;
        teamName: string | null;
        state: 'idle' | 'connecting' | 'connected' | 'error';
        lastError: string | null;
    };
    me: TeamMe | null;
}

/** How I appear to the team. `avatar` is a Gravatar hash; the email never leaves this machine. */
export interface TeamMe {
    id: string;
    name: string;
    email: string;
    avatar: string | null;
}

export interface TeamChannel {
    threadId: string;
    name: string;
    /** 'channel' = created for the team; 'thread' = one of the organizer's own threads, shared. */
    kind: 'channel' | 'thread';
    createdAt: string;
    /** Set while archived: readable by everyone, closed to new posts, listed apart. */
    archivedAt: string | null;
    generating: boolean;
    messageCount: number;
    lastMessageAt: string | null;
}

export interface TeamAuthor {
    memberId: string;
    name: string;
    /** Gravatar hash (sha256 of the lowercase email), or null for initials. */
    avatar?: string | null;
}

export interface TeamMessage {
    id: string;
    threadId: string;
    role: UIMessage['role'];
    parts: UIMessage['parts'];
    timestamp: string;
    metadata: {
        teamAuthor?: TeamAuthor;
        slotId?: string;
        depth?: number;
        replyToSlotId?: string;
        /** The passage of the replied-to message this reply points at. */
        quote?: string;
        source?: string;
        [key: string]: unknown;
    };
}

export interface TeamMemberInfo {
    id: string;
    name: string;
    avatar: string | null;
    status: 'active' | 'revoked';
    online: boolean;
}

export interface TeamMembers {
    organizer: { id: string; name: string; avatar: string | null };
    members: TeamMemberInfo[];
}

/** An image attached to a submission: this machine's gallery URL (the loopback inlines it for the host). */
export interface TeamSubmitFile {
    url: string;
    mediaType: string;
    filename?: string;
}

/** Route every channel image is named by; `resolveFileUrl` makes it absolute for `<img>`. */
export const TEAM_FILE_ROUTE = '/api/team/files/';

/** A submission proposed by this machine's Alma; posted only when the person confirms. */
export interface TeamDraft {
    threadId: string;
    text: string;
    replyToSlotId: string | null;
    createdAt: string;
}

export type TeamAlmaMode = 'silent' | 'on_mention' | 'topics';

/** When the team's Alma answers — set by the organizer, read by everyone. */
export interface TeamPolicy {
    mode: TeamAlmaMode;
    topics: string[];
    rate: { perMember: number | null; perChannel: number | null };
    updatedAt: string | null;
}

export type TeamSubmitReason = 'asked' | 'mention' | 'topic' | 'not_addressed' | 'silent' | 'rate_member' | 'rate_channel';

export type TeamInviteReason = 'relay_off' | 'sign_in' | 'connecting' | 'error';

export interface TeamInvite {
    code: string;
    expiresAt: string;
    /** Relay URL first (works anywhere), then LAN addresses. */
    hostUrls: string[];
    /**
     * `<hostUrl>#<code>[,<host>:<port>…]` — the one string to hand out. Leads
     * through the relay when the host is reachable there, else to its first
     * LAN address (works on that network only); null only when the host has
     * no address at all.
     */
    link: string | null;
    /** Whether `link` goes through the relay, so it opens from anywhere. */
    viaRelay: boolean;
    /** Why `link` does not go through the relay, when it does not. */
    reason: TeamInviteReason | null;
    relayError: string | null;
}

class TeamAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    async getWebSocketURL(): Promise<string | null> {
        if (!this.baseURL) await this.initialize();
        return this.baseURL ? this.baseURL.replace(/^http/, 'ws') + '/ws/team' : null;
    }

    private async request<T>(endpoint: string, init?: RequestInit, timeoutMs?: number): Promise<T> {
        if (!this.baseURL) await this.initialize();
        if (!this.baseURL) throw new Error('API server not available');
        const response = await fetchWithTimeout(
            `${this.baseURL}${endpoint}`,
            { ...init, headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) } },
            timeoutMs
        );
        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    getStatus(): Promise<TeamStatus> {
        return this.request('/api/team/status');
    }

    updateMe(patch: { name?: string; email?: string }): Promise<TeamMe> {
        return this.request('/api/team/me', { method: 'PUT', body: JSON.stringify(patch) });
    }

    /** Channel image URLs are relative (`/api/team/files/<name>`); prefix this instance's server for `<img>`. */
    resolveFileUrl(url: string): string {
        if (url.startsWith(TEAM_FILE_ROUTE) && this.baseURL) return `${this.baseURL}${url}`;
        return url;
    }

    async search(query: string): Promise<Array<TeamMessage & { channelName: string; channelKind?: 'channel' | 'thread' }>> {
        const r = await this.request<{ results: Array<TeamMessage & { channelName: string; channelKind?: 'channel' | 'thread' }> }>(
            `/api/team/search?q=${encodeURIComponent(query)}`
        );
        return r.results;
    }

    async getChannels(): Promise<TeamChannel[]> {
        const r = await this.request<{ channels: TeamChannel[] }>('/api/team/channels');
        return r.channels;
    }

    async getMessages(threadId: string): Promise<TeamMessage[]> {
        const r = await this.request<{ messages: TeamMessage[] }>(`/api/team/channels/${encodeURIComponent(threadId)}/messages`);
        return r.messages;
    }

    submit(
        threadId: string,
        input: { text: string; replyToSlotId?: string | null; quote?: string | null; askTeamAlma?: boolean; files?: TeamSubmitFile[] }
    ): Promise<{ asked: boolean; steered: boolean; reason: TeamSubmitReason }> {
        return this.request(`/api/team/channels/${encodeURIComponent(threadId)}/submit`, { method: 'POST', body: JSON.stringify(input) }, 60_000);
    }

    async getDraft(): Promise<TeamDraft | null> {
        const r = await this.request<{ draft: TeamDraft | null }>('/api/team/drafts');
        return r.draft;
    }

    clearDraft(): Promise<{ draft: null }> {
        return this.request('/api/team/drafts', { method: 'DELETE' });
    }

    async getPolicy(): Promise<TeamPolicy> {
        const r = await this.request<{ policy: TeamPolicy }>('/api/team/policy');
        return r.policy;
    }

    getMembers(): Promise<TeamMembers> {
        return this.request('/api/team/members');
    }

    join(hostUrl: string, code: string, name: string, email?: string): Promise<TeamStatus['client']> {
        return this.request('/api/team/join', { method: 'POST', body: JSON.stringify({ hostUrl, code, name, email }) }, 30_000);
    }

    /** Join with the one-string invite link the organizer handed out. */
    joinWithLink(invite: string, name: string, email?: string): Promise<TeamStatus['client']> {
        return this.request('/api/team/join', { method: 'POST', body: JSON.stringify({ invite, name, email }) }, 30_000);
    }

    leave(): Promise<TeamStatus['client']> {
        return this.request('/api/team/leave', { method: 'POST' });
    }

    // organizer

    enableHost(input: { port?: number; name?: string; email?: string; relay?: boolean }): Promise<TeamStatus['host']> {
        return this.request('/api/team/host/enable', { method: 'POST', body: JSON.stringify(input) });
    }

    disableHost(): Promise<TeamStatus['host']> {
        return this.request('/api/team/host/disable', { method: 'POST' });
    }

    setRelay(enabled: boolean): Promise<TeamStatus['host']> {
        return this.request('/api/team/host/relay', { method: 'PUT', body: JSON.stringify({ enabled }) });
    }

    /** Returns the community sign-in URL to open in the browser; the callback stores the relay token. */
    beginRelaySignIn(): Promise<{ url: string; state: string }> {
        return this.request('/api/team/host/relay/sign-in', { method: 'POST' });
    }

    createInvite(name?: string): Promise<TeamInvite> {
        return this.request('/api/team/host/invites', { method: 'POST', body: JSON.stringify({ name }) });
    }

    revokeMember(id: string): Promise<{ member: TeamMemberInfo }> {
        return this.request(`/api/team/host/members/${encodeURIComponent(id)}/revoke`, { method: 'POST' });
    }

    async setPolicy(patch: Partial<Pick<TeamPolicy, 'mode' | 'topics' | 'rate'>>): Promise<TeamPolicy> {
        const r = await this.request<{ policy: TeamPolicy }>('/api/team/policy', { method: 'PUT', body: JSON.stringify(patch) });
        return r.policy;
    }

    createChannel(name: string, workspaceId?: string): Promise<{ channel: TeamChannel }> {
        return this.request('/api/team/host/channels', { method: 'POST', body: JSON.stringify({ name, workspaceId }) });
    }

    /** Share one of my own threads with the team — history and all. Idempotent. */
    shareThread(threadId: string): Promise<{ channel: TeamChannel }> {
        return this.request('/api/team/host/channels/share', { method: 'POST', body: JSON.stringify({ threadId }) });
    }

    /** Close a channel's discussion without deleting it, or reopen it. Organizer only. */
    setChannelArchived(threadId: string, archived: boolean): Promise<{ channel: TeamChannel }> {
        return this.request(`/api/team/host/channels/${encodeURIComponent(threadId)}/archived`, { method: 'PUT', body: JSON.stringify({ archived }) });
    }

    /** Take a shared thread back; members' posts stay in it. */
    unshareThread(threadId: string): Promise<{ ok: true }> {
        return this.request(`/api/team/host/channels/${encodeURIComponent(threadId)}`, { method: 'DELETE' });
    }
}

export const teamApiClient = new TeamAPIClient();
