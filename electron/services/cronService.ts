/**
 * Cron Job Service
 *
 * Manages scheduled jobs stored in SQLite.
 * Supports three schedule types: at (one-shot), every (interval), cron (cron expression).
 * Two execution modes: main session (inject into existing thread) and isolated (temp thread).
 */

import { Cron } from 'croner';
import { databaseService } from '../database-sqlite';
import { WebSocket } from 'ws';
import { randomUUID } from 'crypto';

export type ScheduleType = 'at' | 'every' | 'cron';
export type ExecutionMode = 'main' | 'isolated';

export interface CronJobPayload {
    /** System event text injected as user message */
    systemEvent?: string;
    /** Agent turn prompt (for isolated mode) */
    agentTurn?: string;
    /** Model override */
    model?: string;
    /** Thread ID for main session mode */
    threadId?: string;
    /** Deliver result to Telegram chat ID */
    deliverTo?: string;
}

export interface CronJobRecord {
    id: string;
    name: string;
    scheduleType: ScheduleType;
    schedule: string; // cron expression, ISO date, or interval like "30m"
    executionMode: ExecutionMode;
    payload: CronJobPayload;
    enabled: boolean;
    createdAt: string;
    updatedAt: string;
    lastRunAt: string | null;
    lastRunResult: string | null;
    runCount: number;
}

export interface CronJobRunRecord {
    id: string;
    jobId: string;
    startedAt: string;
    completedAt: string | null;
    result: string | null;
    error: string | null;
}

/**
 * Parse interval string like "30m", "2h", "1d" to milliseconds.
 */
function parseInterval(interval: string): number {
    const match = interval.match(/^(\d+)(s|m|h|d)$/);
    if (!match) throw new Error(`Invalid interval: ${interval}`);
    const value = parseInt(match[1]);
    const unit = match[2];
    switch (unit) {
        case 's':
            return value * 1000;
        case 'm':
            return value * 60 * 1000;
        case 'h':
            return value * 60 * 60 * 1000;
        case 'd':
            return value * 24 * 60 * 60 * 1000;
        default:
            throw new Error(`Unknown unit: ${unit}`);
    }
}

export class CronService {
    private activeJobs = new Map<string, Cron | ReturnType<typeof setTimeout> | ReturnType<typeof setInterval>>();
    private port: number;
    private ws: WebSocket | null = null;
    private wsReconnectTimer: ReturnType<typeof setTimeout> | null = null;
    private sendToTelegram: ((chatId: string, text: string) => Promise<void>) | null = null;
    // Track active isolated generations: jobId -> threadId
    private activeIsolatedGenerations = new Map<string, { threadId: string; jobId: string }>();

    constructor(port: number) {
        this.port = port;
    }

    private getDefaultWorkspaceId(): string | undefined {
        try {
            const settingsResult = databaseService.getSettings();
            if (settingsResult?.settingsData) {
                const settings = JSON.parse(settingsResult.settingsData);
                const id = settings?.general?.defaultWorkspaceId;
                if (id && databaseService.getWorkspaceById(id)) return id;
            }
            return databaseService.getOrCreateDefaultWorkspace().id;
        } catch {
            return undefined;
        }
    }

    /**
     * Initialize the cron_jobs table if it doesn't exist.
     */
    initializeTable(): void {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return;

        sqlite.exec(`
            CREATE TABLE IF NOT EXISTS cron_jobs (
                id TEXT PRIMARY KEY,
                name TEXT NOT NULL,
                schedule_type TEXT NOT NULL CHECK(schedule_type IN ('at', 'every', 'cron')),
                schedule TEXT NOT NULL,
                execution_mode TEXT NOT NULL DEFAULT 'isolated' CHECK(execution_mode IN ('main', 'isolated')),
                payload TEXT NOT NULL DEFAULT '{}',
                enabled INTEGER NOT NULL DEFAULT 1,
                created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL,
                last_run_at TEXT,
                last_run_result TEXT,
                run_count INTEGER NOT NULL DEFAULT 0
            )
        `);

        sqlite.exec(`
            CREATE TABLE IF NOT EXISTS cron_job_runs (
                id TEXT PRIMARY KEY,
                job_id TEXT NOT NULL,
                started_at TEXT NOT NULL,
                completed_at TEXT,
                result TEXT,
                error TEXT,
                FOREIGN KEY (job_id) REFERENCES cron_jobs(id) ON DELETE CASCADE
            )
        `);

        console.log('[CronService] Tables initialized');
    }

