import { app, safeStorage, shell } from 'electron';
import fs from 'fs';
import path from 'path';
import { networkFetch } from './network';

/**
 * OpenCode Zen ("OpenCode Go") subscription provider.
 *
 * Reverse-engineered from sst/opencode (packages/opencode/src/account/account.ts):
 *  - Login is a device-code OAuth flow against console.opencode.ai with the public
 *    client_id "opencode-cli".
 *  - The resulting access token is used directly as the Bearer for the OpenAI-compatible
 *    Zen gateway at https://opencode.ai/zen/v1 (per provider.ts: a provider's apiKey is
 *    `auth.type === "oauth" ? auth.access : auth.key`).
 *  - The model catalog comes from models.dev's `opencode` provider entry.
 *
 * Unlike claude-subscription this needs NO request cloaking — it's a plain Bearer token on
 * an OpenAI-compatible endpoint.
 */
const CONFIG = {
    CONSOLE_URL: 'https://console.opencode.ai',
    ZEN_BASE_URL: 'https://opencode.ai/zen/v1',
    CLIENT_ID: 'opencode-cli',
    MODELS_DEV_URL: 'https://models.dev/api.json',
    TOKEN_FILE_NAME: '.opencode_subscription_token',
    DEVICE_GRANT_TYPE: 'urn:ietf:params:oauth:grant-type:device_code',
    // Refresh when within 5 minutes of expiry (matches opencode's eager-refresh threshold).
    REFRESH_THRESHOLD_MS: 5 * 60 * 1000,
} as const;

export interface OpencodeTokens {
    access_token: string;
    refresh_token: string;
    expires_at: number; // epoch ms
}

export type OpencodeAuthStatus = 'idle' | 'pending' | 'authorized' | 'denied' | 'expired' | 'error';

interface DeviceState {
    deviceCode: string;
    intervalMs: number;
    expiresAt: number;
    status: OpencodeAuthStatus;
    error: string | null;
}

export interface OpencodeModel {
    id: string;
    name: string;
    contextLength?: number;
    maxOutputTokens?: number;
    supportsVision?: boolean;
    supportsTools?: boolean;
    supportsReasoning?: boolean;
}

class OpencodeSubscriptionService {
    private cachedTokens: OpencodeTokens | null = null;
    private tokenFilePath: string;
    private deviceState: DeviceState | null = null;
    private pollTimer: ReturnType<typeof setTimeout> | null = null;

    constructor() {
        this.tokenFilePath = path.join(app.getPath('userData'), CONFIG.TOKEN_FILE_NAME);
    }

    // ── Device-code OAuth ────────────────────────────────────────

