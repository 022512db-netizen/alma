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

export class ThreadArchiver {
    private timer: ReturnType<typeof setInterval> | null = null;
    private archiveDir: string;
    private lastArchiveTime: number = 0;
    private stateFile: string;

    constructor(private workspacePath: string) {
        this.archiveDir = path.join(workspacePath, 'threads');
        this.stateFile = path.join(this.archiveDir, '.archive-state.json');
    }

    start(): void {
        // Ensure archive directory exists
        fs.mkdirSync(this.archiveDir, { recursive: true });

        // Load last archive time
        this.loadState();

        // Archive immediately on start, then periodically
        this.archiveUpdatedThreads();
        this.timer = setInterval(() => this.archiveUpdatedThreads(), ARCHIVE_INTERVAL_MS);
        console.log('[ThreadArchiver] Started, archiving to', this.archiveDir);
    }

    stop(): void {
        if (this.timer) {
            clearInterval(this.timer);
            this.timer = null;
        }
        console.log('[ThreadArchiver] Stopped');
    }

    /**
     * Archive all threads that have been updated since last archive.
     */
    archiveUpdatedThreads(): void {
        try {
            const sqlite = databaseService.getSqlite();
            if (!sqlite) return;

            const lastArchiveISO = new Date(this.lastArchiveTime).toISOString();

            // Get threads updated since last archive
            const threads = sqlite
                .prepare(
                    `SELECT id, title, model, created_at, updated_at
                     FROM chat_threads
                     WHERE updated_at > ? AND title NOT LIKE '⏰ Cron:%'
                     ORDER BY updated_at ASC`
                )
                .all(lastArchiveISO) as Array<{
                id: string;
                title: string;
                model: string;
                created_at: string;
                updated_at: string;
            }>;

            if (threads.length === 0) return;

            let archived = 0;
            for (const thread of threads) {
                try {
                    this.archiveThreadInternal(thread, sqlite);
                    archived++;
                } catch (err) {
                    console.error(`[ThreadArchiver] Failed to archive thread ${thread.id}:`, err);
                }
            }

            // Update last archive time
            this.lastArchiveTime = Date.now();
            this.saveState();

            if (archived > 0) {
                console.log(`[ThreadArchiver] Archived ${archived} thread(s)`);
            }
        } catch (err) {
            console.error('[ThreadArchiver] Archive cycle failed:', err);
        }
    }

    /**
     * Force archive all threads (for initial setup or rebuild).
     */
    archiveAllThreads(): void {
        try {
            const sqlite = databaseService.getSqlite();
            if (!sqlite) return;

            const threads = sqlite
                .prepare(
                    `SELECT id, title, model, created_at, updated_at
                     FROM chat_threads
                     WHERE title NOT LIKE '⏰ Cron:%'
                     ORDER BY created_at ASC`
                )
                .all() as Array<{
                id: string;
                title: string;
                model: string;
                created_at: string;
                updated_at: string;
            }>;

            let archived = 0;
            for (const thread of threads) {
                try {
                    this.archiveThreadInternal(thread, sqlite);
                    archived++;
                } catch (err) {
                    console.error(`[ThreadArchiver] Failed to archive thread ${thread.id}:`, err);
                }
            }

            this.lastArchiveTime = Date.now();
            this.saveState();
            console.log(`[ThreadArchiver] Full archive complete: ${archived} thread(s)`);
        } catch (err) {
            console.error('[ThreadArchiver] Full archive failed:', err);
        }
    }

    /**
     * Archive a single thread by ID (called after generation completes).
     */
    archiveThread(threadId: string): void {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return;

        const thread = sqlite.prepare('SELECT id, title, model, created_at, updated_at FROM chat_threads WHERE id = ?').get(threadId) as
            | { id: string; title: string; model: string; created_at: string; updated_at: string }
            | undefined;

        if (!thread || thread.title?.startsWith('⏰ Cron:')) return;
        this.archiveThreadInternal(thread, sqlite);
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private archiveThreadInternal(thread: { id: string; title: string; model: string; created_at: string; updated_at: string }, sqlite: any): void {
        // Get messages
        const messages = sqlite
            .prepare(
                `SELECT message, created_at FROM chat_messages
                 WHERE thread_id = ? ORDER BY created_at ASC`
            )
            .all(thread.id) as Array<{ message: string; created_at: string }>;

        if (messages.length === 0) return;

        // Build markdown
        const lines: string[] = [];

        // YAML frontmatter
        const safeTitle = (thread.title || 'Untitled').replace(/[/\\:*?"<>|]/g, '_');
        lines.push('---');
        lines.push(`threadId: ${thread.id}`);
        lines.push(`title: "${safeTitle.replace(/"/g, '\\"')}"`);
        lines.push(`createdAt: ${thread.created_at}`);
        lines.push(`updatedAt: ${thread.updated_at}`);
        lines.push(`model: ${thread.model || 'unknown'}`);
        lines.push(`messageCount: ${messages.length}`);
        lines.push('---');
        lines.push('');

        // Messages
        for (const row of messages) {
            try {
                const msg = JSON.parse(row.message);
                const role = msg.role === 'user' ? 'User' : msg.role === 'assistant' ? 'Assistant' : msg.role;
                const time = this.formatTime(row.created_at);

                // Extract text parts
                const textParts = (msg.parts || [])
                    .filter((p: { type: string }) => p.type === 'text')
                    .map((p: { type: string; text?: string }) => p.text || '')
                    .filter((t: string) => t.trim());

                if (textParts.length === 0) continue;

                const text = textParts.join('\n');

                // Strip system prefixes from user messages (Telegram metadata etc.)
                const cleanText = text.replace(/^\[System:.*?\]\s*/s, '').trim();
                if (!cleanText) continue;

                lines.push(`## ${role} (${time})`);
                lines.push('');
                lines.push(cleanText);
                lines.push('');
            } catch {
                // Skip unparseable messages
            }
        }

        // Generate filename: date_title.md
        const date = thread.created_at.substring(0, 10); // YYYY-MM-DD
        const slug = safeTitle.substring(0, 60).trim().replace(/\s+/g, '_');
        const filename = `${date}_${slug}.md`;
        const filepath = path.join(this.archiveDir, filename);

        fs.writeFileSync(filepath, lines.join('\n'), 'utf-8');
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

    private saveState(): void {
        try {
            fs.writeFileSync(this.stateFile, JSON.stringify({ lastArchiveTime: this.lastArchiveTime }), 'utf-8');
        } catch {
            // ignore
        }
    }
}
