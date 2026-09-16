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
    state: 'stopped' | 'connecting' | 'connected' | 'error';
    lastError: string | null;
}

export interface TeamStatus {
    mode: 'host' | 'member' | 'none';
    host: {
        enabled: boolean;
        port: number;
        name: string;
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
        teamName: string | null;
        state: 'idle' | 'connecting' | 'connected' | 'error';
        lastError: string | null;
    };
    me: { id: string; name: string } | null;
}

export interface TeamChannel {
    threadId: string;
    name: string;
    createdAt: string;
    generating: boolean;
    messageCount: number;
    lastMessageAt: string | null;
}

export interface TeamAuthor {
    memberId: string;
    name: string;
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
        source?: string;
        [key: string]: unknown;
    };
}

export interface TeamMemberInfo {
    id: string;
    name: string;
    status: 'active' | 'revoked';
    online: boolean;
}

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

export interface TeamInvite {
    code: string;
    expiresAt: string;
    /** Relay URL first (works anywhere), then LAN addresses. */
    hostUrls: string[];
    /** `<hostUrl>#<code>` — the one string to hand out; null when the host has no address yet. */
    link: string | null;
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
        input: { text: string; replyToSlotId?: string | null; askTeamAlma?: boolean }
    ): Promise<{ asked: boolean; steered: boolean; reason: TeamSubmitReason }> {
        return this.request(`/api/team/channels/${encodeURIComponent(threadId)}/submit`, { method: 'POST', body: JSON.stringify(input) });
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

    getMembers(): Promise<{ organizer: { id: string; name: string }; members: TeamMemberInfo[] }> {
        return this.request('/api/team/members');
    }

    join(hostUrl: string, code: string, name: string): Promise<TeamStatus['client']> {
        return this.request('/api/team/join', { method: 'POST', body: JSON.stringify({ hostUrl, code, name }) }, 30_000);
    }

    /** Join with the one-string invite link the organizer handed out. */
    joinWithLink(invite: string, name: string): Promise<TeamStatus['client']> {
        return this.request('/api/team/join', { method: 'POST', body: JSON.stringify({ invite, name }) }, 30_000);
    }

    leave(): Promise<TeamStatus['client']> {
        return this.request('/api/team/leave', { method: 'POST' });
    }

    // organizer

    enableHost(input: { port?: number; name?: string; relay?: boolean }): Promise<TeamStatus['host']> {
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
}

export const teamApiClient = new TeamAPIClient();
