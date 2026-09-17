import { toast } from 'sonner';

/**
 * Put a thread's id on the clipboard. Channel threads (WeChat, Telegram, …) are
 * addressed by id in the channel-workspace binding form and in `alma threads`;
 * until this existed the id was only readable from the CLI or the database.
 */
export function copyThreadId(threadId: string, copiedLabel: string): void {
    void navigator.clipboard.writeText(threadId).then(() => toast.success(copiedLabel, { description: threadId }));
}
