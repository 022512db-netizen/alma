import { v4 as uuidv4 } from 'uuid';
import { toolHooksContext } from './toolHooks';

// 'approved_all' indicates the user clicked "Accept All" to approve all pending and future requests
export type PermissionDecision = 'approved' | 'approved_all' | 'denied' | 'pending';

export interface ToolPermissionRequest {
    id: string;
    toolName: string;
    toolCallId: string;
    threadId: string;
    messageId: string;
    title: string;
    description: string;
    input: unknown;
    decision: PermissionDecision;
    denialReason?: string;
    decidedAt?: string;
    createdAt: string;
}

type PermissionRequestCallback = (request: ToolPermissionRequest) => void;
type PermissionDecisionCallback = (request: ToolPermissionRequest) => void;

export interface PermissionResult {
    approved: boolean;
    denialReason?: string;
}

/**
 * Context for the current tool execution.
 * This is set by the server before starting a generation.
 */
export interface ToolExecutionContext {
    threadId: string;
    messageId: string;
}

/**
 * Manages tool permission requests.
 * Tools that require user approval before execution will use this manager
 * to request permission and wait for user decision.
 *
 * Note: This manager uses toolHooksContext (AsyncLocalStorage-based) to get the
 * execution context, ensuring proper thread isolation when user switches threads
 * during tool execution. The legacy setContext/getContext methods are kept for
 * backward compatibility but are no longer used internally.
 */
class ToolPermissionManager {
    private pendingRequests: Map<string, ToolPermissionRequest> = new Map();
    private pendingResolvers: Map<string, (result: PermissionResult) => void> = new Map();
    private onRequestCallback: PermissionRequestCallback | null = null;
    private onDecisionCallback: PermissionDecisionCallback | null = null;
    // Threads with auto-approve enabled (Accept All was clicked)
    private autoApproveThreads: Set<string> = new Set();

    /**
     * @deprecated Use toolHooksContext instead. This is kept for backward compatibility.
     * The context is now obtained from toolHooksContext (AsyncLocalStorage) in requestPermission().
     */
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    setContext(_context: ToolExecutionContext | null): void {
        // No-op: context is now obtained from toolHooksContext
    }

    /**
     * @deprecated Use toolHooksContext.getContext() instead.
     * Returns the context from toolHooksContext for backward compatibility.
     */
    getContext(): ToolExecutionContext | null {
        return toolHooksContext.getContext();
    }

    /**
     * Set callback to be called when a new permission request is created.
     * This is typically used to broadcast the request to the UI via WebSocket.
     */
    setOnRequestCallback(callback: PermissionRequestCallback | null): void {
        this.onRequestCallback = callback;
    }

    /**
     * Set callback to be called when a permission decision is made.
     * This is typically used to update the UI after decision.
     */
    setOnDecisionCallback(callback: PermissionDecisionCallback | null): void {
        this.onDecisionCallback = callback;
    }

    /**
     * Enable auto-approve for a thread.
     * All future permission requests for this thread will be automatically approved.
     */
    enableAutoApprove(threadId: string): void {
        console.log('[PermissionManager] Enabling auto-approve for thread:', threadId);
        this.autoApproveThreads.add(threadId);
    }

    /**
     * Disable auto-approve for a thread.
     */
    disableAutoApprove(threadId: string): void {
        this.autoApproveThreads.delete(threadId);
    }

    /**
     * Check if auto-approve is enabled for a thread.
     */
    isAutoApproveEnabled(threadId: string): boolean {
        return this.autoApproveThreads.has(threadId);
    }

