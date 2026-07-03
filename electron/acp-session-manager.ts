/**
 * ACP Session Manager
 *
 * Manages per-conversation ACP (Agent Communication Protocol) sessions.
 * Each chat thread gets its own persistent session that is cleaned up when the thread is deleted.
 */

import { appendFileSync } from 'node:fs';
import { createACPProvider } from '@mcpc-tech/acp-ai-provider';
import { buildAcpEnv } from './acp-launch';
import type { MCPServer } from './database-schema';
import { isMCPStdioConfig } from './database-schema';
import { requestToolApproval } from './tool-approval';
import { toolHooksContext } from './tools/toolHooks';

export interface PersistedApprovalDecision {
    action: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
    reason?: string;
    decidedAt: number;
}

/**
 * Callback data for tool_call_update session updates
 * This is called when ACP reports a tool execution result
 */
export interface ACPToolExecutionResult {
    toolCallId: string;
    toolName: string;
    output: unknown;
    isError: boolean;
    status: string;
    threadId: string;
    providerId: string;
    approvalDecision?: PersistedApprovalDecision;
    // Parent Task tool-call id for a subagent tool call (from acp-extension-claude's
    // forwarded parent_tool_use_id). Lets the update path nest a subagent tool call
    // even when its completion arrives after the stream ended (background/async agents).
    parentToolCallId?: string;
}

export type ACPToolExecutionResultCallback = (result: ACPToolExecutionResult) => void;

// Type for the ACP provider instance returned by createACPProvider
type ACPProviderInstance = ReturnType<typeof createACPProvider>;

/**
 * ACP Available Command structure (from ACP protocol)
 * @see https://agentclientprotocol.com/protocol/slash-commands
 */
export interface ACPAvailableCommand {
    name: string;
    description: string;
    input?: {
        hint: string;
    } | null;
}

/**
 * Type for session update notifications from ACP protocol
 */
interface ACPSessionUpdateNotification {
    update: {
        sessionUpdate: string;
        availableCommands?: ACPAvailableCommand[];
        [key: string]: unknown;
    };
}

/**
 * ACP Permission Option kind
 * @see https://agentclientprotocol.com/protocol/tool-calls#permission-options
 */
type ACPPermissionOptionKind = 'allow_once' | 'allow_always' | 'reject_once' | 'reject_always';

/**
 * ACP Permission Option structure
 */
interface ACPPermissionOption {
    optionId: string;
    name: string;
    kind: ACPPermissionOptionKind;
}

/**
 * ACP Tool Call Update (partial, for permission requests)
 * @see https://agentclientprotocol.com/protocol/tool-calls#updating
 */
interface ACPToolCallUpdate {
    toolCallId: string;
    title?: string | null; // Human-readable title
    rawInput?: unknown; // Tool input arguments
    kind?: string | null; // Tool kind (e.g., 'bash', 'file', etc.)
}

/**
 * ACP Request Permission Request
 * @see https://agentclientprotocol.com/protocol/tool-calls#requesting-permission
 */
interface ACPRequestPermissionRequest {
    sessionId: string;
    toolCall: ACPToolCallUpdate;
    options: ACPPermissionOption[];
}

/**
 * ACP Request Permission Response
 */
interface ACPRequestPermissionResponse {
    outcome: {
        outcome: 'selected' | 'cancelled';
        optionId?: string;
    };
}

function formatRawInputForDisplay(rawInput: unknown): string | null {
    if (rawInput === null || rawInput === undefined) {
        return null;
    }
    if (typeof rawInput === 'string') {
        return rawInput;
    }
    try {
        return JSON.stringify(rawInput, null, 2);
    } catch {
        return String(rawInput);
    }
}

function toPersistedApprovalDecision(approval: { action: PersistedApprovalDecision['action']; denyReason?: string }): PersistedApprovalDecision {
    return {
        action: approval.action,
        reason: approval.denyReason,
        decidedAt: Date.now(),
    };
}

