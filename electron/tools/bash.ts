import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { startBackgroundCommand, runForegroundCommand, type StreamCallback } from './shellManager';
import { getWorkspaceRoot } from './utils';
import { toolPermissionManager } from './permissionManager';
import { analyzeBashCommand } from './bash-analyzer';
import { getBashStreamingInfo } from './bashStreamingContext';

const bashInputSchema = z.object({
    command: z.string().min(1),
    description: z.string().optional(),
    timeout: z.number().int().positive().max(600_000).optional(),
    run_in_background: z.boolean().optional().default(false),
    dangerouslyDisableSandbox: z.boolean().optional().default(false),
});

const backgroundOutputSchema = z.object({
    bash_id: z.string(),
    command: z.string(),
    description: z.string().optional(),
    background: z.literal(true),
    startedAt: z.string(),
});

const foregroundOutputSchema = z.object({
    stdout: z.string(),
    stderr: z.string(),
    exitCode: z.number(),
    durationMs: z.number(),
    timedOut: z.boolean(),
    cwd: z.string(),
    background: z.literal(false),
});

const bashOutputSchema = z.union([backgroundOutputSchema, foregroundOutputSchema]);

export const bashTool = tool<z.infer<typeof bashInputSchema>, z.infer<typeof bashOutputSchema>>({
    description: 'Execute bash commands inside the workspace. Supports foreground execution and background shells retrievable via BashOutput.',
    inputSchema: zodSchema(bashInputSchema),
    outputSchema: zodSchema(bashOutputSchema),
    execute: async ({ command, description, timeout = 120_000, run_in_background = false, dangerouslyDisableSandbox }, options) => {
        // Get the tool call ID from options
        const toolCallId = (options as { toolCallId?: string })?.toolCallId || `bash-${Date.now()}`;

        // Analyze the command to determine if permission is needed
        const analysis = await analyzeBashCommand(command);
        // // DEBUG
        // analysis.needsPermission = true;
        // Get the current workspace root (from AsyncLocalStorage context)
        const cwd = getWorkspaceRoot();
        console.log('[Bash] cwd:', cwd);

        if (analysis.needsPermission) {
            // Request permission before executing
            const permissionDescription = description || analysis.description;
            console.log('[Bash] Requesting permission for command:', command);
            console.log('[Bash] toolCallId:', toolCallId);
            console.log('[Bash] description:', permissionDescription);
            const permissionResult = await toolPermissionManager.requestPermission(
                'Bash',
                toolCallId,
                { command, description: permissionDescription },
                'Execute Shell Command',
                permissionDescription
            );
            console.log('[Bash] Permission result:', permissionResult);

            if (!permissionResult.approved) {
                // Return a denied result with the user's reason if provided
                const denialMessage = permissionResult.denialReason
                    ? `Permission denied by user: ${permissionResult.denialReason}`
                    : 'Permission denied by user';
                return {
                    stdout: '',
                    stderr: denialMessage,
                    exitCode: 1,
                    durationMs: 0,
                    timedOut: false,
                    cwd,
                    background: false,
                };
            }
        }

        if (dangerouslyDisableSandbox) {
            console.warn('dangerouslyDisableSandbox requested, but sandbox is not enforced in this environment.');
        }
        if (run_in_background) {
            const snapshot = startBackgroundCommand(command, description, timeout);
            return {
                bash_id: snapshot.id,
                command: snapshot.command,
                description: snapshot.description,
                background: true,
                startedAt: snapshot.startedAt,
            };
        }

        // Get streaming context for real-time output
        const streamingInfo = getBashStreamingInfo();

        // Create throttled streaming callback (50ms interval) to avoid WebSocket overload
        let throttleBuffer = { stdout: '', stderr: '' };
        let throttleTimeout: NodeJS.Timeout | null = null;
        const THROTTLE_INTERVAL = 50; // ms

        const flushBuffer = () => {
            if (throttleBuffer.stdout || throttleBuffer.stderr) {
                // Get current parts count to determine partIndex
                // Since we don't have direct access to parts array, we pass -1 and let server handle it
                streamingInfo?.onStream(toolCallId, -1, {
                    stdout: throttleBuffer.stdout || undefined,
                    stderr: throttleBuffer.stderr || undefined,
                });
                throttleBuffer = { stdout: '', stderr: '' };
            }
            throttleTimeout = null;
        };

        const onStream: StreamCallback | undefined = streamingInfo
            ? chunk => {
                  if (chunk.stdout) throttleBuffer.stdout += chunk.stdout;
                  if (chunk.stderr) throttleBuffer.stderr += chunk.stderr;

                  // Set up throttled flush if not already scheduled
                  if (!throttleTimeout) {
                      throttleTimeout = setTimeout(flushBuffer, THROTTLE_INTERVAL);
                  }
              }
            : undefined;

        try {
            const result = await runForegroundCommand(command, timeout, onStream);

            // Flush any remaining buffered output
            if (throttleTimeout) {
                clearTimeout(throttleTimeout);
                flushBuffer();
            }

            return {
                stdout: result.stdout,
                stderr: result.stderr,
                exitCode: result.exitCode,
                durationMs: result.durationMs,
                timedOut: result.timedOut,
                cwd,
                background: false,
            };
        } finally {
            // Ensure timeout is cleared on any exit path
            if (throttleTimeout) {
                clearTimeout(throttleTimeout);
            }
        }
    },
});
