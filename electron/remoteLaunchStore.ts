/**
 * `remoteLaunch` read/written straight from the settings row, without
 * `databaseService.initialize()`: a client-only computer must decide what to
 * open before (and instead of) starting its own Alma backend. Once the backend
 * runs, main goes through APIServer.patchRemoteLaunch instead (settings lock).
 */
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { patchRemoteLaunchJson, type RemoteLaunchSettings } from './remoteLaunch';

const _require = createRequire(import.meta.url);

type Row = { settings_data: string } | undefined;
interface Sqlite {
    prepare(sql: string): { get(...args: unknown[]): unknown; run(...args: unknown[]): unknown };
    pragma(sql: string): unknown;
    close(): void;
}

export function settingsDbPath(userData: string): string {
    return path.join(userData, 'chat_threads.db');
}

function openDb(dbPath: string, readonly: boolean): Sqlite | null {
    if (!fs.existsSync(dbPath)) return null;
    const Database = _require('better-sqlite3') as new (file: string, opts: { readonly: boolean; fileMustExist: boolean }) => Sqlite;
    const db = new Database(dbPath, { readonly, fileMustExist: true });
    db.pragma('busy_timeout = 3000');
    return db;
}

/** The stored settings JSON, or null (fresh install, no table yet, or a locked file). */
export function readSettingsJsonDirect(dbPath: string): string | null {
    let db: Sqlite | null = null;
    try {
        db = openDb(dbPath, true);
        const row = db?.prepare("SELECT settings_data FROM app_settings WHERE id = 'default'").get() as Row;
        return row?.settings_data ?? null;
    } catch (error) {
        console.warn('[RemoteLaunch] Could not read settings:', error);
        return null;
    } finally {
        db?.close();
    }
}

/** Only an existing settings row is patched; a computer that never ran Alma locally has nothing to keep. */
export function patchRemoteLaunchDirect(dbPath: string, patch: Partial<RemoteLaunchSettings>): boolean {
    let db: Sqlite | null = null;
    try {
        db = openDb(dbPath, false);
        if (!db) return false;
        const row = db.prepare("SELECT settings_data FROM app_settings WHERE id = 'default'").get() as Row;
        if (!row) return false;
        db.prepare("UPDATE app_settings SET settings_data = ?, updated_at = ? WHERE id = 'default'").run(
            patchRemoteLaunchJson(row.settings_data, patch),
            new Date().toISOString()
        );
        return true;
    } catch (error) {
        console.warn('[RemoteLaunch] Could not save launch settings:', error);
        return false;
    } finally {
        db?.close();
    }
}
