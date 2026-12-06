/**
 * Thread Archiver — exports chat threads as markdown files for grep-based memory search.
 *
 * Each thread becomes a .md file with YAML frontmatter (metadata) and conversation content.
 * Files are stored in the workspace's `threads/` directory.
 * The archiver runs periodically, exporting threads that have been updated since last archive.
 */

import fs from 'node:fs';
import path from 'node:path';
import { databaseService } from '../database-sqlite';

const ARCHIVE_INTERVAL_MS = 30 * 60 * 1000; // 30 minutes (fallback; real-time archiving happens on generation_completed)
// The first pass waits until the app has been up for a while: it used to run
// synchronously inside startup and was the largest main-process block of a
// cold launch (2.9 s of a 3.4 s stall on a 6.6k-thread profile).
const ARCHIVE_STARTUP_DELAY_MS = 2 * 60 * 1000;
// A thread is archived once its turns settle, not after every turn.
const ARCHIVE_THREAD_DEBOUNCE_MS = 20 * 1000;
// Rows read per synchronous step. Only the text parts leave SQLite (extracted
// with json_each), so a step costs about the same whatever the row sizes.
const MESSAGE_CHUNK = 64;

export type ThreadRow = { id: string; title: string; model: string; created_at: string; updated_at: string };

const yieldToLoop = () => new Promise<void>(resolve => setImmediate(resolve));

export class ThreadArchiver {
    private timer: ReturnType<typeof setInterval> | null = null;
    private startupTimer: ReturnType<typeof setTimeout> | null = null;
    private archiveDir: string;
    private lastArchiveTime: number = 0;
    private stateFile: string;
    private running: Promise<void> | null = null;
    private pendingThreads = new Map<string, ReturnType<typeof setTimeout>>();
    private stopped = false;

    constructor(workspacePath: string) {
        this.archiveDir = path.join(workspacePath, 'threads');
        this.stateFile = path.join(this.archiveDir, '.archive-state.json');
    }

    start(): void {
        this.stopped = false;
        // Ensure archive directory exists
        fs.mkdirSync(this.archiveDir, { recursive: true });

        // Load last archive time
        this.loadState();

        // Catch up once the app has settled, then periodically. A first run
        // (no state) has lastArchiveTime 0, so the same pass archives everything.
        this.startupTimer = setTimeout(() => {
            this.startupTimer = null;
            void this.archiveUpdatedThreads();
        }, ARCHIVE_STARTUP_DELAY_MS);
        this.startupTimer.unref?.();
        this.timer = setInterval(() => void this.archiveUpdatedThreads(), ARCHIVE_INTERVAL_MS);
        this.timer.unref?.();
        console.log('[ThreadArchiver] Started, archiving to', this.archiveDir);
    }

    stop(): void {
        this.stopped = true;
        if (this.timer) {
            clearInterval(this.timer);
            this.timer = null;
        }
        if (this.startupTimer) {
            clearTimeout(this.startupTimer);
            this.startupTimer = null;
        }
        for (const t of this.pendingThreads.values()) clearTimeout(t);
        this.pendingThreads.clear();
        console.log('[ThreadArchiver] Stopped');
    }

    /** One pass at a time; a second request while one runs waits for it. */
    private exclusive(work: () => Promise<void>): Promise<void> {
        const run = (this.running ?? Promise.resolve()).then(work, work);
        const tracked = run.finally(() => {
            if (this.running === tracked) this.running = null;
        });
        this.running = tracked;
        return tracked;
    }

    /**
     * Archive all threads that have been updated since last archive.
     */
    archiveUpdatedThreads(): Promise<void> {
        return this.exclusive(async () => {
            try {
                const sqlite = databaseService.getSqlite();
                if (!sqlite) return;

                // The watermark is taken BEFORE the query: a thread updated
                // while this (yielding) pass runs is picked up by the next one.
                const passStartedAt = Date.now();
                const lastArchiveISO = new Date(this.lastArchiveTime).toISOString();

                // Get threads updated since last archive
                const threads = sqlite
                    .prepare(
                        `SELECT id, title, model, created_at, updated_at
                         FROM chat_threads
                         WHERE updated_at > ? AND title NOT LIKE '⏰ Cron:%'
                         ORDER BY updated_at ASC`
                    )
                    .all(lastArchiveISO) as ThreadRow[];

                const archived = await this.archiveList(threads);
                if (this.stopped) return;

                this.lastArchiveTime = passStartedAt;
                await this.saveState();

                if (archived > 0) {
                    console.log(`[ThreadArchiver] Archived ${archived} thread(s) in ${Date.now() - passStartedAt}ms`);
                }
            } catch (err) {
                console.error('[ThreadArchiver] Archive cycle failed:', err);
            }
        });
    }

