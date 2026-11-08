import { spawn, ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import crypto from 'node:crypto';
import { bunUnsupportedReason, resolveBunPath } from './bunPath';

export interface BunExecutionConfig {
    code: string;
    language: 'typescript' | 'javascript';
    workingDirectory?: string;
    timeout?: number; // Default: 30000ms
    allowNetwork?: boolean; // Default: true (for npm package resolution)
    env?: Record<string, string>;
}

export interface BunExecutionResult {
    success: boolean;
    stdout: string;
    stderr: string;
    exitCode: number;
    duration: number;
    error?: string;
}

export type ExecutionStatus = 'pending' | 'running' | 'completed' | 'error' | 'timeout' | 'cancelled';

export interface BunExecutionSession {
    id: string;
    status: ExecutionStatus;
    startTime: number;
    endTime?: number;
    result?: BunExecutionResult;
}

type OutputCallback = (type: 'stdout' | 'stderr' | 'exit', data: string) => void;

interface ActiveExecution {
    session: BunExecutionSession;
    process: ChildProcess;
    tempDir: string;
    outputCallbacks: Set<OutputCallback>;
}

class BunSandbox {
    private executions = new Map<string, ActiveExecution>();
    private completedSessions = new Map<string, BunExecutionSession>();

    /**
     * Generate unique execution ID
     */
    private generateExecutionId(): string {
        return `exec-${Date.now()}-${crypto.randomBytes(4).toString('hex')}`;
    }

    /**
     * Create temporary directory for execution
     */
    private async createTempDir(): Promise<string> {
        const tempBase = path.join(os.tmpdir(), 'bun-sandbox');
        await fs.promises.mkdir(tempBase, { recursive: true });

        const tempDir = path.join(tempBase, `exec-${Date.now()}-${crypto.randomBytes(4).toString('hex')}`);
        await fs.promises.mkdir(tempDir, { recursive: true });

        return tempDir;
    }

    /**
     * Clean up temporary directory
     */
    private async cleanupTempDir(tempDir: string): Promise<void> {
        try {
            await fs.promises.rm(tempDir, { recursive: true, force: true });
        } catch (error) {
            console.error(`Failed to cleanup temp dir ${tempDir}:`, error);
        }
    }

    /**
     * Build sanitized environment variables
     */
    private buildEnv(config: BunExecutionConfig): Record<string, string | undefined> {
        // Start with minimal environment
        const env: Record<string, string | undefined> = {
            PATH: process.env.PATH,
            HOME: process.env.HOME,
            USER: process.env.USER,
            SHELL: process.env.SHELL,
            LANG: process.env.LANG || 'en_US.UTF-8',
            TERM: 'xterm-256color',
            // Bun-specific
            BUN_INSTALL: process.env.BUN_INSTALL || path.join(os.homedir(), '.bun'),
        };

        // Add Windows-specific paths if needed
        if (process.platform === 'win32') {
            env.USERPROFILE = process.env.USERPROFILE;
            env.APPDATA = process.env.APPDATA;
            env.LOCALAPPDATA = process.env.LOCALAPPDATA;
            env.TEMP = process.env.TEMP;
            env.TMP = process.env.TMP;
        }

        // Add user-provided environment variables
        if (config.env) {
            Object.assign(env, config.env);
        }

        return env;
    }

    /**
     * Execute code in sandbox
     */
    async execute(config: BunExecutionConfig): Promise<string> {
        const bunPath = resolveBunPath();
        if (!bunPath) {
            throw new Error(bunUnsupportedReason() ?? 'Bun runtime not found');
        }

        const executionId = this.generateExecutionId();
        const tempDir = await this.createTempDir();
        const timeout = config.timeout ?? 30000;

        // Determine file extension
        const ext = config.language === 'typescript' ? 'ts' : 'js';
        const scriptPath = path.join(tempDir, `script.${ext}`);

        // Write code to temp file
        await fs.promises.writeFile(scriptPath, config.code, 'utf8');

        // Create session
        const session: BunExecutionSession = {
            id: executionId,
            status: 'pending',
            startTime: Date.now(),
        };

        // Spawn Bun process
        const child: ChildProcess = spawn(bunPath, ['run', scriptPath], {
            cwd: config.workingDirectory || tempDir,
            env: this.buildEnv(config) as NodeJS.ProcessEnv,
            stdio: ['pipe', 'pipe', 'pipe'],
        });

        const activeExecution: ActiveExecution = {
            session,
            process: child,
            tempDir,
            outputCallbacks: new Set(),
        };

        this.executions.set(executionId, activeExecution);
        session.status = 'running';

        // Set up timeout
        let exited = false;
        const timeoutId = setTimeout(() => {
            if (activeExecution.session.status === 'running') {
                activeExecution.session.status = 'timeout';
                child.kill('SIGTERM');

                // Force kill after 5 seconds. NOTE: `child.killed` only means a
                // signal was SENT (it flips true on the SIGTERM above), so it can
                // never be used to detect that the process actually died — that
                // made this fallback dead code and let SIGTERM-ignoring processes
                // linger forever. Track real exit instead.
                setTimeout(() => {
                    if (!exited) {
                        try {
                            child.kill('SIGKILL');
                        } catch {
                            /* already gone */
                        }
                    }
                }, 5000);
            }
        }, timeout);

        // Collect output
        let stdout = '';
        let stderr = '';

        child.stdout?.on('data', (data: Buffer) => {
            const text = data.toString();
            stdout += text;
            activeExecution.outputCallbacks.forEach(cb => cb('stdout', text));
        });

        child.stderr?.on('data', (data: Buffer) => {
            const text = data.toString();
            stderr += text;
            activeExecution.outputCallbacks.forEach(cb => cb('stderr', text));
        });

        // Handle process exit
        child.on('exit', async (code: number | null, signal: string | null) => {
            exited = true;
            clearTimeout(timeoutId);

            const endTime = Date.now();
            session.endTime = endTime;

            const result: BunExecutionResult = {
                success: code === 0,
                stdout,
                stderr,
                exitCode: code ?? -1,
                duration: endTime - session.startTime,
            };

            if (session.status === 'timeout') {
                result.error = `Execution timed out after ${timeout}ms`;
                result.success = false;
            } else if (signal) {
                result.error = `Process terminated by signal: ${signal}`;
                result.success = false;
                session.status = 'cancelled';
            } else if (code !== 0) {
                session.status = 'error';
            } else {
                session.status = 'completed';
            }

            session.result = result;

            // Notify output callbacks
            activeExecution.outputCallbacks.forEach(cb => cb('exit', JSON.stringify(result)));

            // Move to completed sessions
            this.completedSessions.set(executionId, session);
            this.executions.delete(executionId);

            // Cleanup temp directory
            await this.cleanupTempDir(tempDir);
        });

        child.on('error', (error: Error) => {
            exited = true;
            clearTimeout(timeoutId);

            session.status = 'error';
            session.endTime = Date.now();
            session.result = {
                success: false,
                stdout,
                stderr: stderr + '\n' + error.message,
                exitCode: -1,
                duration: Date.now() - session.startTime,
                error: error.message,
            };

            activeExecution.outputCallbacks.forEach(cb => cb('exit', JSON.stringify(session.result)));

            this.completedSessions.set(executionId, session);
            this.executions.delete(executionId);

            // Cleanup temp directory
            this.cleanupTempDir(tempDir);
        });

        return executionId;
    }

    /**
     * Get execution session by ID
     */
    getSession(executionId: string): BunExecutionSession | null {
        const active = this.executions.get(executionId);
        if (active) {
            return { ...active.session };
        }

        const completed = this.completedSessions.get(executionId);
        if (completed) {
            return { ...completed };
        }

        return null;
    }

    /**
     * Cancel execution
     */
    cancelExecution(executionId: string): boolean {
        const execution = this.executions.get(executionId);
        if (!execution) {
            return false;
        }

        execution.session.status = 'cancelled';

        // Kill the process (SIGTERM first, SIGKILL if it ignores it — exitCode
        // stays null until the process actually terminates).
        const child = execution.process;
        if (!child.killed) {
            child.kill('SIGTERM');
        }
        setTimeout(() => {
            if (child.exitCode === null && child.signalCode === null) {
                try {
                    child.kill('SIGKILL');
                } catch {
                    /* already gone */
                }
            }
        }, 5000);

        return true;
    }

    /**
     * Subscribe to execution output
     */
    subscribeToOutput(executionId: string, callback: OutputCallback): () => void {
        const execution = this.executions.get(executionId);
        if (!execution) {
            // If execution is completed, immediately call with exit
            const completed = this.completedSessions.get(executionId);
            if (completed?.result) {
                setTimeout(() => callback('exit', JSON.stringify(completed.result)), 0);
            }
            return () => {};
        }

        execution.outputCallbacks.add(callback);
        return () => execution.outputCallbacks.delete(callback);
    }

    /**
     * Execute code and wait for result (synchronous-style).
     * Guarantees a resolution no matter what: a hard deadline (timeout + kill
     * grace) resolves even if the child's exit event never fires, and an
     * optional abort signal (user pressed Stop) kills the child immediately.
     */
    async executeAndWait(config: BunExecutionConfig, opts?: { abortSignal?: AbortSignal }): Promise<BunExecutionResult> {
        const executionId = await this.execute(config);
        const startedAt = Date.now();
        const timeout = config.timeout ?? 30000;
        // timeout fires SIGTERM at `timeout`, SIGKILL 5s later — give exit
        // handling a little extra slack before we stop waiting entirely.
        const hardDeadline = startedAt + timeout + 15_000;

        return new Promise(resolve => {
            let settled = false;
            const abortSignal = opts?.abortSignal;
            const onAbort = () => {
                this.cancelExecution(executionId);
            };
            abortSignal?.addEventListener('abort', onAbort, { once: true });

            const finish = (result: BunExecutionResult) => {
                if (settled) return;
                settled = true;
                abortSignal?.removeEventListener('abort', onAbort);
                resolve(result);
            };

            const checkResult = () => {
                const session = this.getSession(executionId);
                if (session?.result) {
                    finish(session.result);
                } else if (Date.now() > hardDeadline) {
                    // The exit event never arrived (pathological child / wedged
                    // stdio). Never park the caller forever — report the timeout.
                    this.cancelExecution(executionId);
                    finish({
                        success: false,
                        stdout: '',
                        stderr: '',
                        exitCode: -1,
                        duration: Date.now() - startedAt,
                        error: `Execution timed out after ${timeout}ms (process did not exit)`,
                    });
                } else if (session?.status === 'running' || session?.status === 'pending' || session?.status === 'timeout' || session?.status === 'cancelled') {
                    // 'timeout'/'cancelled' without a result yet means the kill
                    // signal was sent and we're waiting for the exit event to
                    // build the final result — keep polling until the deadline.
                    setTimeout(checkResult, 100);
                } else {
                    finish({
                        success: false,
                        stdout: '',
                        stderr: '',
                        exitCode: -1,
                        duration: Date.now() - startedAt,
                        error: 'Execution failed unexpectedly',
                    });
                }
            };
            checkResult();
        });
    }

    /**
     * Clean up old completed sessions (older than 1 hour)
     */
    cleanupOldSessions(): void {
        const oneHourAgo = Date.now() - 60 * 60 * 1000;
        for (const [id, session] of this.completedSessions.entries()) {
            if (session.endTime && session.endTime < oneHourAgo) {
                this.completedSessions.delete(id);
            }
        }
    }
}

// Singleton instance
export const bunSandbox = new BunSandbox();

// Clean up old sessions periodically
setInterval(() => bunSandbox.cleanupOldSessions(), 30 * 60 * 1000);
