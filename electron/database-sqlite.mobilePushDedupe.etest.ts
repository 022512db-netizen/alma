import { describe, expect, it } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import Database from 'better-sqlite3';
import { DatabaseService } from './database-sqlite';

describe('mobile_push_devices migration', () => {
    it('adds device_id and merges legacy duplicates of one phone, keeping the most recently seen', async () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-push-dedupe-etest-'));
        const dbPath = path.join(dir, 'test.db');
        // A database from before device ids: one phone, three tokens.
        const legacy = new Database(dbPath);
        legacy.exec(`
            CREATE TABLE mobile_push_devices (
                token TEXT PRIMARY KEY,
                platform TEXT NOT NULL DEFAULT 'ios',
                environment TEXT NOT NULL DEFAULT 'production',
                device_name TEXT,
                app_version TEXT,
                created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL
            )
        `);
        const insert = legacy.prepare('INSERT INTO mobile_push_devices (token, device_name, created_at, updated_at) VALUES (?, ?, ?, ?)');
        insert.run('a'.repeat(64), 'iPhone', '2026-09-01T00:00:00.000Z', '2026-09-01T00:00:00.000Z');
        insert.run('b'.repeat(64), 'iPhone', '2026-09-05T00:00:00.000Z', '2026-09-10T00:00:00.000Z');
        insert.run('c'.repeat(64), 'iPad', '2026-09-02T00:00:00.000Z', '2026-09-02T00:00:00.000Z');
        insert.run('d'.repeat(64), null, '2026-09-03T00:00:00.000Z', '2026-09-03T00:00:00.000Z');
        legacy.close();

        const db = new DatabaseService();
        (db as unknown as { dbPath: string }).dbPath = dbPath;
        await db.initialize();

        const rows = db.listMobilePushDevices();
        expect(rows.map(r => r.token).sort()).toEqual(['b'.repeat(64), 'c'.repeat(64), 'd'.repeat(64)]);
        expect(rows.every(r => r.deviceId === null)).toBe(true);

        db.upsertMobilePushDevice({ ...rows[0], deviceId: '11111111-1111-4111-8111-111111111111' });
        expect(db.listMobilePushDevices().find(r => r.token === rows[0].token)?.deviceId).toBe('11111111-1111-4111-8111-111111111111');

        db.addRevokedMobileDevice('device:x', 'iPhone');
        db.addRevokedMobileDevice('device:x', 'iPhone');
        expect(db.listRevokedMobileDevices()).toEqual(['device:x']);
    });
});