    /**
     * Force archive all threads (for initial setup or rebuild).
     */
    archiveAllThreads(): Promise<void> {
        return this.exclusive(async () => {
            try {
                const sqlite = databaseService.getSqlite();
                if (!sqlite) return;

                const passStartedAt = Date.now();
                const threads = sqlite
                    .prepare(
                        `SELECT id, title, model, created_at, updated_at
                         FROM chat_threads
                         WHERE title NOT LIKE '⏰ Cron:%'
                         ORDER BY created_at ASC`
                    )
                    .all() as ThreadRow[];

                const archived = await this.archiveList(threads);
                if (this.stopped) return;

                this.lastArchiveTime = passStartedAt;
                await this.saveState();
                console.log(`[ThreadArchiver] Full archive complete: ${archived} thread(s) in ${Date.now() - passStartedAt}ms`);
            } catch (err) {
                console.error('[ThreadArchiver] Full archive failed:', err);
            }
        });
    }

    private async archiveList(threads: ThreadRow[]): Promise<number> {
        let archived = 0;
        for (const thread of threads) {
            if (this.stopped) break;
            try {
                if (await this.archiveThreadInternal(thread)) archived++;
            } catch (err) {
                console.error(`[ThreadArchiver] Failed to archive thread ${thread.id}:`, err);
            }
            await yieldToLoop();
        }
        return archived;
    }

    /**
     * Archive a single thread by ID (called after generation completes).
     * Debounced per thread, so a busy chat is written once its turns settle.
     */
    archiveThread(threadId: string): void {
        if (this.stopped) return;
        const existing = this.pendingThreads.get(threadId);
        if (existing) clearTimeout(existing);
        const timer = setTimeout(() => {
            this.pendingThreads.delete(threadId);
            void this.exclusive(async () => {
                try {
                    const sqlite = databaseService.getSqlite();
                    if (!sqlite) return;
                    const thread = sqlite.prepare('SELECT id, title, model, created_at, updated_at FROM chat_threads WHERE id = ?').get(threadId) as
                        | ThreadRow
                        | undefined;
                    if (!thread || thread.title?.startsWith('⏰ Cron:')) return;
                    await this.archiveThreadInternal(thread);
                } catch (err) {
                    console.error(`[ThreadArchiver] Failed to archive thread ${threadId}:`, err);
                }
            });
        }, ARCHIVE_THREAD_DEBOUNCE_MS);
        timer.unref?.();
        this.pendingThreads.set(threadId, timer);
    }

    /**
     * Writes one thread's markdown. Never loads whole message rows into JS:
     * the order is read first (row ids only), then the text parts are pulled
     * out by SQLite in chunks, with a yield to the event loop between chunks
     * — a 19 MB Discord thread used to be one multi-second synchronous step.
     */
    private async archiveThreadInternal(thread: ThreadRow): Promise<boolean> {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return false;

        const order = sqlite.prepare(`SELECT rowid AS rid FROM chat_messages WHERE thread_id = ? ORDER BY created_at ASC, rowid ASC`).all(thread.id) as Array<{
            rid: number;
        }>;
        if (order.length === 0) return false;

        const textOf = new Map<number, { role: string | null; created_at: string; text: string | null }>();
        for (let i = 0; i < order.length; i += MESSAGE_CHUNK) {
            if (this.stopped) return false;
            const ids = order.slice(i, i + MESSAGE_CHUNK).map(r => r.rid);
            const rows = sqlite
                .prepare(
                    `SELECT rowid AS rid, created_at,
                            CASE WHEN json_valid(message) THEN json_extract(message, '$.role') END AS role,
                            CASE WHEN json_valid(message) THEN (
                                SELECT group_concat(json_extract(p.value, '$.text'), char(10))
                                FROM json_each(message, '$.parts') p
                                WHERE json_extract(p.value, '$.type') = 'text'
                                  AND trim(coalesce(json_extract(p.value, '$.text'), '')) <> ''
                            ) END AS text
                     FROM chat_messages WHERE rowid IN (${ids.map(() => '?').join(',')})`
                )
                .all(...ids) as Array<{ rid: number; created_at: string; role: string | null; text: string | null }>;
            for (const row of rows) textOf.set(row.rid, row);
            await yieldToLoop();
        }

        const lines = buildThreadMarkdown(
            thread,
            order.length,
            order.map(({ rid }) => textOf.get(rid)).filter((r): r is NonNullable<typeof r> => !!r),
            iso => this.formatTime(iso)
        );

        // Generate filename: date_title.md
        const safeTitle = safeThreadTitle(thread.title);
        const date = thread.created_at.substring(0, 10); // YYYY-MM-DD
        const slug = safeTitle.substring(0, 60).trim().replace(/\s+/g, '_');
        const filename = `${date}_${slug}.md`;
        const filepath = path.join(this.archiveDir, filename);

        await fs.promises.writeFile(filepath, lines.join('\n'), 'utf-8');
        await dropStaleArchives(this.archiveDir, filename, thread.id, date);
        return true;
    }

