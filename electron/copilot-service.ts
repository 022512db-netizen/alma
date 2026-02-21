import { app, net, safeStorage } from 'electron';
import fs from 'fs';
import path from 'path';

// GitHub OAuth configuration for Copilot
const CONFIG = {
    GITHUB_CLIENT_ID: 'Iv1.b507a08c87ecfe98', // GitHub Copilot client ID (same as VS Code)
    API_URLS: {
        GITHUB_DEVICE_CODE: 'https://github.com/login/device/code',
        GITHUB_ACCESS_TOKEN: 'https://github.com/login/oauth/access_token',
        GITHUB_USER: 'https://api.github.com/user',
        COPILOT_TOKEN: 'https://api.github.com/copilot_internal/v2/token',
        COPILOT_MODELS: 'https://api.githubcopilot.com/models',
    },
    TOKEN_FILE_NAME: '.copilot_token',
    POLLING: {
        MAX_ATTEMPTS: 12,
        INITIAL_DELAY_MS: 5000,
        MAX_DELAY_MS: 16000,
    },
    DEFAULT_HEADERS: {
        accept: 'application/json',
        'editor-version': 'vscode/1.104.1',
        'editor-plugin-version': 'copilot-chat/0.26.7',
        'content-type': 'application/json',
        'user-agent': 'GitHubCopilotChat/0.26.7',
        'accept-encoding': 'gzip,deflate,br',
    } as Record<string, string>,
};

// Request headers for Copilot API calls
export const COPILOT_REQUEST_HEADERS = {
    'Copilot-Integration-Id': 'vscode-chat',
    'User-Agent': 'GitHubCopilotChat/0.26.7',
    'Editor-Version': 'vscode/1.104.1',
    'Editor-Plugin-Version': 'copilot-chat/0.26.7',
    'editor-version': 'vscode/1.104.1',
    'editor-plugin-version': 'copilot-chat/0.26.7',
    'copilot-vision-request': 'true',
} as const;

export interface AuthResponse {
    device_code: string;
    user_code: string;
    verification_uri: string;
    expires_in: number;
    interval: number;
}

export interface TokenResponse {
    access_token?: string;
    token_type?: string;
    scope?: string;
    error?: string;
    error_description?: string;
}

export interface CopilotTokenResponse {
    token: string;
    expires_at: number;
    refresh_in?: number;
    error?: string;
}

export interface UserResponse {
    login: string;
    avatar: string;
}

export interface CopilotModel {
    id: string;
    name: string;
    tokenizer?: string;
    maxInputTokens?: number;
    maxOutputTokens?: number;
    streaming?: boolean;
    tools?: boolean;
    useResponses?: boolean;
}

// Raw model response from Copilot API
interface CopilotModelApiResponse {
    id: string;
    name: string;
    version: number;
    capabilities: {
        type: string;
        tokenizer?: string;
        limits: {
            max_prompt_tokens?: number;
            max_output_tokens?: number;
        };
        supports: {
            streaming?: boolean;
            tool_calls?: boolean;
        };
    };
    model_picker_enabled: boolean;
    supported_endpoints?: string[];
    policy?: {
        state: string;
    };
}

class CopilotServiceError extends Error {
    constructor(
        message: string,
        public readonly cause?: unknown
    ) {
        super(message);
        this.name = 'CopilotServiceError';
    }
}

class CopilotService {
    private headers: Record<string, string>;
    private tokenFilePath: string;
    private cachedCopilotToken: CopilotTokenResponse | null = null;
    private cachedModels: CopilotModel[] | null = null;
    private modelsCacheTime: number = 0;
    private static readonly MODELS_CACHE_TTL_MS = 5 * 60 * 1000; // 5 minutes

    constructor() {
        this.headers = { ...CONFIG.DEFAULT_HEADERS };
        this.tokenFilePath = this.getTokenFilePath();
    }

    private getTokenFilePath(): string {
        return path.join(app.getPath('userData'), CONFIG.TOKEN_FILE_NAME);
    }

    private updateHeaders(customHeaders?: Record<string, string>): void {
        this.headers = {
            ...CONFIG.DEFAULT_HEADERS,
            ...customHeaders,
        };
    }

    private delay(ms: number): Promise<void> {
        return new Promise(resolve => setTimeout(resolve, ms));
    }

    /**
     * Step 1: Get device code for OAuth flow
     * Returns device_code and user_code for the user to authorize
     */
    async getAuthMessage(customHeaders?: Record<string, string>): Promise<AuthResponse> {
        try {
            this.updateHeaders(customHeaders);
            const response = await net.fetch(CONFIG.API_URLS.GITHUB_DEVICE_CODE, {
                method: 'POST',
                headers: {
                    ...this.headers,
                    'Content-Type': 'application/json',
                },
                body: JSON.stringify({
                    client_id: CONFIG.GITHUB_CLIENT_ID,
                    scope: 'read:user',
                }),
            });

            if (!response.ok) {
                throw new Error(`HTTP error: ${response.status}`);
            }

            return (await response.json()) as AuthResponse;
        } catch (error) {
            console.error('Failed to get auth message:', error);
            throw new CopilotServiceError('Failed to get GitHub authorization info', error);
        }
    }

