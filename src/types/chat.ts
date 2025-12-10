import { FileUIPart, TextUIPart, UIMessage } from 'ai';
import { ChatMessageMetadata, ReasoningEffort } from 'electron/database-schema';

export interface GenerationCompletedData {
    threadId: string;
    model: string;
    providerId: string;
    usage?: {
        inputTokens?: number;
        outputTokens?: number;
        totalTokens?: number;
        reasoningTokens?: number;
        cachedInputTokens?: number;
    };
    toolCallsCount: number;
    durationMs: number;
    fromQuickChat?: boolean;
}

export type ToolAnalysisStage = 'analyzing' | 'selecting' | 'ready';

export interface ToolAnalysisProgress {
    stage: ToolAnalysisStage;
    message: string;
    selectedTools?: string[];
}

export type MemoryRetrievalStage = 'retrieving' | 'ready';

export interface RetrievedMemory {
    id: string;
    content: string;
}

export interface MemoryRetrievalProgress {
    stage: MemoryRetrievalStage;
    message: string;
    retrievedMemories?: RetrievedMemory[];
}

export interface MemoryRetrievalProgressData {
    threadId: string;
    stage: MemoryRetrievalStage;
    message: string;
    retrievedMemories?: RetrievedMemory[];
}

export interface BroadcastMessage {
    type:
        | 'thread_created'
        | 'thread_updated'
        | 'thread_deleted'
        | 'thread_generating'
        | 'thread_focus'
        | 'title_generating'
        | 'title_generated'
        | 'message_added'
        | 'message_updated'
        | 'message_streaming'
        | 'message_deleted'
        | 'generation_error'
        | 'generation_completed'
        | 'tool_analysis_progress'
        | 'memory_retrieval_progress';

    data:
        | ChatThread
        | ChatMessage
        | { id: string; threadId?: string }
        | { threadId: string; error: string }
        | GenerationCompletedData
        | ToolAnalysisProgressData
        | MemoryRetrievalProgressData
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        | any;
    timestamp: string;
}

export interface ToolAnalysisProgressData {
    threadId: string;
    stage: ToolAnalysisStage;
    message: string;
    selectedTools?: string[];
}

export interface ChatMessage {
    id: string;
    threadId: string;
    message: UIMessage;
    timestamp: string;
    metadata: ChatMessageMetadata;
    createdAt: string;
    updatedAt: string;
}

export interface ChatThread {
    id: string;
    title: string;
    model?: string;
    promptAppId?: string | null;
    isGenerating: boolean;
    isFavorited?: boolean;
    isIncognito?: boolean;
    reasoningEffort?: ReasoningEffort;
    createdAt: string;
    updatedAt: string;
}

export interface ChatThreadWithMessages extends ChatThread {
    messages: ChatMessage[];
}

export interface ThreadSearchResult extends ChatThread {
    matchCount: number;
    messages: ChatMessage[];
}

// Re-export UI types from ai package for convenience
export type { FileUIPart, TextUIPart, UIMessage };
