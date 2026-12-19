import { beforeEach, describe, expect, it } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { DatabaseService } from './database-sqlite';

let db: DatabaseService;

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-stale-op-traces-etest-'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
});

const op = (id: string, startedAt: string, updatedAt: string, extra: Record<string, unknown> = {}) =>
    db.createAgentOpTrace({
        id,
        messageId: id.slice(3),
        threadId: 't',
        startedAt,
        createdAt: startedAt,
        updatedAt,
        ...extra,
    } as Parameters<DatabaseService['createAgentOpTrace']>[0]);

// Same rows and expectations as server-go/internal/startup's fixture.
describe('finalizeStaleAgentOpTraces', () => {
    it('stamps rows a previous process left running, and only those', () => {
        op('op_dead', '2026-12-16T08:00:00.000Z', '2026-12-16T08:00:01.500Z');
        op('op_err', '2026-12-18T08:27:16.820Z', '2026-12-18T08:27:18.020Z', {
            errorName: 'AI_APICallError',
            errorMessage: 'User not found. (HTTP 401)',
        });
        op('op_step', '2026-12-18T09:00:00.000Z', '2026-12-18T09:00:40.000Z', { turnEndReason: 'end_turn', turnEndReasonSource: 'step' });
        op('op_done', '2026-12-18T09:00:00.000Z', '2026-12-18T09:00:00.900Z', {
            status: 'completed',
            turnEndReason: 'stop',
            turnEndReasonSource: 'finish',
            durationMs: 900,
            endedAt: '2026-12-18T09:00:00.900Z',
        });
        op('op_live', '2026-12-19T10:00:00.000Z', '2026-12-19T10:00:01.000Z');

        expect(db.finalizeStaleAgentOpTraces('2026-12-19T00:00:00.000Z')).toBe(3);

        expect(db.getAgentOpTrace('op_dead')).toMatchObject({
            status: 'aborted',
            turnEndReason: 'unrecorded',
            turnEndReasonSource: 'abort',
            errorName: null,
            errorMessage: 'Interrupted (app restarted)',
            durationMs: 1500,
            endedAt: '2026-12-16T08:00:01.500Z',
        });
        expect(db.getAgentOpTrace('op_err')).toMatchObject({
            status: 'error',
            turnEndReasonSource: 'error',
            errorName: 'AI_APICallError',
            errorMessage: 'User not found. (HTTP 401)',
            durationMs: 1200,
        });
        expect(db.getAgentOpTrace('op_step')).toMatchObject({ status: 'aborted', turnEndReason: 'end_turn', turnEndReasonSource: 'step', durationMs: 40000 });
        expect(db.getAgentOpTrace('op_done')).toMatchObject({ status: 'completed', turnEndReasonSource: 'finish', durationMs: 900 });
        expect(db.getAgentOpTrace('op_live')?.status).toBe('running');

        // Idempotent.
        expect(db.finalizeStaleAgentOpTraces('2026-12-19T00:00:00.000Z')).toBe(0);
    });
});
