import * as fs from 'fs';
import * as path from 'path';
import { redactSecrets } from './tools/secretRedaction';

/**
 * A conversation handed to a background run as a file it reads for itself,
 * instead of a clipped excerpt pasted into its prompt (where it also shows
 * up, verbatim, as the run's first message).
 */

type Row = { createdAt?: string | null; message: { role?: string; parts?: unknown } };

/** Keep at most this many messages, latest last. */
const MAX_MESSAGES = 400;
/** Snapshots older than this are swept when a new one is written. */
const KEEP_MS = 7 * 24 * 60 * 60 * 1000;

function textOf(parts: unknown): string {
    if (!Array.isArray(parts)) return '';
    return parts
        .filter((p): p is { type: 'text'; text: string } => (p as { type?: string })?.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => p.text.trim())
        .filter(Boolean)
        .join('\n\n');
}

/** A message's text as it may be written to disk: credentials masked, as in tool results. */
function safeTextOf(parts: unknown): string {
    return redactSecrets(textOf(parts));
}

/** The user and assistant text of a conversation, oldest first, unclipped, credentials masked. */
export function conversationTranscript(messages: Row[], max = MAX_MESSAGES): string {
    const blocks: string[] = [];
    for (const m of messages) {
        const role = m.message?.role;
        if (role !== 'user' && role !== 'assistant') continue;
        const text = safeTextOf(m.message.parts);
        // Earlier routine prompts are not the conversation.
        if (!text || /^\[System Event - CronJob /.test(text)) continue;
        const at = m.createdAt ? ` · ${m.createdAt}` : '';
        blocks.push(`## ${role}${at}\n\n${text}`);
    }
    return blocks.slice(-max).join('\n\n');
}

/**
 * Writes the conversation to `<dir>/<name>.md` (default `<threadId>-<time>`)
 * and returns the path; null when there is nothing to write or the write
 * fails (context is a courtesy, never a reason to fail the run). Files older
 * than a week in `dir` are swept on every write.
 */
export function writeConversationFile(dir: string, threadId: string, messages: Row[], now = Date.now(), name?: string): string | null {
    try {
        const body = conversationTranscript(messages);
        if (!body) return null;
        fs.mkdirSync(dir, { recursive: true });
        for (const name of fs.readdirSync(dir)) {
            const p = path.join(dir, name);
            try {
                if (now - fs.statSync(p).mtimeMs > KEEP_MS) fs.rmSync(p, { force: true });
            } catch {
                /* another sweep got it */
            }
        }
        const file = path.join(dir, `${(name || `${threadId}-${now}`).replace(/[^\w.-]/g, '_')}.md`);
        fs.writeFileSync(file, `# Conversation ${threadId}\n\nOldest first; the latest message is at the end.\n\n${body}\n`);
        return file;
    } catch (err) {
        console.warn('[conversationFile] write failed:', err instanceof Error ? err.message : err);
        return null;
    }
}

/** The line a run's prompt carries in place of the pasted conversation. */
export function conversationFileNote(file: string, what = 'The conversation so far'): string {
    return `${what} is saved at ${file} (Markdown, oldest first, latest at the end). It is context only: when the request refers back to something, read what you need of it yourself, e.g. \`tail -n 80 '${file}'\` or grep it. Other work and topics in it are not part of this task.`;
}