    /**
     * Request permission for a tool execution.
     * Returns a promise that resolves to a PermissionResult with approval status and optional denial reason.
     * The tool execution should wait for this promise before proceeding.
     *
     * Uses toolHooksContext (AsyncLocalStorage-based) for proper thread isolation when
     * user switches threads during tool execution.
     */
    async requestPermission(toolName: string, toolCallId: string, input: unknown, title?: string, description?: string): Promise<PermissionResult> {
        console.log('[PermissionManager] requestPermission called:', { toolName, toolCallId, title });

        // Get context from AsyncLocalStorage for proper isolation during concurrent requests
        const context = toolHooksContext.getContext();

        console.log('[PermissionManager] context from toolHooksContext:', {
            threadId: context?.threadId,
            messageId: context?.messageId,
        });

        if (!context?.threadId || !context?.messageId) {
            console.warn('[PermissionManager] No execution context set, auto-approving permission request');
            return { approved: true };
        }

        const isAutoApproved = this.autoApproveThreads.has(context.threadId);

        const requestId = uuidv4();
        const now = new Date().toISOString();
        const request: ToolPermissionRequest = {
            id: requestId,
            toolName,
            toolCallId,
            threadId: context.threadId,
            messageId: context.messageId,
            title: title || `${toolName} requires permission`,
            description: description || this.generateDescription(toolName, input),
            input,
            decision: isAutoApproved ? 'approved_all' : 'pending',
            decidedAt: isAutoApproved ? now : undefined,
            createdAt: now,
        };

        console.log('[PermissionManager] Created permission request:', request);
        this.pendingRequests.set(requestId, request);

        // Check if auto-approve is enabled for this thread
        if (isAutoApproved) {
            console.log('[PermissionManager] Auto-approve enabled for thread, automatically approving');
            // Notify UI about the auto-approved request
            if (this.onRequestCallback) {
                this.onRequestCallback(request);
            }
            if (this.onDecisionCallback) {
                this.onDecisionCallback(request);
            }
            return { approved: true };
        }

        // Notify UI about the new permission request
        console.log('[PermissionManager] onRequestCallback exists:', !!this.onRequestCallback);
        if (this.onRequestCallback) {
            console.log('[PermissionManager] Calling onRequestCallback...');
            this.onRequestCallback(request);
        }

        // Create a promise that will be resolved when user makes a decision
        console.log('[PermissionManager] Waiting for user decision...');
        return new Promise<PermissionResult>(resolve => {
            this.pendingResolvers.set(requestId, resolve);
        });
    }

    /**
     * Submit a decision for a pending permission request.
     * Called when user approves or denies a permission request from the UI.
     * @param requestId - The request ID
     * @param decision - The decision: 'approved', 'approved_all', or 'denied'
     * @param reason - Optional reason for denial
     */
    submitDecision(requestId: string, decision: 'approved' | 'approved_all' | 'denied', reason?: string): ToolPermissionRequest | null {
        const request = this.pendingRequests.get(requestId);
        const resolver = this.pendingResolvers.get(requestId);

        if (!request || !resolver) {
            console.warn(`Permission request ${requestId} not found or already resolved`);
            return null;
        }

        // Update the request
        request.decision = decision;
        request.decidedAt = new Date().toISOString();
        if (decision === 'denied' && reason) {
            request.denialReason = reason;
        }

        // Resolve the waiting promise with PermissionResult
        const result: PermissionResult = {
            approved: decision === 'approved' || decision === 'approved_all',
            denialReason: decision === 'denied' ? reason : undefined,
        };
        resolver(result);

        // Cleanup
        this.pendingResolvers.delete(requestId);
        // Keep the request in pendingRequests for reference (will be cleaned up later)

        // Notify about the decision
        if (this.onDecisionCallback) {
            this.onDecisionCallback(request);
        }

        return request;
    }

    /**
     * Submit a decision by tool call ID.
     * @param toolCallId - The tool call ID
     * @param decision - The decision: 'approved', 'approved_all', or 'denied'
     * @param reason - Optional reason for denial
     */
    submitDecisionByToolCallId(toolCallId: string, decision: 'approved' | 'approved_all' | 'denied', reason?: string): ToolPermissionRequest | null {
        const request = this.getRequestByToolCallId(toolCallId);
        if (!request) {
            console.warn(`Permission request for tool call ${toolCallId} not found`);
            return null;
        }
        return this.submitDecision(request.id, decision, reason);
    }

