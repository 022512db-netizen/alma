import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { startBackgroundCommand, runForegroundCommand } from './shellManager';
import { getWorkspaceRoot } from './utils';
import { toolPermissionManager } from './permissionManager';
import { analyzeBashCommand } from './bash-analyzer';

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
        const result = await runForegroundCommand(command, timeout);
        return {
            stdout: result.stdout,
            stderr: result.stderr,
            exitCode: result.exitCode,
            durationMs: result.durationMs,
            timedOut: result.timedOut,
            cwd,
            background: false,
        };
    },
});
