import Database from 'better-sqlite3';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { deleteSessionRecord, hasSessionRecord, safeSessionId, sessionRecordPaths } from './delete-chat';

const ID = '0b3f6a5e-1c2d-4e5f-8a9b-0c1d2e3f4a5b';
const OTHER = '9f8e7d6c-5b4a-4392-8170-6f5e4d3c2b1a';

let home: string;
const put = (rel: string, body = 'x') => {
    const p = path.join(home, rel);
    fs.mkdirSync(path.dirname(p), { recursive: true });
    fs.writeFileSync(p, body);
    return p;
};
const exists = (rel: string) => fs.existsSync(path.join(home, rel));
const places = () => ({ claude: [path.join(home, '.claude')], agy: [path.join(home, '.gemini', 'antigravity-cli')], home });

beforeEach(() => {
    home = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-delchat-'));
});
afterEach(() => {
    fs.rmSync(home, { recursive: true, force: true });
});

describe('deleting a chat session record', () => {
    it('knows which agents keep one it may delete', () => {
        expect(['claude', 'agy', 'pi', 'omp'].every(hasSessionRecord)).toBe(true);
        expect(hasSessionRecord('codex')).toBe(false);
        expect(hasSessionRecord(null)).toBe(false);
        expect(safeSessionId(ID)).toBe(true);
        expect(safeSessionId('../etc')).toBe(false);
        expect(safeSessionId('a/b/c/d/e')).toBe(false);
        expect(safeSessionId('*')).toBe(false);
    });

    it("removes exactly that Claude Code session's files", () => {
        put(`.claude/projects/-Users-me-app/${ID}.jsonl`);
        put(`.claude/projects/-Users-me-app/${ID}/subagents/agent-1.jsonl`);
        put(`.claude/projects/-Users-me-other/${OTHER}.jsonl`);
        put(`.claude/projects/-Users-me-app/${OTHER}.jsonl`);
        put(`.claude/file-history/${ID}/a@v1`);
        put(`.claude/session-env/${ID}/env`);
        put(`.claude/todos/${ID}-agent-${ID}.json`);
        put(`.claude/todos/${OTHER}-agent-${OTHER}.json`);
        const removed = deleteSessionRecord('claude', ID, places());
        expect(removed).toHaveLength(5);
        expect(exists(`.claude/projects/-Users-me-app/${ID}.jsonl`)).toBe(false);
        expect(exists(`.claude/projects/-Users-me-app/${ID}`)).toBe(false);
        expect(exists(`.claude/file-history/${ID}`)).toBe(false);
        expect(exists(`.claude/todos/${ID}-agent-${ID}.json`)).toBe(false);
        expect(exists(`.claude/projects/-Users-me-app/${OTHER}.jsonl`)).toBe(true);
        expect(exists(`.claude/projects/-Users-me-other/${OTHER}.jsonl`)).toBe(true);
        expect(exists(`.claude/todos/${OTHER}-agent-${OTHER}.json`)).toBe(true);
    });

    it("removes an agy conversation's files and its index row", () => {
        const dir = '.gemini/antigravity-cli';
        put(`${dir}/conversations/${ID}.db`);
        put(`${dir}/conversations/${ID}.db-wal`);
        put(`${dir}/implicit/${ID}.pb`);
        put(`${dir}/brain/${ID}/.system_generated/logs/overview.txt`);
        put(`${dir}/conversations/${OTHER}.db`);
        const db = new Database(path.join(home, dir, 'conversation_summaries.db'));
        db.exec('CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, title text)');
        db.prepare('INSERT INTO conversation_summaries VALUES (?, ?), (?, ?)').run(ID, 'a', OTHER, 'b');
        db.close();
        expect(deleteSessionRecord('agy', ID, places())).toHaveLength(4);
        expect(exists(`${dir}/brain/${ID}`)).toBe(false);
        expect(exists(`${dir}/conversations/${OTHER}.db`)).toBe(true);
        const left = new Database(path.join(home, dir, 'conversation_summaries.db'));
        expect(left.prepare('SELECT conversation_id FROM conversation_summaries').all()).toEqual([{ conversation_id: OTHER }]);
        left.close();
    });

    it("removes a pi session by id or by its file, and only under pi's folders", () => {
        const a = put(`.pi/agent/sessions/--Users-me-app--/2026-12-07T10-00-00-000Z_${ID}.jsonl`);
        put(`.pi/agent/sessions/--Users-me-app--/2026-12-07T11-00-00-000Z_${OTHER}.jsonl`);
        expect(sessionRecordPaths('pi', ID, places())).toEqual([a]);
        const b = put(`.omp/agent/sessions/x/2026_${OTHER}.jsonl`);
        expect(sessionRecordPaths('omp', b, places())).toEqual([b]);
        const outside = put(`notes/${ID}.jsonl`);
        expect(sessionRecordPaths('pi', outside, places())).toEqual([]);
        expect(sessionRecordPaths('pi', path.join(home, '.pi/agent/sessions/../../../notes', `${ID}.jsonl`), places())).toEqual([]);
        deleteSessionRecord('pi', ID, places());
        expect(fs.existsSync(a)).toBe(false);
        expect(fs.existsSync(outside)).toBe(true);
    });

    it('touches nothing for an id that could reach outside', () => {
        put('.claude/projects/p/secret.jsonl');
        expect(sessionRecordPaths('claude', '..', places())).toEqual([]);
        expect(sessionRecordPaths('agy', '../../x', places())).toEqual([]);
    });
});