/**
 * [TEMP DIAGNOSTIC] File-based trace for the ACP subagent-nesting capture chain
 * (console is flooded by heap logs in dev). Remove once nesting is verified.
 */
function acpDebugLog(entry: Record<string, unknown>): void {
    try {
        appendFileSync('/tmp/alma-acp-debug.log', JSON.stringify({ t: new Date().toISOString().slice(11, 23), ...entry }) + '\n');
    } catch {
        /* ignore */
    }
}

export interface ACPSessionConfig {
    command: string;
    args: string[];
    cwd: string;
    mcpServers: MCPServer[];
    requestThreadId?: string; // Thread that should receive approvals / tool updates
    authMethodId?: string; // Authentication method ID (e.g., 'chatgpt', 'codex-api-key', 'openai-api-key')
    apiProviderEnv?: {
        // Environment variables for external API provider
        // For Claude Code ACP (Anthropic-compatible):
        ANTHROPIC_BASE_URL?: string;
        ANTHROPIC_AUTH_TOKEN?: string;
        // Note: Do NOT set ANTHROPIC_API_KEY when using ANTHROPIC_AUTH_TOKEN - causes auth conflict
        // Model mapping for Claude Code (when using third-party providers like Moonshot)
        ANTHROPIC_MODEL?: string;
        ANTHROPIC_DEFAULT_OPUS_MODEL?: string;
        ANTHROPIC_DEFAULT_SONNET_MODEL?: string;
        ANTHROPIC_DEFAULT_HAIKU_MODEL?: string;
        CLAUDE_CODE_SUBAGENT_MODEL?: string;
        // For Codex ACP (OpenAI-compatible):
        OPENAI_BASE_URL?: string;
        OPENAI_API_KEY?: string;
    };
    // For Codex ACP: the linked provider ID and target model selected by user
    linkedProviderId?: string;
    targetModelId?: string;
}

interface ACPSession {
    provider: ACPProviderInstance;
    threadId: string;
    providerId: string;
    createdAt: Date;
    config: ACPSessionConfig;
    availableCommands: ACPAvailableCommand[];
    handlerSetUp: boolean;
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
    private commandUpdateListeners: Map<string, Set<(commands: ACPAvailableCommand[]) => void>> = new Map();
    // Maps an ACP tool call id → its parent Task's tool call id, captured from
    // `_meta.claudeCode.parentToolUseId` on subagent tool_call / tool_call_update
    // notifications (forwarded by acp-extension-claude; Zed's claude-code-acp drops it).
    // The stream layer reads this to nest subagent tool calls under their Task.
    private acpToolParents: Map<string, string> = new Map();
    // Map from linkedProviderId to targetModelId (for Codex ACP Responses API proxy)
    private linkedProviderModelMap: Map<string, string> = new Map();
    // Callback for tool_call_update session updates
    private toolExecutionResultCallback: ACPToolExecutionResultCallback | null = null;

    /**
     * Set callback for tool_call_update session updates.
     * This is called when ACP reports a tool execution result.
     */
    setToolExecutionResultCallback(callback: ACPToolExecutionResultCallback | null): void {
        this.toolExecutionResultCallback = callback;
    }

    /**
     * Generate a unique session key from threadId and providerId
     */
    private getSessionKey(threadId: string, providerId: string): string {
        return `${threadId}:${providerId}`;
    }

