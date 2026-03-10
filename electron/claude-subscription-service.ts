import { app, safeStorage, shell } from 'electron';
import fs from 'fs';
import path from 'path';
import crypto from 'crypto';
import { networkFetch } from './network';

// Claude OAuth configuration for Pro/Max subscriptions
// Based on opencode-anthropic-auth implementation
const CONFIG = {
    // Claude Code's official OAuth client ID
    CLIENT_ID: '9d1c250a-e61b-44d9-88ed-5944d1962f5e',
    API_URLS: {
        // Authorization URL for Claude Max (claude.ai) vs Console (console.anthropic.com)
        AUTHORIZATION_MAX: 'https://claude.ai/oauth/authorize',
        AUTHORIZATION_CONSOLE: 'https://console.anthropic.com/oauth/authorize',
        // Anthropic's code callback page - displays code for user to copy
        REDIRECT_URI: 'https://console.anthropic.com/oauth/code/callback',
        // Token endpoint requires /v1/ prefix
        TOKEN: 'https://console.anthropic.com/v1/oauth/token',
        // API key creation endpoint (alternative method)
        CREATE_API_KEY: 'https://api.anthropic.com/api/oauth/claude_cli/create_api_key',
        API_BASE: 'https://api.anthropic.com',
    },
    // OAuth scopes required for API access
    SCOPES: 'org:create_api_key user:profile user:inference',
    TOKEN_FILE_NAME: '.claude_subscription_token',
    // Anthropic beta headers for OAuth access
    ANTHROPIC_BETA_HEADERS: 'oauth-2025-04-20,claude-code-20250219,interleaved-thinking-2025-05-14,fine-grained-tool-streaming-2025-05-14',
    // User-Agent to match OpenCode's Bun runtime (required for Anthropic OAuth endpoints)
    USER_AGENT: 'ai-sdk/anthropic/2.0.50 ai-sdk/provider-utils/3.0.18 runtime/bun/1.3.5',
};

export interface ClaudeOAuthTokens {
    access_token: string;
    refresh_token: string;
    expires_in: number;
    expires_at: number; // Unix timestamp (milliseconds)
    token_type: string;
    scope?: string;
}

export interface ClaudeUserInfo {
    id: string;
    email?: string;
    name?: string;
}

export interface ClaudeRateLimitInfo {
    limit: number;
    remaining: number;
    reset: string; // ISO timestamp
}

export interface ClaudeUsageQuota {
    daily?: {
        used: number; // percentage 0-100
        reset: string; // ISO timestamp or human-readable
        limit: number;
        remaining: number;
    };
    weekly?: {
        used: number;
        reset: string;
        limit: number;
        remaining: number;
    };
    email?: string;
    raw?: Record<string, string>; // raw headers for debugging
}

export interface ClaudeModel {
    id: string;
    name: string;
    maxInputTokens?: number;
    maxOutputTokens?: number;
}

class ClaudeSubscriptionServiceError extends Error {
    constructor(
        message: string,
        public readonly cause?: unknown
    ) {
        super(message);
        this.name = 'ClaudeSubscriptionServiceError';
    }
}

// PKCE utilities
function generateCodeVerifier(): string {
    // Generate a random 43-128 character string for PKCE
    return crypto.randomBytes(32).toString('base64url');
}

function generateCodeChallenge(verifier: string): string {
    // S256: Base64URL(SHA256(verifier))
    return crypto.createHash('sha256').update(verifier).digest('base64url');
}

class ClaudeSubscriptionService {
    private tokenFilePath: string;
    private cachedTokens: ClaudeOAuthTokens | null = null;
    private pendingCodeVerifier: string | null = null;

    constructor() {
        this.tokenFilePath = this.getTokenFilePath();
    }

    private getTokenFilePath(): string {
        return path.join(app.getPath('userData'), CONFIG.TOKEN_FILE_NAME);
    }