    /**
     * Step 2: Poll for access token after user authorizes
     * Uses exponential backoff while waiting for user to complete authorization
     */
    async getCopilotToken(deviceCode: string, customHeaders?: Record<string, string>): Promise<TokenResponse> {
        this.updateHeaders(customHeaders);
        let currentDelay = CONFIG.POLLING.INITIAL_DELAY_MS;

        for (let attempt = 0; attempt < CONFIG.POLLING.MAX_ATTEMPTS; attempt++) {
            await this.delay(currentDelay);

            try {
                const response = await net.fetch(CONFIG.API_URLS.GITHUB_ACCESS_TOKEN, {
                    method: 'POST',
                    headers: {
                        ...this.headers,
                        'Content-Type': 'application/json',
                    },
                    body: JSON.stringify({
                        client_id: CONFIG.GITHUB_CLIENT_ID,
                        device_code: deviceCode,
                        grant_type: 'urn:ietf:params:oauth:grant-type:device_code',
                    }),
                });

                const data = (await response.json()) as TokenResponse;

                if (data.access_token) {
                    return data;
                }

                if (data.error === 'authorization_pending') {
                    // User hasn't authorized yet, continue polling
                    currentDelay = Math.min(currentDelay * 2, CONFIG.POLLING.MAX_DELAY_MS);
                    continue;
                }

                if (data.error === 'slow_down') {
                    // Need to slow down polling
                    currentDelay = Math.min(currentDelay * 2, CONFIG.POLLING.MAX_DELAY_MS);
                    continue;
                }

                if (data.error === 'expired_token') {
                    throw new CopilotServiceError('Authorization request expired. Please try again.');
                }

                if (data.error === 'access_denied') {
                    throw new CopilotServiceError('Authorization was denied by the user.');
                }

                if (data.error) {
                    throw new CopilotServiceError(`Authorization error: ${data.error_description || data.error}`);
                }
            } catch (error) {
                if (error instanceof CopilotServiceError) {
                    throw error;
                }
                console.error(`Polling attempt ${attempt + 1} failed:`, error);
            }
        }

        throw new CopilotServiceError('Authorization timed out. Please try again.');
    }

    /**
     * Save access token securely using Electron's safeStorage
     */
    async saveCopilotToken(accessToken: string): Promise<void> {
        try {
            if (!safeStorage.isEncryptionAvailable()) {
                // Fallback to plain storage if encryption is not available
                await fs.promises.writeFile(this.tokenFilePath, accessToken, 'utf8');
                return;
            }

            const encryptedToken = safeStorage.encryptString(accessToken);
            const dir = path.dirname(this.tokenFilePath);

            if (!fs.existsSync(dir)) {
                await fs.promises.mkdir(dir, { recursive: true });
            }

            await fs.promises.writeFile(this.tokenFilePath, encryptedToken);
        } catch (error) {
            console.error('Failed to save copilot token:', error);
            throw new CopilotServiceError('Failed to save token', error);
        }
    }

    /**
     * Check if user is authenticated (has saved token)
     */
    async isAuthenticated(): Promise<boolean> {
        try {
            await fs.promises.access(this.tokenFilePath);
            return true;
        } catch {
            return false;
        }
    }

    /**
     * Get the stored access token
     */
    private async getStoredAccessToken(): Promise<string | null> {
        try {
            await fs.promises.access(this.tokenFilePath);
            const encryptedToken = await fs.promises.readFile(this.tokenFilePath);

            if (!safeStorage.isEncryptionAvailable()) {
                // Fallback: read as plain text
                return encryptedToken.toString('utf8');
            }

            return safeStorage.decryptString(Buffer.from(encryptedToken));
        } catch {
            return null;
        }
    }

    /**
     * Step 3: Exchange access token for Copilot API token
     * The Copilot token is short-lived and needs to be refreshed
     */
    async getToken(customHeaders?: Record<string, string>): Promise<CopilotTokenResponse> {
        try {
            this.updateHeaders(customHeaders);
            const accessToken = await this.getStoredAccessToken();

            if (!accessToken) {
                throw new CopilotServiceError('No access token found. Please authenticate first.');
            }

            // Check if we have a cached token that's still valid
            if (this.cachedCopilotToken) {
                const now = Math.floor(Date.now() / 1000);
                // Refresh 5 minutes before expiry
                if (this.cachedCopilotToken.expires_at - now > 300) {
                    return this.cachedCopilotToken;
                }
            }

            const response = await net.fetch(CONFIG.API_URLS.COPILOT_TOKEN, {
                method: 'GET',
                headers: {
                    ...this.headers,
                    authorization: `token ${accessToken}`,
                },
            });

            if (!response.ok) {
                if (response.status === 401) {
                    // Token is invalid, clear it
                    await this.logout();
                    throw new CopilotServiceError('Access token expired. Please re-authenticate.');
                }
                throw new Error(`HTTP error: ${response.status}`);
            }

            const data = (await response.json()) as CopilotTokenResponse;

            if (data.error) {
                throw new CopilotServiceError(`Failed to get Copilot token: ${data.error}`);
            }

            // Cache the token
            this.cachedCopilotToken = data;

            return data;
        } catch (error) {
            if (error instanceof CopilotServiceError) {
                throw error;
            }
            console.error('Failed to get copilot token:', error);
            throw new CopilotServiceError('Failed to get Copilot API token', error);
        }
    }