    /**
     * Set up session update handler to capture available commands
     * Must be called AFTER initSession() has been called on the provider
     * Uses internal ACP provider client API
     *
     * Note: The ACP provider's doStream() sets a new handler on every message,
     * so we wrap the setSessionUpdateHandler method to intercept all notifications.
     */
    setupSessionUpdateHandler(threadId: string, providerId: string): boolean {
        const sessionKey = this.getSessionKey(threadId, providerId);
        const session = this.sessions.get(sessionKey);

        if (!session) {
            console.log(`[ACP] Cannot set up handler - session not found for ${sessionKey}`);
            return false;
        }

        // Check if handler is already set up
        if (session.handlerSetUp) {
            return true;
        }

        // Access internal client through the language model instance
        // The ACP provider stores the client internally but doesn't expose it publicly
        try {
            // Get the language model (should already be created after initSession)
            const languageModel = session.provider.languageModel();

            // Access the internal client (this is accessing internal implementation)
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const internalModel = languageModel as any;
            const client = internalModel.client;

            acpDebugLog({ ev: 'setup', key: sessionKey, hasClient: !!client, hasSetter: typeof client?.setSessionUpdateHandler === 'function' });

            // Robust capture point: patch `client.sessionUpdate` — the ACP SDK's
            // ClientSideConnection invokes this method for EVERY session/update
            // notification, regardless of whether/when the provider swaps its own
            // handler via setSessionUpdateHandler. This is where we capture the
            // subagent parentage (_meta.claudeCode.parentToolUseId) reliably.
            if (client && typeof client.sessionUpdate === 'function' && !client.__almaSessionUpdatePatched) {
                const originalSessionUpdate = client.sessionUpdate.bind(client);
                client.__almaSessionUpdatePatched = true;
                client.sessionUpdate = (params: ACPSessionUpdateNotification) => {
                    try {
                        const rawUpdate = params?.update as
                            | {
                                  sessionUpdate?: string;
                                  toolCallId?: string;
                                  _meta?: { claudeCode?: { parentToolUseId?: string } };
                              }
                            | undefined;
                        const parentToolUseId = rawUpdate?._meta?.claudeCode?.parentToolUseId;
                        if (typeof parentToolUseId === 'string' && parentToolUseId && typeof rawUpdate?.toolCallId === 'string' && rawUpdate.toolCallId) {
                            if (this.acpToolParents.size > 5000) {
                                this.acpToolParents.clear();
                            }
                            this.acpToolParents.set(rawUpdate.toolCallId, parentToolUseId);
                        }
                        const su = rawUpdate?.sessionUpdate;
                        if (su === 'tool_call' || su === 'tool_call_update') {
                            const u = rawUpdate as unknown as Record<string, unknown>;
                            acpDebugLog({
                                ev: 'notif',
                                su,
                                tc: String(rawUpdate?.toolCallId ?? '').slice(-8),
                                hasParent: !!parentToolUseId,
                                parent: parentToolUseId ? String(parentToolUseId).slice(-8) : null,
                                keys: Object.keys(u).join(','),
                                meta: JSON.stringify(u._meta ?? null)?.slice(0, 300),
                                title: typeof u.title === 'string' ? (u.title as string).slice(0, 40) : undefined,
                            });
                        }
                    } catch {
                        /* capture must never break the notification flow */
                    }
                    return originalSessionUpdate(params);
                };
                console.log(`[ACP] Patched client.sessionUpdate for ${sessionKey} (parentage capture)`);
            }

            if (client && typeof client.setSessionUpdateHandler === 'function') {
                // Wrap the setSessionUpdateHandler method to intercept all notifications
                // This is necessary because doStream() sets a new handler on every message
                const originalSetHandler = client.setSessionUpdateHandler.bind(client);
                const commandUpdateListeners = this.commandUpdateListeners;

                client.setSessionUpdateHandler = (handler: (notification: ACPSessionUpdateNotification) => void) => {
                    // Wrap the handler to also capture available_commands_update
                    const wrappedHandler = (notification: ACPSessionUpdateNotification) => {
                        // Log all session updates for debugging
                        console.log(`[ACP] Session update for ${sessionKey}:`, notification.update?.sessionUpdate);

                        // Capture subagent parentage: acp-extension-claude forwards the SDK's
                        // parent_tool_use_id as `_meta.claudeCode.parentToolUseId` on every
                        // subagent tool_call / tool_call_update. Record it (runs BEFORE the
                        // wrapped provider handler emits the stream part, so the stream layer
                        // can look it up when it creates the child tool part).
                        const rawUpdate = notification.update as {
                            toolCallId?: string;
                            _meta?: { claudeCode?: { parentToolUseId?: string } };
                        };
                        const parentToolUseId = rawUpdate?._meta?.claudeCode?.parentToolUseId;
                        if (typeof parentToolUseId === 'string' && parentToolUseId && typeof rawUpdate.toolCallId === 'string' && rawUpdate.toolCallId) {
                            // Bound the map so a very long session can't grow it unbounded.
                            if (this.acpToolParents.size > 5000) {
                                this.acpToolParents.clear();
                            }
                            this.acpToolParents.set(rawUpdate.toolCallId, parentToolUseId);
                        }
                        // [TEMP DIAGNOSTIC] secondary signal: the setter-interception path fired too.
                        const _su = (rawUpdate as { sessionUpdate?: string }).sessionUpdate;
                        if (_su === 'tool_call' || _su === 'tool_call_update') {
                            acpDebugLog({ ev: 'wrap', su: _su, tc: String(rawUpdate.toolCallId).slice(-8), hasParent: !!parentToolUseId });
                        }

                        // Handle available_commands_update before passing to original handler
                        if (notification.update?.sessionUpdate === 'available_commands_update') {
                            const commands = notification.update.availableCommands || [];
                            console.log(
                                `[ACP] Received available commands update for ${sessionKey}:`,
                                commands.map(c => c.name)
                            );

                            // Update the session's available commands
                            session.availableCommands = commands;

                            // Notify listeners
                            const listeners = commandUpdateListeners.get(sessionKey);
                            if (listeners) {
                                for (const listener of listeners) {
                                    listener(commands);
                                }
                            }
                        }

                        // Handle tool_call_update - notify callback to update tool state in database
                        if (notification.update?.sessionUpdate === 'tool_call_update') {
                            const update = notification.update as {
                                sessionUpdate: string;
                                toolCallId: string;
                                title?: string;
                                rawOutput?: unknown;
                                content?: unknown;
                                status?: string;
                            };
                            const toolCallId = update.toolCallId;
                            const toolName = update.title || update.toolCallId;
                            const output = update.rawOutput ?? update.content ?? null;
                            const status = update.status || 'completed';
                            const isError = status === 'failed';

                            console.log(`[ACP] Tool call update for ${sessionKey}:`, toolCallId, status);

                            // Notify callback to update tool state
                            if (this.toolExecutionResultCallback) {
                                this.toolExecutionResultCallback({
                                    toolCallId,
                                    toolName,
                                    output,
                                    isError,
                                    status,
                                    threadId: session.config.requestThreadId || session.threadId,
                                    providerId,
                                    // Nesting: parent Task id for a subagent tool call (captured above).
                                    parentToolCallId: this.acpToolParents.get(toolCallId),
                                });
                            }
                        }

                        // Call the original handler
                        // Wrap in try-catch to handle "Controller is already closed" errors
                        // which occur when notifications arrive after the stream has completed
                        if (handler) {
                            try {
                                handler(notification);
                            } catch (handlerError: unknown) {
                                // Ignore "Controller is already closed" errors - these are expected
                                // when session updates arrive after streaming has completed
                                const errorData = handlerError as { data?: { details?: string } };
                                const errorDetails = errorData?.data?.details || '';
                                const errorMessage = handlerError instanceof Error ? handlerError.message : String(handlerError);
                                const isControllerClosedError =
                                    errorMessage.includes('Controller is already closed') || errorDetails.includes('Controller is already closed');
                                if (!isControllerClosedError) {
                                    console.error(`[ACP] Error in session update handler for ${sessionKey}:`, handlerError);
                                }
                            }
                        }
                    };

                    // Call the original setSessionUpdateHandler with our wrapped handler
                    originalSetHandler(wrappedHandler);
                };

                session.handlerSetUp = true;
                console.log(`[ACP] Set up session update handler wrapper for ${sessionKey}`);

                // Immediately set our own handler to be ready for notifications
                // This triggers the wrapper and ensures we capture future notifications
                client.setSessionUpdateHandler((notification: ACPSessionUpdateNotification) => {
                    // The wrapper will handle this - this is just to register our interest
                    console.log(`[ACP] Received notification in initial handler:`, notification.update?.sessionUpdate);
                });

                // Set up permission request handler for ACP tool calls
                if (typeof client.setPermissionRequestHandler === 'function') {
                    client.setPermissionRequestHandler(async (params: ACPRequestPermissionRequest): Promise<ACPRequestPermissionResponse> => {
                        const toolName = params.toolCall.title || params.toolCall.kind || 'Unknown Tool';
                        const rawInputText = formatRawInputForDisplay(params.toolCall.rawInput);
                        const hooksContext = toolHooksContext.getContext();
                        const isSubagentExecution = hooksContext?.sessionId?.startsWith('subagent:') === true;
                        const requestThreadId = session.config.requestThreadId || session.threadId;

                        if (this.toolExecutionResultCallback) {
                            this.toolExecutionResultCallback({
                                toolCallId: params.toolCall.toolCallId,
                                toolName,
                                output: null,
                                isError: false,
                                status: 'permission-requested',
                                threadId: requestThreadId,
                                providerId,
                            });
                        }

                        const approvalMessage = [
                            `ACP requested permission for tool: ${toolName}`,
                            params.toolCall.kind ? `Kind: ${params.toolCall.kind}` : null,
                            rawInputText ? '' : null,
                            rawInputText ? 'Input:' : null,
                            rawInputText,
                        ]
                            .filter(Boolean)
                            .join('\n');

                        const approval = await requestToolApproval({
                            source: 'acp',
                            title: 'Allow ACP Tool Permission?',
                            message: approvalMessage,
                            confirmLabel: 'Allow',
                            cancelLabel: 'Deny',
                            type: 'warning',
                            threadId: requestThreadId,
                            metadata: {
                                providerId,
                                toolCallId: params.toolCall.toolCallId,
                                toolName,
                                kind: params.toolCall.kind,
                                isSubagent: isSubagentExecution,
                                source: hooksContext?.source,
                            },
                        });

                        const preferredAllowKind = approval.action === 'allow_always' ? 'allow_always' : 'allow_once';
                        const fallbackAllowKind = preferredAllowKind === 'allow_always' ? 'allow_once' : 'allow_always';
                        const allowOption = params.options.find(o => o.kind === preferredAllowKind) ?? params.options.find(o => o.kind === fallbackAllowKind);
                        const rejectOption = params.options.find(o => o.kind === 'reject_once') ?? params.options.find(o => o.kind === 'reject_always');
                        const approvalDecision = toPersistedApprovalDecision(approval);

                        if (approval.approved && allowOption) {
                            if (this.toolExecutionResultCallback) {
                                this.toolExecutionResultCallback({
                                    toolCallId: params.toolCall.toolCallId,
                                    toolName,
                                    output: null,
                                    isError: false,
                                    status: 'approval-responded',
                                    threadId: requestThreadId,
                                    providerId,
                                    approvalDecision,
                                });
                            }
                            console.log(`[ACP] Permission approved for ${sessionKey}:`, toolName, allowOption.kind);
                            return {
                                outcome: {
                                    outcome: 'selected',
                                    optionId: allowOption.optionId,
                                },
                            };
                        }

                        if (!approval.approved && rejectOption) {
                            if (this.toolExecutionResultCallback) {
                                this.toolExecutionResultCallback({
                                    toolCallId: params.toolCall.toolCallId,
                                    toolName,
                                    output: approval.denyReason || approval.reason,
                                    isError: true,
                                    status: 'permission-denied',
                                    threadId: requestThreadId,
                                    providerId,
                                    approvalDecision,
                                });
                            }
                            console.log(`[ACP] Permission denied for ${sessionKey}:`, toolName, approval.reason);
                            return {
                                outcome: {
                                    outcome: 'selected',
                                    optionId: rejectOption.optionId,
                                },
                            };
                        }

                        // Fallback when provider does not expose matching allow/reject options.
                        // Prefer a safe cancelled outcome over selecting an unintended option.
                        console.warn(`[ACP] No matching permission option found for ${sessionKey}:`, toolName, {
                            approved: approval.approved,
                            options: params.options.map(o => o.kind),
                        });
                        if (this.toolExecutionResultCallback) {
                            this.toolExecutionResultCallback({
                                toolCallId: params.toolCall.toolCallId,
                                toolName,
                                output: approval.approved ? 'missing-allow-option' : approval.reason,
                                isError: true,
                                status: 'permission-denied',
                                threadId: requestThreadId,
                                providerId,
                                approvalDecision,
                            });
                        }
                        return {
                            outcome: {
                                outcome: 'cancelled',
                            },
                        };
                    });
                    console.log(`[ACP] Set up permission request handler for ${sessionKey}`);
                }

                return true;
            } else {
                console.log(`[ACP] Could not set up session update handler - client not available yet for ${sessionKey}`);
                return false;
            }
        } catch (error) {
            console.error(`[ACP] Error setting up session update handler:`, error);
            return false;
        }
    }

