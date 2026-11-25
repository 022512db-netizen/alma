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

    // Discord fengweilin: an Android phone was listed, and pushed through
    // APNs, as 'ios' because the reader dropped the platform column.
    it('reads back each row\'s platform, and an FCM-only token as android', async () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-push-platform-etest-'));
        const db = new DatabaseService();
        (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
        await db.initialize();
        const fcm = 'cXyZ12_-:APA91b' + 'Ab9'.repeat(45);
        const base = { environment: 'production' as const, deviceId: null, deviceName: null, appVersion: null };
        db.upsertMobilePushDevice({ ...base, token: fcm, platform: 'android', createdAt: '2026-11-01T00:00:00.000Z', updatedAt: '2026-11-01T00:00:00.000Z' });
        db.upsertMobilePushDevice({ ...base, token: 'a'.repeat(64), platform: 'ios', createdAt: '2026-11-02T00:00:00.000Z', updatedAt: '2026-11-02T00:00:00.000Z' });
        // A row stored as 'ios' (the column default) with an FCM token.
        db.upsertMobilePushDevice({ ...base, token: fcm + 'Z', platform: 'ios', createdAt: '2026-11-03T00:00:00.000Z', updatedAt: '2026-11-03T00:00:00.000Z' });
        expect(db.listMobilePushDevices().map(r => r.platform)).toEqual(['android', 'ios', 'android']);
    });
});
