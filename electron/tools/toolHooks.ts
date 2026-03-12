/**
 * Tool Hooks Wrapper
 *
 * Wraps AI SDK tools to trigger plugin hooks before and after execution.
 * Uses AsyncLocalStorage to maintain context across async operations,
 * ensuring each request has its own isolated context even with concurrent requests.
 */

import { AsyncLocalStorage } from 'node:async_hooks';
import { pluginHooks, triggerWithCancel, type ToolOnErrorOutput } from '../plugins/hooks';
import { isToolPermissionDeniedError } from './toolErrors';
import { cleanToolResult } from './toolResultCleaner';

export interface ToolExecutionContext {
    threadId: string;
    messageId: string;
    sessionId?: string;
    source?: string;
}

// Use AsyncLocalStorage to maintain context across async operations
// This ensures each request has its own isolated context
const asyncLocalStorage = new AsyncLocalStorage<ToolExecutionContext>();

// Context manager for tool hooks - now uses AsyncLocalStorage for isolation
class ToolHooksContextManager {
    /**
     * Run a callback with the given context.
     * All async operations within the callback will have access to this context.
     */
    runWithContext<T>(ctx: ToolExecutionContext, callback: () => T): T {
        return asyncLocalStorage.run(ctx, callback);
    }

    /**
     * Set context for the current async execution flow.
     * Note: For proper isolation, prefer using runWithContext() instead.
     * This method is kept for backward compatibility but uses enterWith()
     * which sets context for the current async resource and its descendants.
     */
    setContext(ctx: ToolExecutionContext): void {
        asyncLocalStorage.enterWith(ctx);
    }

    getContext(): ToolExecutionContext | null {
        return asyncLocalStorage.getStore() ?? null;
    }

    clearContext(): void {
        // enterWith undefined effectively clears the context for current flow
        asyncLocalStorage.enterWith(undefined as unknown as ToolExecutionContext);
    }
}

export const toolHooksContext = new ToolHooksContextManager();

/**
 * Wrap a single tool's execute function with hook triggers
 *
 * AI SDK tool execute signature: (input: TInput, options: { toolCallId: string, ... }) => TOutput
 * We need to preserve the options parameter for proper tool call tracking.
 */
function wrapToolExecute(toolName: string, originalExecute: (...args: unknown[]) => unknown): (...args: unknown[]) => unknown {
    return (...args: unknown[]): unknown => {
        const context = toolHooksContext.getContext();

        // If no context, just execute without hooks (preserving all original args)
        if (!context) {
            return originalExecute(...args);
        }

        const startTime = performance.now();
        // args[0] is the tool input, args[1] is the options (contains toolCallId, etc.)
        const toolInput = args[0];
        const toolOptions = args[1];

        // Capture context at the time of tool invocation to ensure correct thread association
        const capturedContext = { ...context };

        // Return a promise that handles the hooks
        const executeWithHooks = async (): Promise<unknown> => {
            // Trigger tool.willExecute hook
            const { cancelled, output: willExecuteOutput } = await triggerWithCancel('tool.willExecute', {
                tool: toolName,
                args: toolInput as Record<string, unknown>,
                context: capturedContext,
            });

            // Check if hook wants to cancel execution
            if (cancelled) {
                throw new Error(`Tool execution cancelled by plugin hook: ${toolName}`);
            }

            // Use modified args if provided by hook
            const effectiveInput = willExecuteOutput?.args ?? toolInput;

            try {
                // Execute the tool with both input and options (preserving toolCallId, etc.)
                const result = await originalExecute(effectiveInput, toolOptions);
                const duration = performance.now() - startTime;

                // Trigger tool.didExecute hook
                const didExecuteOutput = { result };
                await pluginHooks.trigger(
                    'tool.didExecute',
                    {
                        tool: toolName,
                        args: effectiveInput as Record<string, unknown>,
                        result,
                        duration,
                        context: capturedContext,
                    },
                    didExecuteOutput
                );

                // RTK-style post-processing: shrink tool output before it re-enters model context.
                return cleanToolResult(toolName, didExecuteOutput.result ?? result, effectiveInput as Record<string, unknown> | undefined);
            } catch (error) {
                const duration = performance.now() - startTime;

                if (isToolPermissionDeniedError(error)) {
                    throw error;
                }

                // Trigger tool.onError hook
                const onErrorOutput: ToolOnErrorOutput = { rethrow: true };
                await pluginHooks.trigger(
                    'tool.onError',
                    {
                        tool: toolName,
                        args: effectiveInput as Record<string, unknown>,
                        error: error instanceof Error ? error : new Error(String(error)),
                        duration,
                        context: capturedContext,
                    },
                    onErrorOutput
                );

                // Check if hook wants to suppress the error
                if (onErrorOutput.rethrow === false && onErrorOutput.result !== undefined) {
                    return onErrorOutput.result;
                }

                throw error;
            }
        };

        return executeWithHooks();
    };
}

/**
 * Wrap all tools in a tool set with hook triggers.
 * Call this once when tools are initialized, not per-request.
 * Use toolHooksContext.setContext() to set the context per-request.
 */
export function wrapToolsWithHooks<T extends Record<string, unknown>>(tools: T): T {
    const wrappedTools = {} as T;

    for (const [name, tool] of Object.entries(tools)) {
        const toolObj = tool as Record<string, unknown>;
        if (tool && typeof tool === 'object' && 'execute' in toolObj && typeof toolObj.execute === 'function') {
            wrappedTools[name as keyof T] = {
                ...tool,
                execute: wrapToolExecute(name, toolObj.execute.bind(tool) as (...args: unknown[]) => unknown),
            } as T[keyof T];
        } else {
            wrappedTools[name as keyof T] = tool as T[keyof T];
        }
    }

    return wrappedTools;
}