    /**
     * Set callback for sending messages to Telegram.
     */
    setSendToTelegram(fn: (chatId: string, text: string) => Promise<void>): void {
        this.sendToTelegram = fn;
    }

    /**
     * Start the cron service - load all enabled jobs and schedule them.
     */
    start(): void {
        this.initializeTable();
        this.connectWebSocket();
        this.loadAndScheduleAll();
        console.log('[CronService] Started');
    }

    /**
     * Stop the cron service.
     */
    stop(): void {
        for (const [, job] of this.activeJobs) {
            if (job instanceof Cron) {
                job.stop();
            } else {
                clearTimeout(job as ReturnType<typeof setTimeout>);
                clearInterval(job as ReturnType<typeof setInterval>);
            }
        }
        this.activeJobs.clear();

        if (this.wsReconnectTimer) {
            clearTimeout(this.wsReconnectTimer);
            this.wsReconnectTimer = null;
        }
        if (this.ws) {
            this.ws.close();
            this.ws = null;
        }
        console.log('[CronService] Stopped');
    }

    /**
     * Connect WebSocket for triggering agent turns.
     */
    private connectWebSocket(): void {
        if (this.ws) this.ws.close();

        this.ws = new WebSocket(`ws://127.0.0.1:${this.port}/ws/threads`);

        this.ws.on('open', () => {
            console.log('[CronService] WebSocket connected');
        });

        this.ws.on('message', data => {
            try {
                const msg = JSON.parse(data.toString());
                this.handleWsMessage(msg);
            } catch {
                // ignore
            }
        });

        this.ws.on('close', () => {
            if (this.wsReconnectTimer) clearTimeout(this.wsReconnectTimer);
            this.wsReconnectTimer = setTimeout(() => this.connectWebSocket(), 5000);
        });

        this.ws.on('error', () => {});
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private handleWsMessage(msg: { type: string; data: any }): void {
        if (msg.type === 'generation_completed') {
            // Check if this is an isolated cron job generation
            for (const [, info] of this.activeIsolatedGenerations) {
                if (info.threadId === msg.data?.threadId) {
                    // Check if thread is still generating (multi-step with tool calls)
                    const thread = databaseService.getThreadById(info.threadId);
                    if (thread?.isGenerating) {
                        console.log(`[CronService] Thread ${info.threadId} still generating, waiting for final completion`);
                        return; // Don't process yet, wait for final generation_completed
                    }
                    this.handleIsolatedJobResponse(info.jobId, info.threadId);
                    this.activeIsolatedGenerations.delete(info.jobId);
                    break;
                }
            }
        }
    }

    /**
     * Handle completion of an isolated cron job generation.
     */
    private async handleIsolatedJobResponse(jobId: string, threadId: string): Promise<void> {
        try {
            const job = this.getJob(jobId);
            if (!job) return;

            // Wait for generation to fully complete (multi-step with tool calls)
            // Poll isGenerating flag until it's false, with a max wait of 60s
            const maxWaitMs = 120_000; // 2 min max wait for tool-using generations
            const pollIntervalMs = 2000;
            const startTime = Date.now();
            while (Date.now() - startTime < maxWaitMs) {
                await new Promise(resolve => setTimeout(resolve, pollIntervalMs));
                const thread = databaseService.getThreadById(threadId);
                if (!thread?.isGenerating) break;
                console.log(`[CronService] Waiting for generation to complete on ${threadId}...`);
            }
            // Extra buffer for DB flush
            await new Promise(resolve => setTimeout(resolve, 1000));

            // Read directly from SQLite
            const sqlite = databaseService.getSqlite();
            let responseText = '';
            if (sqlite) {
                const rows = sqlite.prepare('SELECT message FROM chat_messages WHERE thread_id = ? ORDER BY created_at DESC').all(threadId) as Array<{
                    message: string;
                }>;
                console.log(`[CronService] Raw DB messages for ${threadId}: ${rows.length} rows`);
                if (rows.length > 0) {
                    console.log(`[CronService] First row sample: ${JSON.stringify(rows[0]).substring(0, 200)}`);
                }
                for (const row of rows) {
                    try {
                        const msg = JSON.parse(row.message);
                        console.log(
                            `[CronService] Row role=${msg.role}, parts=${JSON.stringify((msg.parts || []).map((p: { type: string; text?: string }) => ({ type: p.type, text: p.text?.substring(0, 30) })))}`
                        );
                        if (msg.role === 'assistant') {
                            const textParts = (msg.parts || [])
                                .filter((p: { type: string }) => p.type === 'text')
                                .map((p: { type: string; text?: string }) => p.text || '');
                            const joined = textParts.join('\n').trim();
                            console.log(`[CronService] textParts=${JSON.stringify(textParts)}, joined="${joined}"`);
                            if (joined) {
                                responseText = joined;
                                break;
                            }
                        }
                    } catch (e) {
                        console.error(`[CronService] Parse error:`, e);
                    }
                }
            }

            // Update job run
            this.recordRun(jobId, responseText || '(no output)', null);

            // Deliver to Telegram if configured
            console.log(
                `[CronService] Delivery check: deliverTo=${job.payload.deliverTo}, hasSendFn=${!!this.sendToTelegram}, responseText=${responseText?.substring(0, 50)}`
            );
            if (job.payload.deliverTo && this.sendToTelegram && responseText) {
                const text = responseText;
                const truncated = text.length > 4000 ? text.substring(0, 4000) + '\n\n... (truncated)' : text;
                await this.sendToTelegram(job.payload.deliverTo, truncated);
                console.log(`[CronService] Delivered to Telegram: ${job.payload.deliverTo}`);
            }

            // Delete temp thread for isolated jobs
            try {
                databaseService.deleteThread(threadId);
            } catch {
                // ignore
            }
        } catch (err) {
            console.error(`[CronService] Failed to handle isolated job response for ${jobId}:`, err);
        }
    }

    /**
     * Load all enabled jobs and schedule them.
     */
    private loadAndScheduleAll(): void {
        const jobs = this.listJobs();
        for (const job of jobs) {
            if (job.enabled) {
                this.scheduleJob(job);
            }
        }
        console.log(`[CronService] Loaded ${jobs.filter(j => j.enabled).length}/${jobs.length} jobs`);
    }

    /**
     * Schedule a single job.
     */
    private scheduleJob(job: CronJobRecord): void {
        // Clear existing schedule
        this.unscheduleJob(job.id);

        try {
            switch (job.scheduleType) {
                case 'at': {
                    const targetTime = new Date(job.schedule).getTime();
                    const delay = targetTime - Date.now();
                    if (delay <= 0) {
                        console.log(`[CronService] One-shot job "${job.name}" is in the past, executing now`);
                        this.executeJob(job);
                        return;
                    }
                    const timer = setTimeout(() => {
                        this.executeJob(job);
                        // Auto-delete one-shot jobs
                        this.removeJob(job.id);
                    }, delay);
                    this.activeJobs.set(job.id, timer);
                    console.log(`[CronService] Scheduled one-shot "${job.name}" at ${job.schedule}`);
                    break;
                }
                case 'every': {
                    const intervalMs = parseInterval(job.schedule);
                    const timer = setInterval(() => this.executeJob(job), intervalMs);
                    this.activeJobs.set(job.id, timer);
                    console.log(`[CronService] Scheduled interval "${job.name}" every ${job.schedule}`);
                    break;
                }
                case 'cron': {
                    const cronJob = new Cron(job.schedule, () => this.executeJob(job));
                    this.activeJobs.set(job.id, cronJob);
                    console.log(`[CronService] Scheduled cron "${job.name}" with pattern ${job.schedule}`);
                    break;
                }
            }
        } catch (err) {
            console.error(`[CronService] Failed to schedule job "${job.name}":`, err);
        }
    }

    /**
     * Unschedule a job.
     */
    private unscheduleJob(id: string): void {
        const existing = this.activeJobs.get(id);
        if (existing) {
            if (existing instanceof Cron) {
                existing.stop();
            } else {
                clearTimeout(existing as ReturnType<typeof setTimeout>);
                clearInterval(existing as ReturnType<typeof setInterval>);
            }
            this.activeJobs.delete(id);
        }
    }

    /**
     * Execute a job.
     */
    private async executeJob(job: CronJobRecord): Promise<void> {
        console.log(`[CronService] Executing job "${job.name}" (${job.executionMode})`);

        try {
            if (job.executionMode === 'main') {
                await this.executeMainSession(job);
            } else {
                await this.executeIsolated(job);
            }
        } catch (err) {
            const errorMsg = err instanceof Error ? err.message : String(err);
            console.error(`[CronService] Job "${job.name}" failed:`, errorMsg);
            this.recordRun(job.id, null, errorMsg);
        }
    }

    /**
     * Execute in main session mode - inject into existing thread.
     */
    private async executeMainSession(job: CronJobRecord): Promise<void> {
        if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
            throw new Error('WebSocket not connected');
        }

        const threadId = job.payload.threadId;
        if (!threadId) {
            throw new Error('No threadId specified for main session execution');
        }

        const thread = databaseService.getThreadById(threadId);
        if (!thread) {
            throw new Error(`Thread ${threadId} not found`);
        }

        const settingsRow = databaseService.getSettings();
        const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
        const model = job.payload.model || thread.model || settings?.chat?.defaultModel;

        if (!model) {
            throw new Error('No model configured');
        }

        const messageText = job.payload.systemEvent || job.payload.agentTurn || `[CronJob: ${job.name}]`;

        this.ws.send(
            JSON.stringify({
                type: 'generate_response',
                data: {
                    threadId,
                    model,
                    userMessage: {
                        role: 'user',
                        parts: [{ type: 'text', text: messageText }],
                    },
                    source: 'cron',
                },
            })
        );

        this.recordRun(job.id, 'triggered (main session)', null);
    }