    /**
     * Generate authorization URL for Claude Max (claude.ai)
     * Uses code=true mode which displays the code on Anthropic's page for user to copy
     * Exactly matches opencode-anthropic-auth implementation
     */
    async getAuthorizationUrl(): Promise<{ authUrl: string; codeVerifier: string; state: string }> {
        const codeVerifier = generateCodeVerifier();
        const codeChallenge = generateCodeChallenge(codeVerifier);

        // Use claude.ai for Claude Pro/Max authorization (exactly like opencode)
        const url = new URL(CONFIG.API_URLS.AUTHORIZATION_MAX);
        url.searchParams.set('code', 'true'); // Request code display mode
        url.searchParams.set('client_id', CONFIG.CLIENT_ID);
        url.searchParams.set('response_type', 'code');
        url.searchParams.set('redirect_uri', CONFIG.API_URLS.REDIRECT_URI);
        url.searchParams.set('scope', CONFIG.SCOPES);
        url.searchParams.set('code_challenge', codeChallenge);
        url.searchParams.set('code_challenge_method', 'S256');
        // Use verifier as state (like opencode does)
        url.searchParams.set('state', codeVerifier);

        return {
            authUrl: url.toString(),
            codeVerifier,
            state: codeVerifier,
        };
    }

    /**
     * Start the OAuth flow - opens browser and returns the codeVerifier
     * The frontend will display the input field for the authorization code
     */
    async startAuthorization(): Promise<{ codeVerifier: string }> {
        const { authUrl, codeVerifier } = await this.getAuthorizationUrl();

        // Store the code verifier for later use
        this.pendingCodeVerifier = codeVerifier;

        // Open the browser for authorization
        await shell.openExternal(authUrl);

        return { codeVerifier };
    }

    /**
     * Complete the OAuth flow with the authorization code from the user
     */
    async completeAuthorization(fullCode: string, codeVerifier?: string): Promise<ClaudeOAuthTokens> {
        // Use provided codeVerifier or the pending one
        const verifier = codeVerifier || this.pendingCodeVerifier;
        if (!verifier) {
            throw new ClaudeSubscriptionServiceError('No code verifier available. Please start authorization first.');
        }

        // Exchange code for tokens
        const tokens = await this.exchangeCodeForTokens(fullCode, verifier);

        // Save tokens
        await this.saveTokens(tokens);

        // Clear the pending verifier
        this.pendingCodeVerifier = null;

        return tokens;
    }

    /**
     * Legacy authorize method - kept for backward compatibility
     * Now requires the code to be passed in
     */
    async authorize(): Promise<ClaudeOAuthTokens> {
        throw new ClaudeSubscriptionServiceError('Direct authorize() is deprecated. Use startAuthorization() and completeAuthorization() instead.');
    }

    /**
     * Cancel pending authorization
     */
    cancelAuthorization(): void {
        this.pendingCodeVerifier = null;
    }

