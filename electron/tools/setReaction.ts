import { tool, zodSchema } from 'ai';
import { z } from 'zod';

const setReactionInputSchema = z.object({
    emoji: z.string().describe('The emoji to react with. Choose any emoji that fits the mood naturally. Common ones: 👍❤🎉😂😢😮🔥🤔👎🙏🥰🤣👌🫡💯🤝'),
    messageId: z
        .number()
        .optional()
        .describe('Optional: specific message ID to react to (from [msg:xxx] tags). If omitted, reacts to the current/latest user message.'),
});

const setReactionOutputSchema = z.object({
    success: z.boolean(),
    emoji: z.string(),
});

// This will be set by MessageBridge when a Telegram message triggers generation
let pendingReactionCallback: ((emoji: string, messageId?: number) => Promise<boolean>) | null = null;

export function setPendingReactionCallback(cb: ((emoji: string, messageId?: number) => Promise<boolean>) | null) {
    pendingReactionCallback = cb;
}

export async function invokePendingReaction(emoji: string, messageId?: number): Promise<boolean> {
    if (pendingReactionCallback) {
        return pendingReactionCallback(emoji, messageId);
    }
    return false;
}

export const setReactionTool = tool<z.infer<typeof setReactionInputSchema>, z.infer<typeof setReactionOutputSchema>>({
    description:
        'React to a message with an emoji. Use when a message evokes genuine emotion, or in group chats when you agree to a request (react 👌). Pass messageId to react to a specific message (from [msg:xxx] tags). Only works for Telegram.',
    inputSchema: zodSchema(setReactionInputSchema),
    execute: async ({ emoji, messageId }) => {
        if (pendingReactionCallback) {
            const success = await pendingReactionCallback(emoji, messageId);
            return { success, emoji };
        }
        return { success: false, emoji };
    },
});
