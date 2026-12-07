import type { LanguageModel } from 'ai';

/**
 * Global model registry for sharing AI model instances with tools.
 * The server populates this before starting a stream, and the agent executor can use it.
 */

export type ModelContext = {
    /** Unset while resolveModel has not run (go-bridge(turnaimodel): Go built the turn's model). */
    model?: LanguageModel;
    /** Builds the turn's model once, for a context registered without it. */
    resolveModel?: () => Promise<LanguageModel>;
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
 * Clears this context only while it is still the one set (G31: a Go-entered
 * turn's tool shell lets go of its own, never a later turn's).
 */
export function releaseModelContext(context: ModelContext): void {
    if (context.threadId && threadModelContexts.get(context.threadId) === context) {
        threadModelContexts.delete(context.threadId);
    }
    if (currentModelContext === context) {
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

/**
 * The current model, built first when the server registered the context
 * without it (go-bridge(turnaimodel): a Go-driven turn's prepare left the
 * model to Go, so Node builds its own only for a subagent that needs it).
 */
export async function resolveCurrentModel(threadId?: string): Promise<LanguageModel | null> {
    const context = getCurrentModelContext(threadId);
    if (!context) return null;
    if (!context.model && context.resolveModel) context.model = await context.resolveModel();
    return context.model || null;
}