    /**
     * Exchange authorization code for tokens
     * The code format from Anthropic is: "actualCode#state"
     * Exactly matches opencode-anthropic-auth implementation
     */
    private async exchangeCodeForTokens(fullCode: string, codeVerifier: string): Promise<ClaudeOAuthTokens> {
        // Split code and state (format: "code#state")
        const splits = fullCode.split('#');
        const code = splits[0];
        const state = splits[1] || codeVerifier; // Use verifier as fallback state

        console.log('[ClaudeSubscription] Exchanging code for tokens...');

        // Token exchange uses JSON body (as per opencode implementation)
        // User-Agent is critical - Anthropic validates this and rejects non-matching requests
        // Use networkFetch to respect proxy settings
        const response = await networkFetch(CONFIG.API_URLS.TOKEN, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'User-Agent': CONFIG.USER_AGENT,
            },
            body: JSON.stringify({
                code: code,
                state: state,
                grant_type: 'authorization_code',
                client_id: CONFIG.CLIENT_ID,
                redirect_uri: CONFIG.API_URLS.REDIRECT_URI,
                code_verifier: codeVerifier,
            }),
        });

        if (!response.ok) {
            const errorText = await response.text();
            console.error('[ClaudeSubscription] Token exchange failed:', errorText);
            throw new ClaudeSubscriptionServiceError(`Failed to exchange code for tokens: ${response.status}`);
        }

        const data = (await response.json()) as {
            access_token: string;
            refresh_token: string;
            expires_in: number;
            token_type: string;
            scope?: string;
        };

        console.log('[ClaudeSubscription] Token exchange successful');

        const tokens: ClaudeOAuthTokens = {
            access_token: data.access_token,
            refresh_token: data.refresh_token,
            expires_in: data.expires_in,
            expires_at: Date.now() + data.expires_in * 1000,
            token_type: data.token_type,
            scope: data.scope,
        };

        return tokens;
    }

    /**
     * Refresh access token using refresh token
     * Exactly matches opencode-anthropic-auth implementation
     */
    async refreshTokens(): Promise<ClaudeOAuthTokens> {
        const currentTokens = await this.getStoredTokens();
        if (!currentTokens || !currentTokens.refresh_token) {
            throw new ClaudeSubscriptionServiceError('No refresh token available. Please re-authenticate.');
        }

        console.log('[ClaudeSubscription] Refreshing tokens...');

        // Token refresh uses JSON body (as per opencode implementation)
        // User-Agent is critical - Anthropic validates this and rejects non-matching requests
        // Use networkFetch to respect proxy settings
        const response = await networkFetch(CONFIG.API_URLS.TOKEN, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'User-Agent': CONFIG.USER_AGENT,
            },
            body: JSON.stringify({
                grant_type: 'refresh_token',
                refresh_token: currentTokens.refresh_token,
                client_id: CONFIG.CLIENT_ID,
            }),
        });

        if (!response.ok) {
            const errorText = await response.text();
            console.error('[ClaudeSubscription] Token refresh failed:', errorText);
            // Clear tokens on refresh failure
            await this.logout();
            throw new ClaudeSubscriptionServiceError(`Failed to refresh tokens: ${response.status}`);
        }

        const data = (await response.json()) as {
            access_token: string;
            refresh_token: string;
            expires_in: number;
            token_type: string;
            scope?: string;
        };

        const tokens: ClaudeOAuthTokens = {
            access_token: data.access_token,
            refresh_token: data.refresh_token,
            expires_in: data.expires_in,
            expires_at: Date.now() + data.expires_in * 1000,
            token_type: data.token_type,
            scope: data.scope,
        };

        await this.saveTokens(tokens);
        console.log('[ClaudeSubscription] Token refresh successful');
        return tokens;
    }

    /**
     * Get valid access token, refreshing if necessary
     */
    async getAccessToken(): Promise<string> {
        // Check cache first
        if (this.cachedTokens) {
            const now = Date.now();
            // Refresh 5 minutes before expiry (300000ms)
            if (this.cachedTokens.expires_at - now > 300000) {
                return this.cachedTokens.access_token;
            }
        }

        // Load from storage
        const tokens = await this.getStoredTokens();
        if (!tokens) {
            throw new ClaudeSubscriptionServiceError('Not authenticated. Please login first.');
        }

        const now = Date.now();
        // Refresh if expiring in less than 5 minutes
        if (tokens.expires_at - now <= 300000) {
            console.log('[ClaudeSubscription] Token expiring soon, refreshing...');
            const newTokens = await this.refreshTokens();
            this.cachedTokens = newTokens;
            return newTokens.access_token;
        }

        this.cachedTokens = tokens;
        return tokens.access_token;
    }

    /**
     * Save tokens securely
     */
    private async saveTokens(tokens: ClaudeOAuthTokens): Promise<void> {
        try {
            const data = JSON.stringify(tokens);

            if (!safeStorage.isEncryptionAvailable()) {
                await fs.promises.writeFile(this.tokenFilePath, data, 'utf8');
                this.cachedTokens = tokens;
                return;
            }

            const encrypted = safeStorage.encryptString(data);
            const dir = path.dirname(this.tokenFilePath);

            if (!fs.existsSync(dir)) {
                await fs.promises.mkdir(dir, { recursive: true });
            }

            await fs.promises.writeFile(this.tokenFilePath, encrypted);
            this.cachedTokens = tokens;
        } catch (error) {
            console.error('[ClaudeSubscription] Failed to save tokens:', error);
            throw new ClaudeSubscriptionServiceError('Failed to save tokens', error);
        }
    }

    /**
     * Get stored tokens
     */
    private async getStoredTokens(): Promise<ClaudeOAuthTokens | null> {
        try {
            await fs.promises.access(this.tokenFilePath);
            const data = await fs.promises.readFile(this.tokenFilePath);

            let jsonStr: string;
            if (!safeStorage.isEncryptionAvailable()) {
                jsonStr = data.toString('utf8');
            } else {
                jsonStr = safeStorage.decryptString(Buffer.from(data));
            }

            return JSON.parse(jsonStr) as ClaudeOAuthTokens;
        } catch {
            return null;
        }
    }

    /**
     * Check if user is authenticated
     */
    async isAuthenticated(): Promise<boolean> {
        try {
            const tokens = await this.getStoredTokens();
            return tokens !== null;
        } catch {
            return false;
        }
    }

    /**
     * Check if token is valid (not expired)
     */
    async isTokenValid(): Promise<boolean> {
        try {
            const tokens = await this.getStoredTokens();
            if (!tokens) return false;

            const now = Date.now();
            // Token is valid if it won't expire in the next minute (60000ms)
            return tokens.expires_at - now > 60000;
        } catch {
            return false;
        }
    }

    /**
     * Logout - clear stored tokens
     */
    async logout(): Promise<void> {
        try {
            this.cachedTokens = null;
            this.pendingCodeVerifier = null;
            try {
                await fs.promises.access(this.tokenFilePath);
                await fs.promises.unlink(this.tokenFilePath);
            } catch {
                // File doesn't exist
            }
        } catch (error) {
            console.error('[ClaudeSubscription] Failed to logout:', error);
            throw new ClaudeSubscriptionServiceError('Failed to logout', error);
        }
    }

    /**
     * Get user profile (email) from Anthropic
     */
    async getUserProfile(): Promise<{ email?: string; name?: string }> {
        const accessToken = await this.getAccessToken();
        const headers = {
            authorization: `Bearer ${accessToken}`,
            'anthropic-version': '2023-06-01',
            'anthropic-beta': CONFIG.ANTHROPIC_BETA_HEADERS,
            'user-agent': CONFIG.USER_AGENT,
        };

        // Try multiple endpoints to get user profile
        const endpoints = ['https://api.anthropic.com/api/auth/user_info', 'https://console.anthropic.com/api/auth/user_info'];

        for (const endpoint of endpoints) {
            try {
                const response = await networkFetch(endpoint, { headers });
                if (response.ok) {
                    const data = (await response.json()) as Record<string, unknown>;
                    const email = (data.email as string) || (data.email_address as string);
                    const name = (data.name as string) || (data.display_name as string) || (data.full_name as string);
                    if (email || name) {
                        console.log('[ClaudeSubscription] Got user profile from', endpoint);
                        return { email, name };
                    }
                }
            } catch (err) {
                console.log('[ClaudeSubscription] Failed to get profile from', endpoint, err);
            }
        }

        console.log('[ClaudeSubscription] Could not get user profile from any endpoint');
        return {};
    }

    /**
     * Get usage quota by making a lightweight API call and parsing rate limit headers
     */
    async getUsageQuota(): Promise<ClaudeUsageQuota> {
        const accessToken = await this.getAccessToken();

        // Try count_tokens endpoint first (lightweight, doesn't consume quota)
        const headers: Record<string, string> = {
            authorization: `Bearer ${accessToken}`,
            'anthropic-version': '2023-06-01',
            'anthropic-beta': CONFIG.ANTHROPIC_BETA_HEADERS,
            'content-type': 'application/json',
            'user-agent': CONFIG.USER_AGENT,
        };

        let response: Response | null = null;

        // Try POST /v1/messages/count_tokens (lightweight, no quota consumption)
        try {
            response = await networkFetch('https://api.anthropic.com/v1/messages/count_tokens', {
                method: 'POST',
                headers,
                body: JSON.stringify({
                    model: 'claude-sonnet-4-20250514',
                    messages: [{ role: 'user', content: 'hi' }],
                }),
            });
        } catch (err) {
            console.log('[ClaudeSubscription] count_tokens failed:', err);
        }

        // Fallback: try GET /v1/models
        if (!response || !response.ok) {
            try {
                response = await networkFetch('https://api.anthropic.com/v1/models', {
                    headers: {
                        authorization: `Bearer ${accessToken}`,
                        'anthropic-version': '2023-06-01',
                        'anthropic-beta': CONFIG.ANTHROPIC_BETA_HEADERS,
                        'user-agent': CONFIG.USER_AGENT,
                    },
                });
            } catch (err) {
                console.log('[ClaudeSubscription] models endpoint failed:', err);
            }
        }

        if (!response) {
            return {};
        }

        // Collect all rate limit headers
        const raw: Record<string, string> = {};
        response.headers.forEach((value, key) => {
            if (key.toLowerCase().includes('ratelimit') || key.toLowerCase().includes('rate-limit') || key.toLowerCase().includes('retry')) {
                raw[key.toLowerCase()] = value;
            }
        });

        console.log('[ClaudeSubscription] Rate limit headers:', raw);

        const result: ClaudeUsageQuota = { raw };

        // Parse daily/current rate limits (tokens-based)
        const tokensLimit = parseInt(raw['anthropic-ratelimit-tokens-limit'] || raw['x-ratelimit-limit-tokens'] || '0');
        const tokensRemaining = parseInt(raw['anthropic-ratelimit-tokens-remaining'] || raw['x-ratelimit-remaining-tokens'] || '0');
        const tokensReset = raw['anthropic-ratelimit-tokens-reset'] || raw['x-ratelimit-reset-tokens'] || '';

        if (tokensLimit > 0) {
            const used = Math.round(((tokensLimit - tokensRemaining) / tokensLimit) * 100);
            result.daily = {
                used,
                reset: tokensReset,
                limit: tokensLimit,
                remaining: tokensRemaining,
            };
        }

        // Try input tokens as an alternative for daily
        if (!result.daily) {
            const inputLimit = parseInt(raw['anthropic-ratelimit-input-tokens-limit'] || '0');
            const inputRemaining = parseInt(raw['anthropic-ratelimit-input-tokens-remaining'] || '0');
            const inputReset = raw['anthropic-ratelimit-input-tokens-reset'] || '';

            if (inputLimit > 0) {
                const used = Math.round(((inputLimit - inputRemaining) / inputLimit) * 100);
                result.daily = {
                    used,
                    reset: inputReset,
                    limit: inputLimit,
                    remaining: inputRemaining,
                };
            }
        }

        // Try requests-based rate limits for weekly/secondary
        const reqLimit = parseInt(raw['anthropic-ratelimit-requests-limit'] || raw['x-ratelimit-limit-requests'] || '0');
        const reqRemaining = parseInt(raw['anthropic-ratelimit-requests-remaining'] || raw['x-ratelimit-remaining-requests'] || '0');
        const reqReset = raw['anthropic-ratelimit-requests-reset'] || raw['x-ratelimit-reset-requests'] || '';

        if (reqLimit > 0) {
            const used = Math.round(((reqLimit - reqRemaining) / reqLimit) * 100);
            result.weekly = {
                used,
                reset: reqReset,
                limit: reqLimit,
                remaining: reqRemaining,
            };
        }

        // Check for output tokens as weekly alternative
        if (!result.weekly) {
            const outputLimit = parseInt(raw['anthropic-ratelimit-output-tokens-limit'] || '0');
            const outputRemaining = parseInt(raw['anthropic-ratelimit-output-tokens-remaining'] || '0');
            const outputReset = raw['anthropic-ratelimit-output-tokens-reset'] || '';

            if (outputLimit > 0) {
                const used = Math.round(((outputLimit - outputRemaining) / outputLimit) * 100);
                result.weekly = {
                    used,
                    reset: outputReset,
                    limit: outputLimit,
                    remaining: outputRemaining,
                };
            }
        }

        return result;
    }

    /**
     * Get available models for Claude Pro/Max subscription
     */
    getAvailableModels(): ClaudeModel[] {
        // Claude Pro/Max typically provides access to all Claude models
        return [
            {
                id: 'claude-sonnet-4-20250514',
                name: 'Claude Sonnet 4',
                maxInputTokens: 200000,
                maxOutputTokens: 64000,
            },
            {
                id: 'claude-3-5-sonnet-20241022',
                name: 'Claude 3.5 Sonnet',
                maxInputTokens: 200000,
                maxOutputTokens: 8192,
            },
            {
                id: 'claude-3-5-haiku-20241022',
                name: 'Claude 3.5 Haiku',
                maxInputTokens: 200000,
                maxOutputTokens: 8192,
            },
            {
                id: 'claude-3-opus-20240229',
                name: 'Claude 3 Opus',
                maxInputTokens: 200000,
                maxOutputTokens: 4096,
            },
            {
                id: 'claude-opus-4-20250514',
                name: 'Claude Opus 4',
                maxInputTokens: 200000,
                maxOutputTokens: 32000,
            },
        ];
    }

    /**
     * Get the Anthropic beta header value for OAuth requests
     */
    getAnthropicBetaHeader(): string {
        return CONFIG.ANTHROPIC_BETA_HEADERS;
    }

    /**
     * Get API base URL
     */
    getApiBaseUrl(): string {
        return CONFIG.API_URLS.API_BASE;
    }
}

// Export singleton instance
export const claudeSubscriptionService = new ClaudeSubscriptionService();
