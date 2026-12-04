// Every message the user sent on a thread's active path, oldest first:
//
//   GET /api/threads/:id/turns   { turns: [{ id, text }] }
//
// A long thread opens with its latest page (threadWindow.ts), so a client
// that numbers the conversation's turns from what it holds (the desktop's
// message rail) left out every earlier one and counted wrong. This lists
// them all without loading the messages: one query takes each user row's
// id and the text of its text parts, and the path orders them. The text is
// clipped to TURN_TEXT characters (code points), enough for a preview.
// server-go/internal/threadshttp/turns.go mirrors it.

export const TURN_TEXT = 400;

export interface ThreadTurn {
    id: string;
    text: string;
}

interface TurnsDb {
    prepare(sql: string): { all(...params: unknown[]): unknown[] };
}

// The user rows of a thread with their text parts joined as the clients
// join them (a blank line between parts). Rows whose message is not JSON
// are left out, as they are no message to show.
export const THREAD_TURNS_SQL = `SELECT m.id AS id,
    (SELECT group_concat(json_extract(p.value, '$.text'), char(10) || char(10))
       FROM json_each(m.message, '$.parts') p
      WHERE json_extract(p.value, '$.type') = 'text') AS text
  FROM chat_messages m
 WHERE m.thread_id = ? AND json_valid(m.message) AND json_extract(m.message, '$.role') = 'user'`;

export function clipTurnText(text: string): string {
    if (text.length <= TURN_TEXT) return text;
    let out = '';
    let n = 0;
    for (const ch of text) {
        if (n++ === TURN_TEXT) break;
        out += ch;
    }
    return out;
}

/** The user messages on `activePath` (the thread's metadata.activePath), in its order. */
export function threadTurns(db: TurnsDb, threadId: string, activePath: unknown): ThreadTurn[] {
    if (!Array.isArray(activePath) || activePath.length === 0) return [];
    const rows = db.prepare(THREAD_TURNS_SQL).all(threadId) as { id: string; text: string | null }[];
    const text = new Map(rows.map(r => [r.id, r.text ?? '']));
    const out: ThreadTurn[] = [];
    for (const id of activePath) {
        if (typeof id !== 'string') continue;
        const t = text.get(id);
        if (t === undefined) continue;
        text.delete(id); // a path never holds an id twice; if it does, once
        out.push({ id, text: clipTurnText(t) });
    }
    return out;
}
