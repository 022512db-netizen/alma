import { createRequire } from 'module';
import { describe, expect, it } from 'vitest';
import { clipTurnText, threadTurns, TURN_TEXT } from './threadTurns';

// node:sqlite (Node 22+) stands in for better-sqlite3, which is built for Electron.
type Db = { exec(sql: string): void; prepare(sql: string): { run(...p: unknown[]): unknown; all(...p: unknown[]): unknown[] }; close(): void };
const { DatabaseSync } = createRequire(import.meta.url)('node:sqlite') as { DatabaseSync: new (path: string) => Db };

function seed() {
    const db = new DatabaseSync(':memory:');
    db.exec(`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, message TEXT NOT NULL)`);
    const add = (id: string, role: string, parts: unknown[], thread = 't') =>
        db.prepare('INSERT INTO chat_messages (id, thread_id, message) VALUES (?, ?, ?)').run(id, thread, JSON.stringify({ id, role, parts }));
    const text = (t: string) => ({ type: 'text', text: t });
    add('u1', 'user', [text('first')]);
    add('a1', 'assistant', [text('reply')]);
    add('u2', 'user', [text('look at this'), { type: 'file', url: 'x.png' }, text('and this')]);
    add('a2', 'assistant', [text('ok')]);
    add('u2b', 'user', [text('an edit not on the path')]);
    add('u3', 'user', [{ type: 'file', url: 'y.png' }]);
    add('s1', 'user', [text('a subagent prompt')]);
    add('o1', 'user', [text('another thread')], 'other');
    db.prepare('INSERT INTO chat_messages (id, thread_id, message) VALUES (?, ?, ?)').run('bad', 't', 'not json');
    return db;
}

describe('threadTurns', () => {
    it("lists the user messages on the active path in its order, with their text parts' text", () => {
        const db = seed();
        expect(threadTurns(db, 't', ['u1', 'a1', 'u2', 'a2', 'u3', 'bad'])).toEqual([
            { id: 'u1', text: 'first' },
            { id: 'u2', text: 'look at this\n\nand this' },
            { id: 'u3', text: '' },
        ]);
        db.close();
    });

    it('takes no path, an empty one or an id twice as the path says', () => {
        const db = seed();
        expect(threadTurns(db, 't', undefined)).toEqual([]);
        expect(threadTurns(db, 't', [])).toEqual([]);
        expect(threadTurns(db, 't', ['u1', 7, 'u1', 'o1'])).toEqual([{ id: 'u1', text: 'first' }]);
        db.close();
    });

    it('clips long text by characters, never inside one', () => {
        expect(clipTurnText('short')).toBe('short');
        const long = '😀'.repeat(TURN_TEXT + 5);
        const clipped = clipTurnText(long);
        expect(Array.from(clipped)).toHaveLength(TURN_TEXT);
        expect(clipped).toBe('😀'.repeat(TURN_TEXT));
    });
});