    /**
     * Execute in isolated mode - create temp thread, run, deliver result.
     */
    private async executeIsolated(job: CronJobRecord): Promise<void> {
        if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
            throw new Error('WebSocket not connected');
        }

        const settingsRow = databaseService.getSettings();
        const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
        const model = job.payload.model || settings?.chat?.defaultModel;

        if (!model) {
            throw new Error('No model configured');
        }

        // Create temporary thread with default workspace
        const thread = databaseService.createThread(`⏰ Cron: ${job.name}`, model, this.getDefaultWorkspaceId());
        const threadId = thread.id;

        // Track for response handling
        this.activeIsolatedGenerations.set(job.id, { threadId, jobId: job.id });

        const rawMessage = job.payload.agentTurn || job.payload.systemEvent || `[CronJob: ${job.name}]`;
        const messageText = job.payload.deliverTo
            ? `${rawMessage}\n\n[System: This is a cron job. Your ENTIRE response will be sent directly to Telegram chat ${job.payload.deliverTo}. Output ONLY the final content — no meta-commentary, no "行", no "我去做了", no explanation of what you're doing. If you need to run commands, do so silently and output only the result.]`
            : rawMessage;

        this.ws.send(
            JSON.stringify({
                type: 'generate_response',
                data: {
                    threadId,
                    model,
                    userMessage: {
                        role: 'user',
                        parts: [{ type: 'text', text: messageText }],
                    },
                    source: 'cron',
                },
            })
        );

