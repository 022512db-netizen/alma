import { tool, zodSchema } from 'ai';
import { z } from 'zod';

const readSettingsInputSchema = z.object({
    path: z
        .string()
        .optional()
        .describe('Optional dot-separated path to read a specific setting. If omitted, returns all settings. Examples: "tts", "tts.auto", "chat.defaultModel"'),
});

let readSettingsCallback: ((path?: string) => Promise<{ success: boolean; value: unknown; message?: string }>) | null = null;

export function setReadSettingsCallback(cb: typeof readSettingsCallback) {
    readSettingsCallback = cb;
}

export const readSettingsTool = tool({
    description:
        'Read Alma app settings. Use this to check current configuration before making changes. ' +
        'Pass a dot-separated path to read a specific setting, or omit path to get all settings.',
    inputSchema: zodSchema(readSettingsInputSchema),
    execute: async ({ path }) => {
        if (readSettingsCallback) {
            return await readSettingsCallback(path);
        }
        return { success: false, value: null, message: 'Settings read not available in this context.' };
    },
});
