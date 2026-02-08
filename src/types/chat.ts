import { FileUIPart, TextUIPart, UIMessage, ToolUIPart, DynamicToolUIPart } from 'ai';
import { ChatMessageMetadata, ReasoningEffort } from 'electron/database-schema';

// Permission request types for tool calls that require user approval
// 'approved_all' indicates the user clicked "Accept All" to approve all pending and future requests
export type PermissionDecision = 'approved' | 'approved_all' | 'denied' | 'pending';

// The decision types that can be submitted by the user (excludes 'pending')
// 'approved_all' approves all pending permission requests in the current thread
export type PermissionDecisionAction = 'approved' | 'approved_all' | 'denied';

export interface ToolPermissionRequest {
    /** Unique identifier for the permission request */
    id: string;
    /** The name of the tool requesting permission */
    toolName: string;
    /** The tool call ID from the AI SDK */
    toolCallId: string;
    /** The thread ID where this request originated */
    threadId: string;
    /** The message ID where this tool call is located */
    messageId: string;
    /** Human-readable title describing what permission is being requested */
    title: string;
    /** Detailed description of why this permission is needed */
    description: string;
    /** The input parameters for the tool */
    input: unknown;
    /** The user's decision on this permission request */
    decision: PermissionDecision;
    /** Reason provided by user when denying the request */
    denialReason?: string;
    /** Timestamp when the decision was made */
    decidedAt?: string;
    /** Timestamp when the request was created */
    createdAt: string;
}

// Extended tool part interface that includes permission request
export interface ToolUIPartWithPermission extends Omit<ToolUIPart, 'state'> {
    state: ToolUIPart['state'] | 'permission-requested';
    /** Permission request information, present when the tool requires user approval */
    permissionRequest?: ToolPermissionRequest;
    /** Execution timing metadata (injected by server) */
    executionStartedAt?: number;
    executionDurationMs?: number;
}

// Extended dynamic tool part interface with permission request
export interface DynamicToolUIPartWithPermission extends Omit<DynamicToolUIPart, 'state'> {
    state: DynamicToolUIPart['state'] | 'permission-requested';
    /** Permission request information, present when the tool requires user approval */
    permissionRequest?: ToolPermissionRequest;
    /** Execution timing metadata (injected by server) */
    executionStartedAt?: number;
    executionDurationMs?: number;
}

export interface GenerationCompletedData {
    threadId: string;
    model: string;
    providerId: string;
    usage?: {
        inputTokens?: number;
        outputTokens?: number;
        totalTokens?: number;
        reasoningTokens?: number;
        cachedInputTokens?: number; // Cache read tokens
        cacheWriteInputTokens?: number; // Cache write tokens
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

export type SkillAnalysisStage = 'analyzing' | 'selecting' | 'ready';

export interface SkillAnalysisProgress {
    stage: SkillAnalysisStage;
    message: string;
    selectedSkills?: string[];
}

export interface SkillAnalysisProgressData {
    threadId: string;
    stage: SkillAnalysisStage;
    message: string;
    selectedSkills?: string[];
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
        | 'message_delta'
        | 'message_sync'
        | 'message_deleted'
        | 'message_rollback'
        | 'generation_error'
        | 'generation_completed'
        | 'tool_analysis_progress'
        | 'skill_analysis_progress'
        | 'memory_retrieval_progress'
        | 'permission_request'
        | 'permission_decision'
        | 'context_compaction_started'
        | 'context_compacted'
        | 'context_usage_update'
        | 'todo_update'
        | 'subagent_message_added'
        | 'subagent_message_delta'
        | 'subagent_message_completed'
        | 'workspace_created'
        | 'workspace_updated'
        | 'workspace_deleted';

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

export interface ContextUsageData {
    threadId: string;
    usagePercent: number;
    totalTokens: number;
    contextWindow: number;
}

export interface ChatMessage {
    id: string;
    threadId: string;
    message: UIMessage;
    timestamp: string;
    metadata: ChatMessageMetadata;
    createdAt: string;
    updatedAt: string;
    parentToolCallId?: string | null; // For subagent messages, links to parent tool-Task part
}

// File change from Write or Edit tool call
export type ThreadFileChangeType = 'write' | 'edit';

export interface ThreadFileWriteChange {
    type: 'write';
    filePath: string;
    content: string;
    bytesWritten: number;
    toolCallId: string;
    messageId: string;
    timestamp: string;
}

export interface ThreadFileEditChange {
    type: 'edit';
    filePath: string;
    oldString: string;
    newString: string;
    replaceAll: boolean;
    toolCallId: string;
    messageId: string;
    timestamp: string;
}

export type ThreadFileChange = ThreadFileWriteChange | ThreadFileEditChange;

// Legacy type for backwards compatibility
export type ThreadFileWrite = ThreadFileWriteChange;

// GTD status types for advanced sidebar mode
export type GTDStatus = 'inbox' | 'todo' | 'in_progress' | 'done' | 'archived';

// Thread metadata stored in JSON column
export interface ChatThreadMetadata {
    showHiddenFiles?: boolean;
    // GTD fields for advanced sidebar mode
    gtdStatus?: GTDStatus;
    labelIds?: string[]; // Array of label IDs assigned to this thread
}

export interface ChatThread {
    id: string;
    title: string;
    model?: string;
    tools?: string[] | '__auto__'; // Tool selection: array of tool keys or '__auto__'
    toolsCompactView?: boolean; // Tool selector compact view preference
    promptAppId?: string | null;
    workspaceId?: string | null;
    artifactWorkspaceId?: string | null;
    isGenerating: boolean;
    isFavorited?: boolean;
    isIncognito?: boolean;
    enableArtifacts?: boolean;
    reasoningEffort?: ReasoningEffort;
    skillIds?: string[] | '__auto_skill__';
    metadata?: ChatThreadMetadata;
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

// WebSearch result types
export interface WebSearchResultItem {
    citationIndex?: number;
    title: string;
    url: string;
    snippet?: string;
    markdown?: string;
    summary?: string;
    fetchedAt?: string;
    truncated?: boolean;
    wordCount?: number;
    error?: string;
}

export interface WebSearchResult {
    query: string;
    results: WebSearchResultItem[];
}

// Queued message for messages submitted while generation is in progress
export interface QueuedMessage {
    id: string;
    content: string;
    attachedFiles: Array<{
        file: File;
        dataUrl?: string;
        mediaType?: string;
        filePath?: string;
    }>;
    timestamp: string;
}

// Re-export UI types from ai package for convenience
export type { FileUIPart, TextUIPart, UIMessage, ToolUIPart, DynamicToolUIPart };
