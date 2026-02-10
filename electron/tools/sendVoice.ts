import { tool, zodSchema } from 'ai';
import { z } from 'zod';

const sendVoiceInputSchema = z.object({
    text: z.string().describe('The text to convert to speech and send as a voice message.'),
});

const sendVoiceOutputSchema = z.object({
    success: z.boolean(),
});

let pendingSendVoiceCallback: ((text: string) => Promise<boolean>) | null = null;

export function setPendingSendVoiceCallback(cb: ((text: string) => Promise<boolean>) | null) {
    pendingSendVoiceCallback = cb;
}

export async function invokePendingSendVoice(text: string): Promise<boolean> {
    if (pendingSendVoiceCallback) {
        return pendingSendVoiceCallback(text);
    }
    return false;
}

export const sendVoiceTool = tool<z.infer<typeof sendVoiceInputSchema>, z.infer<typeof sendVoiceOutputSchema>>({
    description:
        'Send a voice message (TTS) to the user. Use this when the user sent you a voice message and you want to reply with voice too — but only when it feels natural. Short casual replies work great as voice. Long technical explanations are better as text. You decide.',
    inputSchema: zodSchema(sendVoiceInputSchema),
    execute: async ({ text }) => {
        if (pendingSendVoiceCallback) {
            const success = await pendingSendVoiceCallback(text);
            return { success };
        }
        return { success: false };
    },
});