    /**
     * Get an existing session or create a new one for a thread
     * If the cwd or apiProviderEnv has changed, recreate the session
     */
    async getOrCreateSession(threadId: string, providerId: string, config: ACPSessionConfig): Promise<ACPProviderInstance> {
        const sessionKey = this.getSessionKey(threadId, providerId);
        const existingSession = this.sessions.get(sessionKey);

        if (existingSession) {
            // Check if cwd has changed - if so, we need to recreate the session
            const cwdChanged = existingSession.config.cwd !== config.cwd;
            // Check if apiProviderEnv has changed (e.g., user selected a different API provider)
            const oldEnv = existingSession.config.apiProviderEnv;
            const newEnv = config.apiProviderEnv;
            const envChanged = JSON.stringify(oldEnv || {}) !== JSON.stringify(newEnv || {});

            if (cwdChanged || envChanged) {
                if (cwdChanged) {
                    console.log(`[ACP] CWD changed from ${existingSession.config.cwd} to ${config.cwd}, recreating session`);
                }
                if (envChanged) {
                    console.log(`[ACP] API provider env changed, recreating session`);
                    console.log(`[ACP] Old env: ${JSON.stringify(oldEnv || {})}`);
                    console.log(`[ACP] New env: ${JSON.stringify(newEnv || {})}`);
                }
                // Clean up existing session
                try {
                    existingSession.provider.cleanup();
                } catch (error) {
                    console.error(`[ACP] Error cleaning up old session:`, error);
                }
                this.sessions.delete(sessionKey);
                // Remove any command update listeners
                this.commandUpdateListeners.delete(sessionKey);
            } else {
                console.log(`[ACP] Reusing existing session for thread ${threadId}, provider ${providerId}`);
                return existingSession.provider;
            }
        }

        console.log(`[ACP] Creating new session for thread ${threadId}, provider ${providerId}`);
        console.log(`[ACP] Command: ${config.command}, Args: ${JSON.stringify(config.args)}`);
        console.log(`[ACP] CWD: ${config.cwd}`);
        console.log(`[ACP] MCP Servers: ${config.mcpServers.length}`);
        console.log(`[ACP] Auth Method ID: ${config.authMethodId || 'none'}`);
        console.log(`[ACP] API Provider Env: ${config.apiProviderEnv ? 'configured' : 'none'}`);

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

        // Build the launch environment (Lody-style, centralised in acp-launch):
        // PATH augmentation so npx/node/agent bins resolve under a stripped GUI
        // Electron env, an isolated npm cache for npx cold starts, the external
        // API-provider env, and a scrub of conflicting inherited auth keys.
        // Applies to EVERY session (not just ones with a linked API provider),
        // which is what makes an un-installed agent (npx fallback) actually launch.
        const env = buildAcpEnv(config.command, config.apiProviderEnv);
        (providerOptions as unknown as Record<string, unknown>).env = env;
        console.log(`[ACP] Launch env overrides: ${Object.keys(env).join(', ')}`);

        const provider = createACPProvider(providerOptions);

        const session: ACPSession = {
            provider,
            threadId,
            providerId,
            createdAt: new Date(),
            config,
            availableCommands: [],
            handlerSetUp: false,
        };

        this.sessions.set(sessionKey, session);

        // Store linkedProviderId -> targetModelId mapping for Codex ACP Responses API proxy
        if (config.linkedProviderId && config.targetModelId) {
            this.linkedProviderModelMap.set(config.linkedProviderId, config.targetModelId);
            console.log(`[ACP] Stored model mapping: ${config.linkedProviderId} -> ${config.targetModelId}`);
        }

        // Note: setupSessionUpdateHandler() must be called AFTER initSession() is called
        // from server.ts, as the internal client is only available after connection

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
            // Also remove command update listeners
            this.commandUpdateListeners.delete(sessionKey);
        }
    }

    /**
     * Clean up all sessions for a thread EXCEPT the specified provider
     * Called when switching providers within the same thread to free resources
     */
    async cleanupOtherProvidersForThread(threadId: string, keepProviderId: string): Promise<void> {
        const keysToDelete: string[] = [];

        for (const [key, session] of this.sessions.entries()) {
            if (session.threadId === threadId && session.providerId !== keepProviderId) {
                console.log(`[ACP] Cleaning up unused session for thread ${threadId}, provider ${session.providerId} (keeping ${keepProviderId})`);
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
            this.commandUpdateListeners.delete(key);
        }

        if (keysToDelete.length > 0) {
            console.log(`[ACP] Cleaned up ${keysToDelete.length} unused session(s) for thread ${threadId}`);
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

    /**
     * Get available commands for a session
     */
    getAvailableCommands(threadId: string, providerId: string): ACPAvailableCommand[] {
        const sessionKey = this.getSessionKey(threadId, providerId);
        const session = this.sessions.get(sessionKey);
        return session?.availableCommands || [];
    }

    /**
     * Subscribe to command updates for a session
     * Returns an unsubscribe function
     */
    subscribeToCommandUpdates(threadId: string, providerId: string, callback: (commands: ACPAvailableCommand[]) => void): () => void {
        const sessionKey = this.getSessionKey(threadId, providerId);

        if (!this.commandUpdateListeners.has(sessionKey)) {
            this.commandUpdateListeners.set(sessionKey, new Set());
        }

        const listeners = this.commandUpdateListeners.get(sessionKey)!;
        listeners.add(callback);

        // Return unsubscribe function
        return () => {
            listeners.delete(callback);
            if (listeners.size === 0) {
                this.commandUpdateListeners.delete(sessionKey);
            }
        };
    }

    /**
     * Get session for accessing provider instance
     */
    getSession(threadId: string, providerId: string): ACPSession | undefined {
        const sessionKey = this.getSessionKey(threadId, providerId);
        return this.sessions.get(sessionKey);
    }

    /**
     * Get the target model ID for a linked provider (used by Codex ACP Responses API proxy)
     * Returns the model selected by the user in the chat UI
     */
    getTargetModelForLinkedProvider(linkedProviderId: string): string | undefined {
        return this.linkedProviderModelMap.get(linkedProviderId);
    }

    /**
     * Get the parent Task tool-call id for an ACP subagent tool call, if known.
     * Populated from `_meta.claudeCode.parentToolUseId` on subagent notifications
     * (see {@link acpToolParents}). Used by the stream layer to nest subagent tool
     * calls under their Task card.
     */
    getAcpToolParent(toolCallId: string): string | undefined {
        return this.acpToolParents.get(toolCallId);
    }
}

// Export singleton instance
export const acpSessionManager = new ACPSessionManager();
