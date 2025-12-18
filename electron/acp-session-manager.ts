/**
 * ACP Session Manager
 *
 * Manages per-conversation ACP (Agent Communication Protocol) sessions.
 * Each chat thread gets its own persistent session that is cleaned up when the thread is deleted.
 */

import { createACPProvider } from '@mcpc-tech/acp-ai-provider';
import type { MCPServer } from './database-schema';
import { isMCPStdioConfig } from './database-schema';

// Type for the ACP provider instance returned by createACPProvider
type ACPProviderInstance = ReturnType<typeof createACPProvider>;

export interface ACPSessionConfig {
    command: string;
    args: string[];
    cwd: string;
    mcpServers: MCPServer[];
    authMethodId?: string; // Authentication method ID (e.g., 'chatgpt', 'codex-api-key', 'openai-api-key')
}

interface ACPSession {
    provider: ACPProviderInstance;
    threadId: string;
    providerId: string;
    createdAt: Date;
    config: ACPSessionConfig;
}

/**
 * MCP server configuration types for ACP provider
 */
type ACPMcpStdioServer = {
    type: 'stdio';
    name: string;
    command: string;
    args: string[];
    env?: Record<string, string>;
};

type ACPMcpSseServer = {
    type: 'sse';
    name: string;
    url: string;
    headers?: Array<{ name: string; value: string }>;
};

type ACPMcpServer = ACPMcpStdioServer | ACPMcpSseServer;

/**
 * Convert MCP server database records to the format expected by ACP provider
 */
function convertMcpServersToACPFormat(mcpServers: MCPServer[]): ACPMcpServer[] {
    return mcpServers
        .filter(server => server.enabled)
        .map(server => {
            if (isMCPStdioConfig(server.config)) {
                const stdioConfig = server.config as { command: string; args?: string[]; env?: Record<string, string> };
                return {
                    type: 'stdio' as const,
                    name: server.name,
                    command: stdioConfig.command,
                    args: stdioConfig.args || [],
                    env: stdioConfig.env || {},
                };
            } else {
                const remoteConfig = server.config as { url: string };
                return {
                    type: 'sse' as const,
                    name: server.name,
                    url: remoteConfig.url,
                    headers: [],
                };
            }
        });
}

class ACPSessionManager {
    private sessions: Map<string, ACPSession> = new Map();

    /**
     * Generate a unique session key from threadId and providerId
     */
    private getSessionKey(threadId: string, providerId: string): string {
        return `${threadId}:${providerId}`;
    }

    /**
     * Get an existing session or create a new one for a thread
     */
    async getOrCreateSession(threadId: string, providerId: string, config: ACPSessionConfig): Promise<ACPProviderInstance> {
        const sessionKey = this.getSessionKey(threadId, providerId);
        const existingSession = this.sessions.get(sessionKey);

        if (existingSession) {
            console.log(`[ACP] Reusing existing session for thread ${threadId}, provider ${providerId}`);
            return existingSession.provider;
        }

        console.log(`[ACP] Creating new session for thread ${threadId}, provider ${providerId}`);
        console.log(`[ACP] Command: ${config.command}, Args: ${JSON.stringify(config.args)}`);
        console.log(`[ACP] CWD: ${config.cwd}`);
        console.log(`[ACP] MCP Servers: ${config.mcpServers.length}`);
        console.log(`[ACP] Auth Method ID: ${config.authMethodId || 'none'}`);

        const mcpServersConfig = convertMcpServersToACPFormat(config.mcpServers);

        const providerOptions: Parameters<typeof createACPProvider>[0] = {
            command: config.command,
            args: config.args,
            session: {
                cwd: config.cwd,
                // Use type assertion as the runtime format matches the documented API
                // but TypeScript types may differ slightly
                mcpServers: mcpServersConfig as Parameters<typeof createACPProvider>[0]['session']['mcpServers'],
            },
            persistSession: true,
        };

        // Add authMethodId if provided
        if (config.authMethodId) {
            (providerOptions as unknown as Record<string, unknown>).authMethodId = config.authMethodId;
        }

        const provider = createACPProvider(providerOptions);

        const session: ACPSession = {
            provider,
            threadId,
            providerId,
            createdAt: new Date(),
            config,
        };

        this.sessions.set(sessionKey, session);
        return provider;
    }

    /**
     * Clean up a specific session by threadId
     * Called when a chat thread is deleted
     */
    async cleanupSession(threadId: string): Promise<void> {
        const keysToDelete: string[] = [];

        for (const [key, session] of this.sessions.entries()) {
            if (session.threadId === threadId) {
                console.log(`[ACP] Cleaning up session for thread ${threadId}, provider ${session.providerId}`);
                try {
                    session.provider.cleanup();
                } catch (error) {
                    console.error(`[ACP] Error cleaning up session:`, error);
                }
                keysToDelete.push(key);
            }
        }

        for (const key of keysToDelete) {
            this.sessions.delete(key);
        }
    }

    /**
     * Clean up a specific session by threadId and providerId
     */
    async cleanupSessionForProvider(threadId: string, providerId: string): Promise<void> {
        const sessionKey = this.getSessionKey(threadId, providerId);
        const session = this.sessions.get(sessionKey);

        if (session) {
            console.log(`[ACP] Cleaning up session for thread ${threadId}, provider ${providerId}`);
            try {
                session.provider.cleanup();
            } catch (error) {
                console.error(`[ACP] Error cleaning up session:`, error);
            }
            this.sessions.delete(sessionKey);
        }
    }

    /**
     * Clean up all sessions
     * Called when the application is shutting down
     */
    async cleanupAllSessions(): Promise<void> {
        console.log(`[ACP] Cleaning up all ${this.sessions.size} sessions`);

        for (const [key, session] of this.sessions.entries()) {
            try {
                session.provider.cleanup();
            } catch (error) {
                console.error(`[ACP] Error cleaning up session ${key}:`, error);
            }
        }

        this.sessions.clear();
    }

    /**
     * Get session info for debugging
     */
    getSessionInfo(): Array<{ threadId: string; providerId: string; createdAt: Date }> {
        return Array.from(this.sessions.values()).map(session => ({
            threadId: session.threadId,
            providerId: session.providerId,
            createdAt: session.createdAt,
        }));
    }

    /**
     * Check if a session exists for a thread
     */
    hasSession(threadId: string, providerId: string): boolean {
        return this.sessions.has(this.getSessionKey(threadId, providerId));
    }
}

// Export singleton instance
export const acpSessionManager = new ACPSessionManager();
