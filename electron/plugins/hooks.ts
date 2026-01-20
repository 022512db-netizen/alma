import type { UIMessage } from 'ai';
import type { Disposable } from './types';

// ============================================================================
// Hook Input/Output Types
// ============================================================================

export interface ChatMessageWillSendInput {
    threadId: string;
    /** The text content of the user's message */
    content: string;
    model: string;
    providerId: string;
}

export interface ChatMessageWillSendOutput {
    /** Modified content (if undefined, original content is used) */
    content?: string;
    cancel?: boolean;
}

export interface ChatMessageDidReceiveInput {
    threadId: string;
    message: UIMessage;
    model: string;
    providerId: string;
    response: {
        content: string;
        usage?: {
            promptTokens: number;
            completionTokens: number;
            totalTokens: number;
            cachedInputTokens?: number;
            cacheWriteInputTokens?: number;
        };
    };
    /** Pricing info for the model (costs per million tokens in USD) */
    pricing?: {
        input?: number;
        output?: number;
        cacheRead?: number;
        cacheWrite?: number;
    };
}

export interface ChatMessageDidReceiveOutput {
    response?: ChatMessageDidReceiveInput['response'];
}

export interface ChatSystemTransformInput {
    threadId: string;
    systemPrompt: string;
    model: string;
}

export interface ChatSystemTransformOutput {
    systemPrompt?: string;
}

export interface ChatParamsTransformInput {
    model: string;
    params: {
        temperature?: number;
        maxTokens?: number;
        topP?: number;
        topK?: number;
    };
}

export interface ChatParamsTransformOutput {
    params?: ChatParamsTransformInput['params'];
}

export interface ToolWillExecuteInput {
    tool: string;
    args: Record<string, unknown>;
    context: {
        threadId: string;
        messageId: string;
        sessionId?: string;
    };
}

export interface ToolWillExecuteOutput {
    args?: Record<string, unknown>;
    cancel?: boolean;
}

export interface ToolDidExecuteInput {
    tool: string;
    args: Record<string, unknown>;
    result: unknown;
    duration: number;
    context: {
        threadId: string;
        messageId: string;
        sessionId?: string;
    };
}

export interface ToolDidExecuteOutput {
    result?: unknown;
}

export interface ToolOnErrorInput {
    tool: string;
    args: Record<string, unknown>;
    error: Error;
    duration: number;
    context: {
        threadId: string;
        messageId: string;
        sessionId?: string;
    };
}

export interface ToolOnErrorOutput {
    result?: unknown;
    rethrow?: boolean;
}

export interface PermissionRequestInput {
    permission: string;
    pluginId: string;
    context?: {
        description?: string;
        resource?: string;
    };
}

export interface PermissionRequestOutput {
    decision?: 'allow' | 'deny' | 'ask';
}

export interface ArtifactWillRenderInput {
    artifact: {
        id: string;
        content: string;
        mimeType: string;
        title?: string;
    };
}

export interface ArtifactWillRenderOutput {
    artifact?: ArtifactWillRenderInput['artifact'];
    renderer?: string;
}

export interface ThemeWillChangeInput {
    from: string;
    to: string;
}

export interface ThemeWillChangeOutput {
    theme?: string;
}

export interface AppReadyInput {
    version: string;
}

export interface AppWillQuitInput {
    // empty
}

export interface AppWillQuitOutput {
    cancel?: boolean;
}

export interface ThreadCreatedInput {
    threadId: string;
    title: string;
    model?: string;
}

export interface ThreadDeletedInput {
    threadId: string;
}

export interface ThreadActivatedInput {
    threadId: string;
    title?: string;
    model?: string;
    providerId?: string;
    usage?: {
        promptTokens: number;
        completionTokens: number;
        totalTokens: number;
        cachedInputTokens?: number;
        cacheWriteInputTokens?: number;
    };
    /** Pricing info for the model (costs per million tokens in USD) */
    pricing?: {
        input?: number;
        output?: number;
        cacheRead?: number;
        cacheWrite?: number;
    };
}

export interface ProviderAuthenticateInput {
    providerId: string;
    method: 'api-key' | 'oauth';
}

export interface ProviderAuthenticateOutput {
    credentials?: {
        apiKey?: string;
        accessToken?: string;
        refreshToken?: string;
    };
}

export interface ProviderModelsTransformInput {
    providerId: string;
    models: Array<{
        id: string;
        name: string;
    }>;
}

export interface ProviderModelsTransformOutput {
    models?: ProviderModelsTransformInput['models'];
}

// ============================================================================
// Hook Definitions
// ============================================================================

export interface HookDefinitions {
    // Chat lifecycle hooks
    'chat.message.willSend': {
        input: ChatMessageWillSendInput;
        output: ChatMessageWillSendOutput;
    };
    'chat.message.didReceive': {
        input: ChatMessageDidReceiveInput;
        output: ChatMessageDidReceiveOutput;
    };
    'chat.system.transform': {
        input: ChatSystemTransformInput;
        output: ChatSystemTransformOutput;
    };
    'chat.params.transform': {
        input: ChatParamsTransformInput;
        output: ChatParamsTransformOutput;
    };

    // Tool lifecycle hooks
    'tool.willExecute': {
        input: ToolWillExecuteInput;
        output: ToolWillExecuteOutput;
    };
    'tool.didExecute': {
        input: ToolDidExecuteInput;
        output: ToolDidExecuteOutput;
    };
    'tool.onError': {
        input: ToolOnErrorInput;
        output: ToolOnErrorOutput;
    };