    /**
     * Get GitHub user information
     */
    async getUser(accessToken: string): Promise<UserResponse> {
        try {
            const response = await net.fetch(CONFIG.API_URLS.GITHUB_USER, {
                method: 'GET',
                headers: {
                    Connection: 'keep-alive',
                    'user-agent': 'GitHubCopilotChat/0.26.7',
                    'Sec-Fetch-Site': 'none',
                    'Sec-Fetch-Mode': 'no-cors',
                    'Sec-Fetch-Dest': 'empty',
                    accept: 'application/json',
                    authorization: `token ${accessToken}`,
                },
            });

            if (!response.ok) {
                throw new Error(`HTTP error: ${response.status}`);
            }

            const data = (await response.json()) as { login: string; avatar_url: string };

            return {
                login: data.login,
                avatar: data.avatar_url,
            };
        } catch (error) {
            console.error('Failed to get user info:', error);
            throw new CopilotServiceError('Failed to get GitHub user info', error);
        }
    }

    /**
     * Logout - clear stored tokens
     */
    async logout(): Promise<void> {
        try {
            this.cachedCopilotToken = null;
            try {
                await fs.promises.access(this.tokenFilePath);
                await fs.promises.unlink(this.tokenFilePath);
            } catch {
                // Token file doesn't exist, nothing to delete
            }
        } catch (error) {
            console.error('Failed to logout:', error);
            throw new CopilotServiceError('Failed to logout', error);
        }
    }

    /**
     * Get available Copilot models from the API (with caching)
     * Returns cached models if available and not expired, otherwise fetches fresh data
     */
    async getModels(): Promise<CopilotModel[]> {
        // Return cached models if still valid
        const now = Date.now();
        if (this.cachedModels && now - this.modelsCacheTime < CopilotService.MODELS_CACHE_TTL_MS) {
            return this.cachedModels;
        }

        const models = await this.fetchModels();
        this.cachedModels = models;
        this.modelsCacheTime = now;
        return models;
    }

    /**
     * Fetch fresh models from the API (bypasses cache)
     * Fetches models from https://api.githubcopilot.com/models and filters for chat-enabled models
     */
    async fetchModels(): Promise<CopilotModel[]> {
        try {
            const copilotToken = await this.getToken();

            const response = await net.fetch(CONFIG.API_URLS.COPILOT_MODELS, {
                method: 'GET',
                headers: {
                    ...COPILOT_REQUEST_HEADERS,
                    Authorization: `Bearer ${copilotToken.token}`,
                },
            });

            if (!response.ok) {
                throw new Error(`HTTP error: ${response.status}`);
            }

            const data = (await response.json()) as { data: CopilotModelApiResponse[] };

            // Filter models: only chat-capable and model_picker_enabled
            const filteredModels = data.data.filter(model => model.capabilities.type === 'chat' && model.model_picker_enabled);

            // Group by name and keep the highest version
            const nameMap = new Map<string, CopilotModelApiResponse>();
            for (const model of filteredModels) {
                const existing = nameMap.get(model.name);
                if (!existing || model.version > existing.version) {
                    nameMap.set(model.name, model);
                }
            }

            // Transform to CopilotModel format
            const models: CopilotModel[] = Array.from(nameMap.values()).map(model => {
                const supportedEndpoints = model.supported_endpoints || [];
                const useResponses = supportedEndpoints.includes('/responses');

                return {
                    id: model.id,
                    name: model.name,
                    tokenizer: model.capabilities.tokenizer,
                    maxInputTokens: model.capabilities.limits.max_prompt_tokens,
                    maxOutputTokens: model.capabilities.limits.max_output_tokens,
                    streaming: model.capabilities.supports.streaming,
                    tools: model.capabilities.supports.tool_calls,
                    useResponses,
                };
            });

            return models;
        } catch (error) {
            console.error('Failed to get Copilot models:', error);
            throw new CopilotServiceError('Failed to get Copilot models', error);
        }
    }

    /**
     * Check if a model should use the Responses API based on its supported_endpoints.
     * Uses the cached models list (no extra API calls).
     */
    async isModelUsingResponses(modelId: string): Promise<boolean> {
        try {
            const models = await this.getModels();
            const model = models.find(m => m.id === modelId);
            return model?.useResponses ?? false;
        } catch {
            return false;
        }
    }

    /**
     * Clear the models cache (call this after login/logout)
     */
    clearModelsCache(): void {
        this.cachedModels = null;
        this.modelsCacheTime = 0;
    }
}

// Export singleton instance
export const copilotService = new CopilotService();