        console.log(`[CronService] Isolated job "${job.name}" triggered in thread ${threadId}`);
    }

    /**
     * Record a job run.
     */
    private recordRun(jobId: string, result: string | null, error: string | null): void {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return;

        const now = new Date().toISOString();

        try {
            sqlite
                .prepare(
                    `
                INSERT INTO cron_job_runs (id, job_id, started_at, completed_at, result, error)
                VALUES (?, ?, ?, ?, ?, ?)
            `
                )
                .run(randomUUID(), jobId, now, now, result, error);

            sqlite
                .prepare(
                    `
                UPDATE cron_jobs SET last_run_at = ?, last_run_result = ?, run_count = run_count + 1, updated_at = ? WHERE id = ?
            `
                )
                .run(now, error || result || 'ok', now, jobId);
        } catch (err) {
            console.error('[CronService] Failed to record run:', err);
        }
    }

    // ── CRUD Operations ──

    /**
     * List all cron jobs.
     */
    listJobs(): CronJobRecord[] {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return [];

        try {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const rows = sqlite.prepare('SELECT * FROM cron_jobs ORDER BY created_at DESC').all() as any[];
            return rows.map(row => ({
                id: row.id,
                name: row.name,
                scheduleType: row.schedule_type as ScheduleType,
                schedule: row.schedule,
                executionMode: row.execution_mode as ExecutionMode,
                payload: JSON.parse(row.payload || '{}'),
                enabled: !!row.enabled,
                createdAt: row.created_at,
                updatedAt: row.updated_at,
                lastRunAt: row.last_run_at,
                lastRunResult: row.last_run_result,
                runCount: row.run_count || 0,
            }));
        } catch {
            return [];
        }
    }

    /**
     * Get a single job by ID.
     */
    getJob(id: string): CronJobRecord | null {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return null;

        try {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const row = sqlite.prepare('SELECT * FROM cron_jobs WHERE id = ?').get(id) as any;
            if (!row) return null;
            return {
                id: row.id,
                name: row.name,
                scheduleType: row.schedule_type as ScheduleType,
                schedule: row.schedule,
                executionMode: row.execution_mode as ExecutionMode,
                payload: JSON.parse(row.payload || '{}'),
                enabled: !!row.enabled,
                createdAt: row.created_at,
                updatedAt: row.updated_at,
                lastRunAt: row.last_run_at,
                lastRunResult: row.last_run_result,
                runCount: row.run_count || 0,
            };
        } catch {
            return null;
        }
    }

    /**
     * Add a new cron job.
     */
    addJob(opts: {
        name: string;
        scheduleType: ScheduleType;
        schedule: string;
        executionMode?: ExecutionMode;
        payload?: CronJobPayload;
        enabled?: boolean;
    }): CronJobRecord {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) throw new Error('Database not initialized');

        const id = randomUUID();
        const now = new Date().toISOString();

        sqlite
            .prepare(
                `
            INSERT INTO cron_jobs (id, name, schedule_type, schedule, execution_mode, payload, enabled, created_at, updated_at)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
        `
            )
            .run(
                id,
                opts.name,
                opts.scheduleType,
                opts.schedule,
                opts.executionMode || 'isolated',
                JSON.stringify(opts.payload || {}),
                opts.enabled !== false ? 1 : 0,
                now,
                now
            );

        const job = this.getJob(id)!;

        // Schedule if enabled
        if (job.enabled) {
            this.scheduleJob(job);
        }

        return job;
    }

    /**
     * Remove a cron job.
     */
    removeJob(id: string): boolean {
        this.unscheduleJob(id);

        // Cancel any in-progress isolated generation for this job
        const activeGen = this.activeIsolatedGenerations.get(id);
        if (activeGen) {
            // Send stop_generation to abort the running generation
            if (this.ws && this.ws.readyState === WebSocket.OPEN) {
                this.ws.send(
                    JSON.stringify({
                        type: 'stop_generation',
                        data: { threadId: activeGen.threadId },
                    })
                );
                console.log(`[CronService] Stopped active generation for deleted job "${id}" (thread: ${activeGen.threadId})`);
            }
            this.activeIsolatedGenerations.delete(id);
        }

        const sqlite = databaseService.getSqlite();
        if (!sqlite) return false;

        try {
            const result = sqlite.prepare('DELETE FROM cron_jobs WHERE id = ?').run(id);
            // Also delete run history
            sqlite.prepare('DELETE FROM cron_job_runs WHERE job_id = ?').run(id);
            return result.changes > 0;
        } catch {
            return false;
        }
    }

    /**
     * Enable/disable a job.
     */
    toggleJob(id: string, enabled: boolean): CronJobRecord | null {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return null;

        const now = new Date().toISOString();
        sqlite.prepare('UPDATE cron_jobs SET enabled = ?, updated_at = ? WHERE id = ?').run(enabled ? 1 : 0, now, id);

        const job = this.getJob(id);
        if (!job) return null;

        if (enabled) {
            this.scheduleJob(job);
        } else {
            this.unscheduleJob(id);
        }

        return job;
    }

    /**
     * Run a job immediately (regardless of schedule).
     */
    async runJobNow(id: string): Promise<void> {
        const job = this.getJob(id);
        if (!job) throw new Error(`Job ${id} not found`);
        await this.executeJob(job);
    }

    /**
     * Get run history for a job.
     */
    getJobRuns(jobId: string, limit = 20): CronJobRunRecord[] {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return [];

        try {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const rows = sqlite.prepare('SELECT * FROM cron_job_runs WHERE job_id = ? ORDER BY started_at DESC LIMIT ?').all(jobId, limit) as any[];

            return rows.map(row => ({
                id: row.id,
                jobId: row.job_id,
                startedAt: row.started_at,
                completedAt: row.completed_at,
                result: row.result,
                error: row.error,
            }));
        } catch {
            return [];
        }
    }
}