    private formatTime(isoString: string): string {
        try {
            const d = new Date(isoString);
            return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
        } catch {
            return isoString;
        }
    }

    private loadState(): void {
        try {
            if (fs.existsSync(this.stateFile)) {
                const data = JSON.parse(fs.readFileSync(this.stateFile, 'utf-8'));
                this.lastArchiveTime = data.lastArchiveTime || 0;
            }
        } catch {
            this.lastArchiveTime = 0;
        }
    }

    private async saveState(): Promise<void> {
        try {
            await fs.promises.writeFile(this.stateFile, JSON.stringify({ lastArchiveTime: this.lastArchiveTime }), 'utf-8');
        } catch {
            // ignore
        }
    }
}

function safeThreadTitle(title: string | null | undefined): string {
    return (title || 'Untitled').replace(/[/\\:*?"<>|]/g, '_');
}

/** The markdown of one thread: YAML frontmatter, then one section per message with text. */
export function buildThreadMarkdown(
    thread: ThreadRow,
    messageCount: number,
    messages: Array<{ role: string | null; created_at: string; text: string | null }>,
    formatTime: (iso: string) => string
): string[] {
    const lines: string[] = [];

    // YAML frontmatter
    const safeTitle = safeThreadTitle(thread.title);
    lines.push('---');
    lines.push(`threadId: ${thread.id}`);
    lines.push(`title: "${safeTitle.replace(/"/g, '\\"')}"`);
    lines.push(`createdAt: ${thread.created_at}`);
    lines.push(`updatedAt: ${thread.updated_at}`);
    lines.push(`model: ${thread.model || 'unknown'}`);
    lines.push(`messageCount: ${messageCount}`);
    lines.push('---');
    lines.push('');

    for (const row of messages) {
        if (!row.text) continue;
        const role = row.role === 'user' ? 'User' : row.role === 'assistant' ? 'Assistant' : row.role;
        // Strip system prefixes from user messages (Telegram metadata etc.)
        const cleanText = row.text.replace(/^\[System:.*?\]\s*/s, '').trim();
        if (!cleanText) continue;

        lines.push(`## ${role} (${formatTime(row.created_at)})`);
        lines.push('');
        lines.push(cleanText);
        lines.push('');
    }
    return lines;
}

/**
 * Removes a thread's archives under an earlier title: the file is named by
 * the title, so a renamed thread left its old file beside the new one, a
 * second archive of the same thread (Discord: Freedom). Only the same
 * created day's files can be the thread's; each is the thread's when its
 * front matter names its id.
 */
export async function dropStaleArchives(dir: string, keep: string, threadId: string, date: string): Promise<void> {
    let names: string[];
    try {
        names = await fs.promises.readdir(dir);
    } catch {
        return;
    }
    const want = Buffer.from(`---\nthreadId: ${threadId}\n`, 'utf-8');
    for (const name of names) {
        if (name === keep || !name.startsWith(`${date}_`) || !name.endsWith('.md')) continue;
        const file = path.join(dir, name);
        try {
            const fh = await fs.promises.open(file, 'r');
            const head = Buffer.alloc(want.length);
            let n = 0;
            try {
                n = (await fh.read(head, 0, want.length, 0)).bytesRead;
            } finally {
                await fh.close();
            }
            if (n === want.length && head.equals(want)) await fs.promises.unlink(file);
        } catch {
            // gone already, or not ours to read
        }
    }
}
