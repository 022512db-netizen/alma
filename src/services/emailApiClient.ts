import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

export interface EmailAccountPublic {
    id: string;
    name: string;
    email: string;
    imapHost: string;
    imapPort: number;
    imapSecure: boolean;
    smtpHost: string;
    smtpPort: number;
    smtpSecure: boolean;
    username: string;
    enabled: boolean;
    /** Notify when new mail lands in the inbox. */
    notify: boolean;
    status: 'unknown' | 'connected' | 'error';
    statusError: string | null;
    lastCheckedAt: string | null;
    pendingCount: number;
}

export interface InboxListItem {
    id: string;
    accountId: string;
    subject: string | null;
    from: string | null;
    date: string | null;
    snippet: string | null;
    status: 'pending' | 'dismissed' | 'done';
    hasDraft: boolean;
    sentAt: string | null;
    attachmentCount: number;
}

export interface InboxItemDetail {
    id: string;
    accountId: string;
    subject: string | null;
    fromAddr: string | null;
    toAddrs: string[];
    ccAddrs: string[];
    date: string | null;
    bodyText: string | null;
    status: 'pending' | 'dismissed' | 'done';
    sentAt: string | null;
    attachments: Array<{ filename: string; path: string; size: number; mime: string }>;
    draft: { to: string[]; cc?: string[]; subject: string; body: string } | null;
}

export interface CreateEmailAccountInput {
    name?: string;
    email: string;
    imapHost: string;
    imapPort?: number;
    imapSecure?: boolean;
    smtpHost: string;
    smtpPort?: number;
    smtpSecure?: boolean;
    username: string;
    password: string;
}

class EmailAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        if (!this.baseURL) await this.initialize();
        if (!this.baseURL) throw new Error('API server not available');
        const response = await fetchWithTimeout(`${this.baseURL}${endpoint}`, {
            headers: { 'Content-Type': 'application/json', ...options.headers },
            ...options,
        });
        if (!response.ok) {
            let message = `HTTP ${response.status}`;
            try {
                const data = await response.json();
                if (data?.error) message = data.error;
            } catch {
                /* keep status message */
            }
            throw new Error(message);
        }
        return response.json();
    }

    getAccounts(): Promise<EmailAccountPublic[]> {
        return this.request('/api/email/accounts');
    }

    createAccount(input: CreateEmailAccountInput): Promise<EmailAccountPublic> {
        return this.request('/api/email/accounts', { method: 'POST', body: JSON.stringify(input) });
    }

    updateAccount(id: string, updates: Partial<CreateEmailAccountInput> & { enabled?: boolean; notify?: boolean }): Promise<EmailAccountPublic> {
        return this.request(`/api/email/accounts/${id}`, { method: 'PUT', body: JSON.stringify(updates) });
    }

    deleteAccount(id: string): Promise<{ success: boolean }> {
        return this.request(`/api/email/accounts/${id}`, { method: 'DELETE' });
    }

    testAccount(input: Partial<CreateEmailAccountInput> & { accountId?: string }): Promise<{ imap: boolean; smtp: boolean; error?: string }> {
        return this.request('/api/email/accounts/test', { method: 'POST', body: JSON.stringify(input) });
    }

    checkAccount(id: string): Promise<{ ingested: number }> {
        return this.request(`/api/email/accounts/${id}/check`, { method: 'POST' });
    }

    getInbox(params: { status?: string; accountId?: string; limit?: number } = {}): Promise<InboxListItem[]> {
        const qs = new URLSearchParams();
        if (params.status) qs.set('status', params.status);
        if (params.accountId) qs.set('accountId', params.accountId);
        if (params.limit) qs.set('limit', String(params.limit));
        return this.request(`/api/email/inbox?${qs.toString()}`);
    }

    getInboxItem(id: string): Promise<InboxItemDetail> {
        return this.request(`/api/email/inbox/${id}`);
    }

    setStatus(id: string, status: 'pending' | 'dismissed' | 'done'): Promise<{ id: string; status: string }> {
        return this.request(`/api/email/inbox/${id}/status`, { method: 'PUT', body: JSON.stringify({ status }) });
    }

    clearDraft(id: string): Promise<{ id: string }> {
        return this.request(`/api/email/inbox/${id}/draft`, { method: 'PUT', body: JSON.stringify({ draft: null }) });
    }

    sendDraft(id: string): Promise<{ id: string; sent: boolean; messageId: string }> {
        return this.request(`/api/email/inbox/${id}/send`, { method: 'POST' });
    }
}

export const emailApiClient = new EmailAPIClient();