    // Permission hooks
    'permission.request': {
        input: PermissionRequestInput;
        output: PermissionRequestOutput;
    };

    // UI hooks
    'artifact.willRender': {
        input: ArtifactWillRenderInput;
        output: ArtifactWillRenderOutput;
    };
    'theme.willChange': {
        input: ThemeWillChangeInput;
        output: ThemeWillChangeOutput;
    };

    // Lifecycle hooks
    'app.ready': {
        input: AppReadyInput;
        output: void;
    };
    'app.willQuit': {
        input: AppWillQuitInput;
        output: AppWillQuitOutput;
    };
    'thread.created': {
        input: ThreadCreatedInput;
        output: void;
    };
    'thread.deleted': {
        input: ThreadDeletedInput;
        output: void;
    };
    'thread.activated': {
        input: ThreadActivatedInput;
        output: void;
    };

    // Provider hooks
    'provider.authenticate': {
        input: ProviderAuthenticateInput;
        output: ProviderAuthenticateOutput;
    };
    'provider.models.transform': {
        input: ProviderModelsTransformInput;
        output: ProviderModelsTransformOutput;
    };
}

export type HookName = keyof HookDefinitions;

export type HookHandler<T extends HookName> = (
    input: HookDefinitions[T]['input'],
    output: HookDefinitions[T]['output'] extends void ? undefined : HookDefinitions[T]['output']
) => Promise<void> | void;

export interface HookRegistration<T extends HookName = HookName> {
    pluginId: string;
    hookName: T;
    handler: HookHandler<T>;
    priority: number;
}

// ============================================================================
// Plugin Hooks Registry
// ============================================================================

class PluginHooksRegistry {
    private hooks: Map<HookName, HookRegistration[]> = new Map();

    /**
     * Register a hook handler
     */
    register<T extends HookName>(pluginId: string, hookName: T, handler: HookHandler<T>, options?: { priority?: number }): Disposable {
        const registration: HookRegistration<T> = {
            pluginId,
            hookName,
            handler,
            priority: options?.priority ?? 0,
        };

        if (!this.hooks.has(hookName)) {
            this.hooks.set(hookName, []);
        }

        const hooks = this.hooks.get(hookName)!;
        hooks.push(registration as unknown as HookRegistration);
        // Sort by priority (higher first)
        hooks.sort((a, b) => b.priority - a.priority);

        console.log(`[Plugins] Registered hook: ${hookName} for plugin ${pluginId}`);

        return {
            dispose: () => {
                const idx = hooks.indexOf(registration as unknown as HookRegistration);
                if (idx !== -1) {
                    hooks.splice(idx, 1);
                    console.log(`[Plugins] Unregistered hook: ${hookName} for plugin ${pluginId}`);
                }
            },
        };
    }

    /**
     * Unregister all hooks for a plugin
     */
    unregisterPlugin(pluginId: string): void {
        for (const [hookName, registrations] of this.hooks.entries()) {
            const filtered = registrations.filter(r => r.pluginId !== pluginId);
            if (filtered.length !== registrations.length) {
                this.hooks.set(hookName, filtered);
                console.log(`[Plugins] Unregistered ${registrations.length - filtered.length} hooks for ${hookName}`);
            }
        }
    }

    /**
     * Trigger a hook with input/output
     */
    async trigger<T extends HookName>(
        hookName: T,
        input: HookDefinitions[T]['input'],
        output?: HookDefinitions[T]['output']
    ): Promise<HookDefinitions[T]['output']> {
        const registrations = this.hooks.get(hookName) || [];

        if (registrations.length === 0) {
            return output as HookDefinitions[T]['output'];
        }

        console.log(`[Plugins] Triggering hook: ${hookName} with ${registrations.length} handlers`);

        // Run handlers sequentially
        for (const registration of registrations) {
            try {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                await registration.handler(input, output as any);
            } catch (error) {
                console.error(`[Plugins] Error in hook handler for ${hookName} (plugin: ${registration.pluginId}):`, error);
            }
        }

        return output as HookDefinitions[T]['output'];
    }

    /**
     * Get all registered hooks for a hook name
     */
    getHooks(hookName: HookName): HookRegistration[] {
        return this.hooks.get(hookName) || [];
    }

    /**
     * Get all registered hooks for a plugin
     */
    getPluginHooks(pluginId: string): HookRegistration[] {
        const result: HookRegistration[] = [];
        for (const registrations of this.hooks.values()) {
            result.push(...registrations.filter(r => r.pluginId === pluginId));
        }
        return result;
    }

    /**
     * Clear all hooks
     */
    clear(): void {
        this.hooks.clear();
        console.log('[Plugins] Cleared all hooks');
    }
}

// Singleton instance
export const pluginHooks = new PluginHooksRegistry();

// ============================================================================
// Helper functions for hook triggering
// ============================================================================

/**
 * Helper to trigger a hook and check for cancellation
 */
export async function triggerWithCancel<T extends HookName>(
    hookName: T,
    input: HookDefinitions[T]['input']
): Promise<{ cancelled: boolean; output: HookDefinitions[T]['output'] }> {
    const output = {} as HookDefinitions[T]['output'];
    await pluginHooks.trigger(hookName, input, output);

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const cancelled = (output as any)?.cancel === true;
    return { cancelled, output };
}

/**
 * Helper to trigger a transform hook
 */
export async function triggerTransform<T extends HookName>(
    hookName: T,
    input: HookDefinitions[T]['input'],
    initialOutput: HookDefinitions[T]['output']
): Promise<HookDefinitions[T]['output']> {
    return pluginHooks.trigger(hookName, input, initialOutput);
}
