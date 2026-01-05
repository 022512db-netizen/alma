/**
 * Tool Hooks Wrapper
 *
 * Wraps AI SDK tools to trigger plugin hooks before and after execution.
 * Uses a context manager pattern since messageId is generated after tools are configured.
 */

import { pluginHooks, triggerWithCancel, type ToolOnErrorOutput } from '../plugins/hooks';

export interface ToolExecutionContext {
    threadId: string;
    messageId: string;
    sessionId?: string;
}

// Context manager for tool hooks
class ToolHooksContextManager {
    private context: ToolExecutionContext | null = null;

    setContext(ctx: ToolExecutionContext): void {
        this.context = ctx;
    }

    getContext(): ToolExecutionContext | null {
        return this.context;
    }

    clearContext(): void {
        this.context = null;
    }
}

export const toolHooksContext = new ToolHooksContextManager();

/**
 * Wrap a single tool's execute function with hook triggers
 *
 * AI SDK tool execute signature: (input: TInput, options: { toolCallId: string, ... }) => TOutput
 * We need to preserve the options parameter for proper tool call tracking.
 */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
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

        // Return a promise that handles the hooks
        const executeWithHooks = async (): Promise<unknown> => {
            // Trigger tool.willExecute hook
            const { cancelled, output: willExecuteOutput } = await triggerWithCancel('tool.willExecute', {
                tool: toolName,
                args: toolInput as Record<string, unknown>,
                context,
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
                        context,
                    },
                    didExecuteOutput
                );

                // Return potentially modified result
                return didExecuteOutput.result ?? result;
            } catch (error) {
                const duration = performance.now() - startTime;

                // Trigger tool.onError hook
                const onErrorOutput: ToolOnErrorOutput = { rethrow: true };
                await pluginHooks.trigger(
                    'tool.onError',
                    {
                        tool: toolName,
                        args: effectiveInput as Record<string, unknown>,
                        error: error instanceof Error ? error : new Error(String(error)),
                        duration,
                        context,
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
