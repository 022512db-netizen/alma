import Database from 'better-sqlite3';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { agyRecentConversations } from './agy-session';

const dirs: string[] = [];

function tmp(): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-agy-etest-'));
    dirs.push(dir);
    return dir;
}

afterEach(() => {
    for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

describe("agy's conversation index", () => {
    const id = '7b4b53b1-0bb4-4391-b86e-680cea68e587';

    it('reads the conversations with steps, and their folders, while agy has it open', () => {
        const root = tmp();
        const work = tmp();
        // agy keeps its index in WAL mode and holds it open while it runs.
        const agy = new Database(path.join(root, 'conversation_summaries.db'));
        try {
            agy.pragma('journal_mode = WAL');
            agy.exec(
                'CREATE TABLE conversation_summaries (conversation_id text, step_count integer NOT NULL DEFAULT 0, last_modified_time datetime NOT NULL, workspace_uris text NOT NULL)'
            );
            const add = agy.prepare('INSERT INTO conversation_summaries VALUES (?, ?, ?, ?)');
            add.run(id.toUpperCase(), 4, '2026-11-17 09:19:47.570789+00:00', JSON.stringify([`file://${work}`, 'https://example.com']));
            add.run('11111111-2222-3333-4444-555555555555', 0, '2026-11-17 09:19:47+00:00', '[]');
            add.run('not-a-conversation', 3, '2026-11-17 09:19:47+00:00', '[]');
            expect(agyRecentConversations([root])).toEqual([{ id, workspaces: [work], at: Date.parse('2026-11-17T09:19:47.570Z') }]);
        } finally {
            agy.close();
        }
    });

    it('has nothing where there is no index, or one of another shape', () => {
        expect(agyRecentConversations([tmp()])).toEqual([]);
        const root = tmp();
        const db = new Database(path.join(root, 'conversation_summaries.db'));
        db.exec('CREATE TABLE other (x text)');
        db.close();
        expect(agyRecentConversations([root])).toEqual([]);
    });
});
