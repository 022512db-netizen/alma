import type { LanguageModel } from 'ai';

/**
 * Global model registry for sharing AI model instances with tools.
 * The server populates this before starting a stream, and the agent executor can use it.
 */

type ModelContext = {
    model: LanguageModel;
    providerId: string;
    modelId: string;
    threadId?: string;
};

// Current model context for the active generation
let currentModelContext: ModelContext | null = null;

// Per-thread model contexts for concurrent generations
const threadModelContexts = new Map<string, ModelContext>();

/**
 * Set the current model context (called by server before starting a stream)
 */
export function setCurrentModelContext(context: ModelContext): void {
    currentModelContext = context;
    if (context.threadId) {
        threadModelContexts.set(context.threadId, context);
    }
}

/**
 * Clear the current model context (called by server after stream ends)
 */
export function clearCurrentModelContext(threadId?: string): void {
    if (threadId) {
        threadModelContexts.delete(threadId);
    }
    if (currentModelContext?.threadId === threadId || !threadId) {
        currentModelContext = null;
    }
}

/**
 * Get the current model context
 */
export function getCurrentModelContext(threadId?: string): ModelContext | null {
    if (threadId) {
        return threadModelContexts.get(threadId) || currentModelContext;
    }
    return currentModelContext;
}

/**
 * Get the current model (for use by agent executor)
 */
export function getCurrentModel(threadId?: string): LanguageModel | null {
    const context = getCurrentModelContext(threadId);
    return context?.model || null;
}