    /**
     * Approve all pending permission requests for the current thread.
     * @param threadId - The thread ID to approve all requests for
     * @returns Array of approved requests
     */
    approveAllPendingByThread(threadId: string): ToolPermissionRequest[] {
        // Enable auto-approve for this thread so future requests are automatically approved
        this.enableAutoApprove(threadId);

        const approvedRequests: ToolPermissionRequest[] = [];
        const pendingRequests = this.getRequestsByThread(threadId).filter(r => r.decision === 'pending');

        for (const request of pendingRequests) {
            // Use 'approved_all' to indicate this was from "Accept All" action
            const result = this.submitDecision(request.id, 'approved_all');
            if (result) {
                approvedRequests.push(result);
            }
        }

        return approvedRequests;
    }

    /**
     * Get a pending request by ID.
     */
    getRequest(requestId: string): ToolPermissionRequest | undefined {
        return this.pendingRequests.get(requestId);
    }

    /**
     * Get a pending request by tool call ID.
     */
    getRequestByToolCallId(toolCallId: string): ToolPermissionRequest | undefined {
        for (const request of this.pendingRequests.values()) {
            if (request.toolCallId === toolCallId) {
                return request;
            }
        }
        return undefined;
    }

    /**
     * Get all pending requests.
     */
    getPendingRequests(): ToolPermissionRequest[] {
        return Array.from(this.pendingRequests.values()).filter(r => r.decision === 'pending');
    }

    /**
     * Get all requests for a specific thread.
     */
    getRequestsByThread(threadId: string): ToolPermissionRequest[] {
        return Array.from(this.pendingRequests.values()).filter(r => r.threadId === threadId);
    }

    /**
     * Cancel a pending permission request (e.g., when generation is stopped).
     */
    cancelRequest(requestId: string): void {
        const resolver = this.pendingResolvers.get(requestId);
        if (resolver) {
            resolver({ approved: false, denialReason: 'Request cancelled' }); // Treat cancellation as denial
        }
        this.pendingRequests.delete(requestId);
        this.pendingResolvers.delete(requestId);
    }

    /**
     * Cancel all pending requests for a specific thread.
     */
    cancelRequestsByThread(threadId: string): void {
        for (const [requestId, request] of this.pendingRequests.entries()) {
            if (request.threadId === threadId && request.decision === 'pending') {
                this.cancelRequest(requestId);
            }
        }
    }

    /**
     * Cancel all pending requests.
     */
    cancelAllPending(): void {
        for (const [requestId, resolver] of this.pendingResolvers.entries()) {
            resolver({ approved: false, denialReason: 'Request cancelled' });
            this.pendingRequests.delete(requestId);
        }
        this.pendingResolvers.clear();
    }

    /**
     * Cleanup old resolved requests.
     */
    cleanup(maxAgeMs: number = 60000): void {
        const now = Date.now();
        for (const [requestId, request] of this.pendingRequests.entries()) {
            if (request.decision !== 'pending') {
                const createdAt = new Date(request.createdAt).getTime();
                if (now - createdAt > maxAgeMs) {
                    this.pendingRequests.delete(requestId);
                }
            }
        }
    }

    /**
     * Generate a human-readable description for a tool permission request.
     */
    private generateDescription(toolName: string, input: unknown): string {
        switch (toolName) {
            case 'Bash': {
                const bashInput = input as { command?: string; description?: string };
                if (bashInput.description) {
                    return `${bashInput.description}\n\nCommand: ${bashInput.command}`;
                }
                return `Execute command: ${bashInput.command}`;
            }
            case 'Write': {
                const writeInput = input as { file_path?: string };
                return `Write to file: ${writeInput.file_path}`;
            }
            case 'Edit': {
                const editInput = input as { file_path?: string };
                return `Edit file: ${editInput.file_path}`;
            }
            case 'KillShell': {
                const killInput = input as { shell_id?: string };
                return `Terminate shell process: ${killInput.shell_id}`;
            }
            default:
                return `Execute ${toolName} tool`;
        }
    }
}

// Singleton instance
export const toolPermissionManager = new ToolPermissionManager();
