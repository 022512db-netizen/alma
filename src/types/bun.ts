/**
 * Bun runtime status
 */
export interface BunRuntimeStatus {
    installed: boolean;
    installing: boolean;
    version?: string;
    path?: string;
    error?: string;
    progress?: string;
}

/**
 * Configuration for Bun code execution
 */
export interface BunExecutionConfig {
    code: string;
    language: 'typescript' | 'javascript';
    timeout?: number;
    allowNetwork?: boolean;
}

/**
 * Result of Bun code execution
 */
export interface BunExecutionResult {
    success: boolean;
    stdout: string;
    stderr: string;
    exitCode: number;
    duration: number;
    error?: string;
}

/**
 * Execution session status
 */
export type BunExecutionStatus = 'pending' | 'running' | 'completed' | 'error' | 'timeout' | 'cancelled';

/**
 * Execution session info
 */
export interface BunExecutionSession {
    id: string;
    status: BunExecutionStatus;
    startTime: number;
    endTime?: number;
    result?: BunExecutionResult;
}

/**
 * WebSocket message types for execution output
 */
export interface BunWsMessage {
    type: 'stdout' | 'stderr' | 'exit';
    data: string;
}
