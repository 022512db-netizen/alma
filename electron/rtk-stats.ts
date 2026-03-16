/**
 * RTK Stats — reads Alma's RTK tracking database to provide savings analytics.
 *
 * RTK stores per-command tracking in a SQLite database. Alma uses a separate
 * database (via RTK_DB_PATH) so only Alma's own tool-call savings are reported.
 */

import Database from 'better-sqlite3';
import { existsSync } from 'node:fs';
import { getRtkDbPath } from './tools/rtkBridge';

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

export interface RtkSummary {
    totalCommands: number;
    totalInputTokens: number;
    totalOutputTokens: number;
    totalSavedTokens: number;
    avgSavingsPct: number;
    totalTimeMs: number;
    avgTimeMs: number;
}

export interface RtkDayStats {
    date: string;
    commands: number;
    inputTokens: number;
    outputTokens: number;
    savedTokens: number;
    savingsPct: number;
    totalTimeMs: number;
}

export interface RtkCommandStats {
    command: string;
    count: number;
    savedTokens: number;
    avgSavingsPct: number;
    avgTimeMs: number;
}

export interface RtkRecentCommand {
    timestamp: string;
    originalCmd: string;
    rtkCmd: string;
    inputTokens: number;
    outputTokens: number;
    savedTokens: number;
    savingsPct: number;
    execTimeMs: number;
}

export interface RtkStatsResponse {
    available: boolean;
    summary: RtkSummary;
    daily: RtkDayStats[];
    byCommand: RtkCommandStats[];
    recent: RtkRecentCommand[];
}

// ---------------------------------------------------------------------------
// Database access
// ---------------------------------------------------------------------------

function openDb(): Database.Database | null {
    const dbPath = getRtkDbPath();
    if (!existsSync(dbPath)) return null;

    try {
        const db = new Database(dbPath, { readonly: true });
        return db;
    } catch (err) {
        console.error('[RTK Stats] Failed to open database:', err);
        return null;
    }
}

function hasCommandsTable(db: Database.Database): boolean {
    const row = db.prepare("SELECT name FROM sqlite_master WHERE type='table' AND name='commands'").get() as { name: string } | undefined;
    return !!row;
}

// ---------------------------------------------------------------------------
// Queries
// ---------------------------------------------------------------------------

export function getRtkStats(): RtkStatsResponse {
    const empty: RtkStatsResponse = {
        available: false,
        summary: {
            totalCommands: 0,
            totalInputTokens: 0,
            totalOutputTokens: 0,
            totalSavedTokens: 0,
            avgSavingsPct: 0,
            totalTimeMs: 0,
            avgTimeMs: 0,
        },
        daily: [],
        byCommand: [],
        recent: [],
    };

    const db = openDb();
    if (!db) return empty;

    try {
        if (!hasCommandsTable(db)) return empty;

        // Summary
        const summaryRow = db
            .prepare(
                `SELECT
                    COUNT(*) as total_commands,
                    COALESCE(SUM(input_tokens), 0) as total_input,
                    COALESCE(SUM(output_tokens), 0) as total_output,
                    COALESCE(SUM(saved_tokens), 0) as total_saved,
                    COALESCE(SUM(exec_time_ms), 0) as total_time
                FROM commands`
            )
            .get() as {
            total_commands: number;
            total_input: number;
            total_output: number;
            total_saved: number;
            total_time: number;
        };

        const totalCommands = summaryRow.total_commands;
        const summary: RtkSummary = {
            totalCommands,
            totalInputTokens: summaryRow.total_input,
            totalOutputTokens: summaryRow.total_output,
            totalSavedTokens: summaryRow.total_saved,
            avgSavingsPct: summaryRow.total_input > 0 ? (summaryRow.total_saved / summaryRow.total_input) * 100 : 0,
            totalTimeMs: summaryRow.total_time,
            avgTimeMs: totalCommands > 0 ? Math.round(summaryRow.total_time / totalCommands) : 0,
        };

        // Daily breakdown (last 30 days)
        const dailyRows = db
            .prepare(
                `SELECT
                    DATE(timestamp) as date,
                    COUNT(*) as commands,
                    SUM(input_tokens) as input_tokens,
                    SUM(output_tokens) as output_tokens,
                    SUM(saved_tokens) as saved_tokens,
                    SUM(exec_time_ms) as total_time
                FROM commands
                WHERE timestamp >= DATE('now', '-30 days')
                GROUP BY DATE(timestamp)
                ORDER BY date ASC`
            )
            .all() as {
            date: string;
            commands: number;
            input_tokens: number;
            output_tokens: number;
            saved_tokens: number;
            total_time: number;
        }[];

        const daily: RtkDayStats[] = dailyRows.map(r => ({
            date: r.date,
            commands: r.commands,
            inputTokens: r.input_tokens,
            outputTokens: r.output_tokens,
            savedTokens: r.saved_tokens,
            savingsPct: r.input_tokens > 0 ? (r.saved_tokens / r.input_tokens) * 100 : 0,
            totalTimeMs: r.total_time,
        }));

        // By command (top 10)
        const cmdRows = db
            .prepare(
                `SELECT
                    original_cmd as cmd,
                    COUNT(*) as cnt,
                    SUM(saved_tokens) as saved,
                    AVG(savings_pct) as avg_pct,
                    AVG(exec_time_ms) as avg_time
                FROM commands
                GROUP BY SUBSTR(original_cmd, 1, INSTR(original_cmd || ' ', ' ') - 1)
                ORDER BY saved DESC
                LIMIT 10`
            )
            .all() as {
            cmd: string;
            cnt: number;
            saved: number;
            avg_pct: number;
            avg_time: number;
        }[];

        const byCommand: RtkCommandStats[] = cmdRows.map(r => ({
            command: r.cmd.split(' ')[0],
            count: r.cnt,
            savedTokens: r.saved,
            avgSavingsPct: r.avg_pct,
            avgTimeMs: Math.round(r.avg_time),
        }));

        // Recent commands (last 20)
        const recentRows = db
            .prepare(
                `SELECT
                    timestamp, original_cmd, rtk_cmd,
                    input_tokens, output_tokens, saved_tokens,
                    savings_pct, exec_time_ms
                FROM commands
                ORDER BY timestamp DESC
                LIMIT 20`
            )
            .all() as {
            timestamp: string;
            original_cmd: string;
            rtk_cmd: string;
            input_tokens: number;
            output_tokens: number;
            saved_tokens: number;
            savings_pct: number;
            exec_time_ms: number;
        }[];

        const recent: RtkRecentCommand[] = recentRows.map(r => ({
            timestamp: r.timestamp,
            originalCmd: r.original_cmd,
            rtkCmd: r.rtk_cmd,
            inputTokens: r.input_tokens,
            outputTokens: r.output_tokens,
            savedTokens: r.saved_tokens,
            savingsPct: r.savings_pct,
            execTimeMs: r.exec_time_ms,
        }));

        return {
            available: true,
            summary,
            daily,
            byCommand,
            recent,
        };
    } finally {
        db.close();
    }
}
