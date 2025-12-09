import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { exec } from 'child_process';
import { promisify } from 'util';

const execAsync = promisify(exec);

const appleScriptInputSchema = z.object({
    script: z
        .string()
        .min(1)
        .describe(
            'The AppleScript code to execute. This can interact with macOS system features like Calendar, Mail, Reminders, Finder, System Preferences, and other scriptable applications.'
        ),
    description: z.string().optional().describe('A brief description of what this script does'),
    timeout: z.number().int().positive().max(300_000).optional().default(30_000).describe('Timeout in milliseconds (max 5 minutes, default 30 seconds)'),
});

const appleScriptOutputSchema = z.object({
    success: z.boolean(),
    output: z.string().optional(),
    error: z.string().optional(),
    durationMs: z.number(),
});

export const appleScriptTool = tool<z.infer<typeof appleScriptInputSchema>, z.infer<typeof appleScriptOutputSchema>>({
    description: `Execute AppleScript on macOS to interact with system features and applications.

This tool is ONLY available on macOS. Use it to:
- Create calendar events and reminders
- Check and send emails via Mail.app
- Control Finder (open folders, get file info, move files)
- Interact with System Preferences/Settings
- Control music playback (Music.app)
- Send notifications
- Automate any scriptable macOS application
- Get system information (battery, volume, brightness)
- Control windows and applications

Example use cases:
- "Create a reminder for tomorrow at 9am"
- "Check my unread emails"
- "Send an email to someone"
- "Create a calendar event for next Monday"
- "Open a specific folder in Finder"
- "Get the current battery level"
- "Set the system volume"
- "Show a notification"

Note: Some operations may require user permission or accessibility access.`,
    inputSchema: zodSchema(appleScriptInputSchema),
    outputSchema: zodSchema(appleScriptOutputSchema),
    execute: async ({ script, timeout = 30_000 }) => {
        const startTime = Date.now();

        try {
            // Use osascript to execute AppleScript
            const { stdout, stderr } = await execAsync(`osascript -e ${JSON.stringify(script)}`, {
                timeout,
                maxBuffer: 10 * 1024 * 1024, // 10MB buffer
            });

            const durationMs = Date.now() - startTime;

            if (stderr && !stdout) {
                return {
                    success: false,
                    error: stderr.trim(),
                    durationMs,
                };
            }

            return {
                success: true,
                output: stdout.trim() || '(script executed successfully with no output)',
                error: stderr.trim() || undefined,
                durationMs,
            };
        } catch (error) {
            const durationMs = Date.now() - startTime;
            const errorMessage = error instanceof Error ? error.message : String(error);

            // Check if it's a timeout error
            if (errorMessage.includes('ETIMEDOUT') || errorMessage.includes('timed out')) {
                return {
                    success: false,
                    error: `Script execution timed out after ${timeout}ms`,
                    durationMs,
                };
            }

            return {
                success: false,
                error: errorMessage,
                durationMs,
            };
        }
    },
});

/**
 * Check if the current platform is macOS
 */
export function isMacOS(): boolean {
    return process.platform === 'darwin';
}
