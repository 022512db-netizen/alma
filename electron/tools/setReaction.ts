import { tool, zodSchema } from 'ai';
import { z } from 'zod';

const setReactionInputSchema = z.object({
    emoji: z.string().describe('The emoji to react with. Must be one of: 👍❤🎉😂😢😮🔥🤔👎🙏🥰🤣'),
});

const setReactionOutputSchema = z.object({
    success: z.boolean(),
    emoji: z.string(),
});

// This will be set by MessageBridge when a Telegram message triggers generation
let pendingReactionCallback: ((emoji: string) => Promise<boolean>) | null = null;

export function setPendingReactionCallback(cb: ((emoji: string) => Promise<boolean>) | null) {
    pendingReactionCallback = cb;
}

export async function invokePendingReaction(emoji: string): Promise<boolean> {
    if (pendingReactionCallback) {
        return pendingReactionCallback(emoji);
    }
    return false;
}

export const setReactionTool = tool<z.infer<typeof setReactionInputSchema>, z.infer<typeof setReactionOutputSchema>>({
    description:
        "React to the user's message with an emoji. Use this when the user's message evokes a genuine emotional response — excitement, gratitude, humor, surprise, etc. Don't react to every message, only when it feels natural. This only works for Telegram messages.",
    inputSchema: zodSchema(setReactionInputSchema),
    execute: async ({ emoji }) => {
        if (pendingReactionCallback) {
            const success = await pendingReactionCallback(emoji);
            return { success, emoji };
        }
        return { success: false, emoji };
    },
});
