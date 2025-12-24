import { app, net, safeStorage, shell, BrowserWindow } from 'electron';
import fs from 'fs';
import path from 'path';
import crypto from 'crypto';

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
};

export interface ClaudeOAuthTokens {
    access_token: string;
    refresh_token: string;
    expires_in: number;
    expires_at: number; // Unix timestamp (milliseconds)
    token_type: string;
    scope?: string;
    // API key created from OAuth token (for actual API calls)
    api_key?: string;
}

export interface ClaudeUserInfo {
    id: string;
    email?: string;
    name?: string;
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
    private codeInputWindow: BrowserWindow | null = null;

    constructor() {
        this.tokenFilePath = this.getTokenFilePath();
    }

    private getTokenFilePath(): string {
        return path.join(app.getPath('userData'), CONFIG.TOKEN_FILE_NAME);
    }

    /**
     * Generate authorization URL for Anthropic Console
     * Uses console.anthropic.com to get org:create_api_key scope permission
     * Uses code=true mode which displays the code on Anthropic's page for user to copy
     */
    async getAuthorizationUrl(): Promise<{ authUrl: string; codeVerifier: string; state: string }> {
        const codeVerifier = generateCodeVerifier();
        const codeChallenge = generateCodeChallenge(codeVerifier);

        // Use console.anthropic.com authorization to get create_api_key permission
        // claude.ai authorization doesn't grant this scope
        const url = new URL(CONFIG.API_URLS.AUTHORIZATION_CONSOLE);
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
     * Complete the OAuth flow by opening browser and showing code input dialog
     */
    async authorize(): Promise<ClaudeOAuthTokens> {
        const { authUrl, codeVerifier } = await this.getAuthorizationUrl();

        // Open the browser for authorization
        await shell.openExternal(authUrl);

        // Show dialog to get the code from user
        const fullCode = await this.showCodeInputDialog();

        // Exchange code for tokens
        const tokens = await this.exchangeCodeForTokens(fullCode, codeVerifier);

        // Save tokens
        await this.saveTokens(tokens);

        return tokens;
    }

    /**
     * Show a dialog for user to paste the authorization code
     */
    private showCodeInputDialog(): Promise<string> {
        return new Promise((resolve, reject) => {
            // Clean up any existing window
            if (this.codeInputWindow) {
                this.codeInputWindow.close();
                this.codeInputWindow = null;
            }

            this.codeInputWindow = new BrowserWindow({
                width: 500,
                height: 280,
                modal: true,
                resizable: false,
                minimizable: false,
                maximizable: false,
                alwaysOnTop: true,
                webPreferences: {
                    nodeIntegration: false,
                    contextIsolation: true,
                },
            });

            const html = `
<!DOCTYPE html>
<html>
<head>
    <title>Enter Authorization Code</title>
    <style>
        * { box-sizing: border-box; margin: 0; padding: 0; }
        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
            background: #1a1a1a;
            color: #e0e0e0;
            padding: 24px;
            display: flex;
            flex-direction: column;
            height: 100vh;
        }
        h2 { font-size: 18px; margin-bottom: 12px; color: #fff; }
        p { font-size: 13px; color: #999; margin-bottom: 16px; line-height: 1.5; }
        input {
            width: 100%;
            padding: 12px;
            font-size: 14px;
            border: 1px solid #333;
            border-radius: 6px;
            background: #2a2a2a;
            color: #fff;
            margin-bottom: 16px;
        }
        input:focus { outline: none; border-color: #666; }
        .buttons { display: flex; gap: 12px; justify-content: flex-end; margin-top: auto; }
        button {
            padding: 10px 20px;
            border-radius: 6px;
            font-size: 14px;
            cursor: pointer;
            border: none;
        }
        .cancel { background: #333; color: #fff; }
        .cancel:hover { background: #444; }
        .submit { background: #0066cc; color: #fff; }
        .submit:hover { background: #0077ee; }
        .submit:disabled { background: #333; color: #666; cursor: not-allowed; }
    </style>
</head>
<body>
    <h2>Enter Authorization Code</h2>
    <p>After authorizing in your browser, copy the code from the page and paste it below.</p>
    <input type="text" id="code" placeholder="Paste authorization code here..." autofocus />
    <div class="buttons">
        <button class="cancel" onclick="cancel()">Cancel</button>
        <button class="submit" id="submitBtn" onclick="submit()" disabled>Submit</button>
    </div>
    <script>
        const input = document.getElementById('code');
        const submitBtn = document.getElementById('submitBtn');

        input.addEventListener('input', () => {
            submitBtn.disabled = !input.value.trim();
        });

        input.addEventListener('keydown', (e) => {
            if (e.key === 'Enter' && input.value.trim()) submit();
            if (e.key === 'Escape') cancel();
        });

        function submit() {
            const code = input.value.trim();
            if (code) {
                window.location.href = 'callback://success?code=' + encodeURIComponent(code);
            }
        }

        function cancel() {
            window.location.href = 'callback://cancel';
        }
    </script>
</body>
</html>`;

            this.codeInputWindow.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(html)}`);

            // Handle navigation (our custom callback scheme)
            this.codeInputWindow.webContents.on('will-navigate', (event, url) => {
                event.preventDefault();

                if (url.startsWith('callback://success')) {
                    const urlObj = new URL(url);
                    const code = urlObj.searchParams.get('code');
                    if (code) {
                        resolve(code);
                    } else {
                        reject(new ClaudeSubscriptionServiceError('No code received'));
                    }
                } else if (url.startsWith('callback://cancel')) {
                    reject(new ClaudeSubscriptionServiceError('Authorization cancelled by user'));
                }

                if (this.codeInputWindow) {
                    this.codeInputWindow.close();
                    this.codeInputWindow = null;
                }
            });

            this.codeInputWindow.on('closed', () => {
                this.codeInputWindow = null;
                reject(new ClaudeSubscriptionServiceError('Authorization window closed'));
            });

            // Timeout after 10 minutes
            setTimeout(
                () => {
                    if (this.codeInputWindow) {
                        this.codeInputWindow.close();
                        this.codeInputWindow = null;
                        reject(new ClaudeSubscriptionServiceError('Authorization timeout'));
                    }
                },
                10 * 60 * 1000
            );
        });
    }

    /**
     * Wait for the OAuth callback - this now expects the user to paste the code
     * Note: state parameter is unused because we use codeVerifier as state in this implementation
     */
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    async waitForCallback(codeVerifier: string, _state: string): Promise<ClaudeOAuthTokens> {
        // Show dialog to get the code from user
        const fullCode = await this.showCodeInputDialog();

        // Exchange code for tokens
        const tokens = await this.exchangeCodeForTokens(fullCode, codeVerifier);

        // Save tokens
        await this.saveTokens(tokens);

        return tokens;
    }

    /**
     * Create an API key from OAuth access token
     * This is required because OAuth tokens can only be used with Claude Code,
     * so we create a real API key for actual API requests.
     */
    private async createApiKeyFromToken(accessToken: string): Promise<string> {
        console.log('[ClaudeSubscription] Creating API key from OAuth token...');

        const response = await net.fetch(CONFIG.API_URLS.CREATE_API_KEY, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                Authorization: `Bearer ${accessToken}`,
            },
        });

        if (!response.ok) {
            const errorText = await response.text();
            console.error('[ClaudeSubscription] Failed to create API key:', errorText);
            throw new ClaudeSubscriptionServiceError(`Failed to create API key: ${response.status}`);
        }

        const data = (await response.json()) as { raw_key: string };
        console.log('[ClaudeSubscription] API key created successfully');
        return data.raw_key;
    }

    /**
     * Exchange authorization code for tokens
     * The code format from Anthropic is: "actualCode#state"
     */
    private async exchangeCodeForTokens(fullCode: string, codeVerifier: string): Promise<ClaudeOAuthTokens> {
        // Split code and state (format: "code#state")
        const splits = fullCode.split('#');
        const code = splits[0];
        const state = splits[1] || codeVerifier; // Use verifier as fallback state

        console.log('[ClaudeSubscription] Exchanging code for tokens...');

        // Token exchange uses JSON body (as per opencode implementation)
        const response = await net.fetch(CONFIG.API_URLS.TOKEN, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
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

        // Create an API key from the OAuth token for actual API requests
        const apiKey = await this.createApiKeyFromToken(data.access_token);

        const tokens: ClaudeOAuthTokens = {
            access_token: data.access_token,
            refresh_token: data.refresh_token,
            expires_in: data.expires_in,
            expires_at: Date.now() + data.expires_in * 1000,
            token_type: data.token_type,
            scope: data.scope,
            api_key: apiKey,
        };

        return tokens;
    }

    /**
     * Refresh access token using refresh token
     */
    async refreshTokens(): Promise<ClaudeOAuthTokens> {
        const currentTokens = await this.getStoredTokens();
        if (!currentTokens || !currentTokens.refresh_token) {
            throw new ClaudeSubscriptionServiceError('No refresh token available. Please re-authenticate.');
        }

        console.log('[ClaudeSubscription] Refreshing tokens...');

        // Token refresh uses JSON body (as per opencode implementation)
        const response = await net.fetch(CONFIG.API_URLS.TOKEN, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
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

        // Create a new API key from the refreshed token
        const apiKey = await this.createApiKeyFromToken(data.access_token);

        const tokens: ClaudeOAuthTokens = {
            access_token: data.access_token,
            refresh_token: data.refresh_token,
            expires_in: data.expires_in,
            expires_at: Date.now() + data.expires_in * 1000,
            token_type: data.token_type,
            scope: data.scope,
            api_key: apiKey,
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
     * Get API key for making API requests
     * This is the key created from OAuth token, not the OAuth token itself
     */
    async getApiKey(): Promise<string> {
        // Check cache first
        if (this.cachedTokens?.api_key) {
            const now = Date.now();
            // If token is still valid, return cached API key
            if (this.cachedTokens.expires_at - now > 300000) {
                return this.cachedTokens.api_key;
            }
        }

        // Load from storage
        const tokens = await this.getStoredTokens();
        if (!tokens) {
            throw new ClaudeSubscriptionServiceError('Not authenticated. Please login first.');
        }

        // If no API key stored (old token format), need to re-authenticate
        if (!tokens.api_key) {
            throw new ClaudeSubscriptionServiceError('No API key found. Please logout and re-authenticate.');
        }

        const now = Date.now();
        // Refresh if expiring in less than 5 minutes (this will also create a new API key)
        if (tokens.expires_at - now <= 300000) {
            console.log('[ClaudeSubscription] Token expiring soon, refreshing...');
            const newTokens = await this.refreshTokens();
            this.cachedTokens = newTokens;
            if (!newTokens.api_key) {
                throw new ClaudeSubscriptionServiceError('Failed to get API key after refresh.');
            }
            return newTokens.api_key;
        }

        this.cachedTokens = tokens;
        return tokens.api_key;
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
            // Close any open code input window
            if (this.codeInputWindow) {
                this.codeInputWindow.close();
                this.codeInputWindow = null;
            }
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