    /** Kick off the device-code login: fetch a code, open the browser, start polling. */
    async startDeviceAuthorization(): Promise<{ userCode: string; verificationUri: string; expiresIn: number }> {
        const resp = await networkFetch(`${CONFIG.CONSOLE_URL}/auth/device/code`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ client_id: CONFIG.CLIENT_ID }),
        });
        if (!resp.ok) {
            throw new Error(`OpenCode device/code request failed: HTTP ${resp.status}`);
        }
        const data = (await resp.json()) as {
            device_code: string;
            user_code: string;
            verification_uri?: string;
            verification_uri_complete?: string;
            expires_in?: number;
            interval?: number;
        };
        const rawUri = data.verification_uri_complete || data.verification_uri || '/device';
        const verificationUri = rawUri.startsWith('http') ? rawUri : `${CONFIG.CONSOLE_URL}${rawUri}`;
        const expiresIn = data.expires_in ?? 900;

        this.deviceState = {
            deviceCode: data.device_code,
            intervalMs: Math.max(1, data.interval ?? 5) * 1000,
            expiresAt: Date.now() + expiresIn * 1000,
            status: 'pending',
            error: null,
        };
        // Best-effort: open the approval page for the user.
        shell.openExternal(verificationUri).catch(() => {});
        this.scheduleNextPoll();
        return { userCode: data.user_code, verificationUri, expiresIn };
    }

    getAuthStatus(): { status: OpencodeAuthStatus; error: string | null } {
        return { status: this.deviceState?.status ?? 'idle', error: this.deviceState?.error ?? null };
    }

    cancelAuthorization(): void {
        this.stopPolling();
        this.deviceState = null;
    }

    private stopPolling(): void {
        if (this.pollTimer) {
            clearTimeout(this.pollTimer);
            this.pollTimer = null;
        }
    }

    private scheduleNextPoll(): void {
        this.stopPolling();
        if (!this.deviceState || this.deviceState.status !== 'pending') return;
        this.pollTimer = setTimeout(() => void this.pollOnce(), this.deviceState.intervalMs);
    }

    private async pollOnce(): Promise<void> {
        const state = this.deviceState;
        if (!state || state.status !== 'pending') return;
        if (Date.now() > state.expiresAt) {
            state.status = 'expired';
            this.stopPolling();
            return;
        }
        try {
            const resp = await networkFetch(`${CONFIG.CONSOLE_URL}/auth/device/token`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    grant_type: CONFIG.DEVICE_GRANT_TYPE,
                    device_code: state.deviceCode,
                    client_id: CONFIG.CLIENT_ID,
                }),
            });
            const data = (await resp.json().catch(() => ({}))) as {
                access_token?: string;
                refresh_token?: string;
                expires_in?: number;
                error?: string;
                error_description?: string;
            };
            if (data.access_token && data.refresh_token) {
                await this.saveTokens({
                    access_token: data.access_token,
                    refresh_token: data.refresh_token,
                    expires_at: Date.now() + (data.expires_in ?? 3600) * 1000,
                });
                state.status = 'authorized';
                this.stopPolling();
                return;
            }
            switch (data.error) {
                case 'authorization_pending':
                    break; // keep polling
                case 'slow_down':
                    state.intervalMs += 5000;
                    break;
                case 'access_denied':
                    state.status = 'denied';
                    this.stopPolling();
                    return;
                case 'expired_token':
                    state.status = 'expired';
                    this.stopPolling();
                    return;
                default:
                    if (data.error) {
                        state.status = 'error';
                        state.error = data.error_description || data.error;
                        this.stopPolling();
                        return;
                    }
            }
        } catch (err) {
            // Transient network error — keep polling.
            console.warn('[OpencodeSubscription] poll error:', err instanceof Error ? err.message : err);
        }
        this.scheduleNextPoll();
    }

    // ── Tokens ───────────────────────────────────────────────────

    /** Valid access token, refreshing if it's within the eager-refresh window. */
    async getAccessToken(): Promise<string> {
        let tokens = await this.getStoredTokens();
        if (!tokens) {
            throw new Error('OpenCode is not authenticated. Log in first.');
        }
        if (Date.now() > tokens.expires_at - CONFIG.REFRESH_THRESHOLD_MS) {
            tokens = await this.refreshTokens();
        }
        return tokens.access_token;
    }

    async refreshTokens(): Promise<OpencodeTokens> {
        const current = await this.getStoredTokens();
        if (!current?.refresh_token) {
            throw new Error('No refresh token available.');
        }
        const resp = await networkFetch(`${CONFIG.CONSOLE_URL}/auth/device/token`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                grant_type: 'refresh_token',
                refresh_token: current.refresh_token,
                client_id: CONFIG.CLIENT_ID,
            }),
        });
        if (!resp.ok) {
            throw new Error(`OpenCode token refresh failed: HTTP ${resp.status}`);
        }
        const data = (await resp.json()) as { access_token: string; refresh_token?: string; expires_in?: number };
        const next: OpencodeTokens = {
            access_token: data.access_token,
            refresh_token: data.refresh_token || current.refresh_token,
            expires_at: Date.now() + (data.expires_in ?? 3600) * 1000,
        };
        await this.saveTokens(next);
        return next;
    }

    async isAuthenticated(): Promise<boolean> {
        return (await this.getStoredTokens()) !== null;
    }

    async logout(): Promise<void> {
        this.cancelAuthorization();
        this.cachedTokens = null;
        try {
            await fs.promises.unlink(this.tokenFilePath);
        } catch {
            /* not present — fine */
        }
    }

    private async saveTokens(tokens: OpencodeTokens): Promise<void> {
        const data = JSON.stringify(tokens);
        const dir = path.dirname(this.tokenFilePath);
        if (!fs.existsSync(dir)) {
            await fs.promises.mkdir(dir, { recursive: true });
        }
        if (!safeStorage.isEncryptionAvailable()) {
            await fs.promises.writeFile(this.tokenFilePath, data, { encoding: 'utf8', mode: 0o600 });
        } else {
            await fs.promises.writeFile(this.tokenFilePath, safeStorage.encryptString(data), { mode: 0o600 });
        }
        this.cachedTokens = tokens;
    }

    private async getStoredTokens(): Promise<OpencodeTokens | null> {
        if (this.cachedTokens) return this.cachedTokens;
        try {
            const data = await fs.promises.readFile(this.tokenFilePath);
            const jsonStr = safeStorage.isEncryptionAvailable() ? safeStorage.decryptString(Buffer.from(data)) : data.toString('utf8');
            this.cachedTokens = JSON.parse(jsonStr) as OpencodeTokens;
            return this.cachedTokens;
        } catch {
            return null;
        }
    }

    // ── Models ───────────────────────────────────────────────────

    /** Fetch the OpenCode Zen model catalog from models.dev. */
    async fetchAvailableModels(): Promise<OpencodeModel[]> {
        try {
            const resp = await networkFetch(CONFIG.MODELS_DEV_URL, {
                headers: { 'User-Agent': 'alma' },
            });
            if (!resp.ok) throw new Error(`models.dev HTTP ${resp.status}`);
            const all = (await resp.json()) as Record<string, { models?: Record<string, RawModelsDevModel> }>;
            const models = all.opencode?.models ?? {};
            return Object.values(models)
                .map(m => ({
                    id: m.id,
                    name: m.name || m.id,
                    contextLength: m.limit?.context,
                    maxOutputTokens: m.limit?.output,
                    supportsVision: Array.isArray(m.modalities?.input) ? m.modalities!.input.includes('image') : undefined,
                    supportsTools: m.tool_call,
                    supportsReasoning: m.reasoning,
                }))
                .sort((a, b) => a.id.localeCompare(b.id));
        } catch (err) {
            console.error('[OpencodeSubscription] Failed to fetch models:', err);
            return [];
        }
    }

    get zenBaseUrl(): string {
        return CONFIG.ZEN_BASE_URL;
    }
}

interface RawModelsDevModel {
    id: string;
    name?: string;
    limit?: { context?: number; output?: number };
    modalities?: { input?: string[]; output?: string[] };
    tool_call?: boolean;
    reasoning?: boolean;
}

export const opencodeSubscriptionService = new OpencodeSubscriptionService();
