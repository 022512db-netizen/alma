// The Node side of sqlitevec's interop tests: better-sqlite3 + npm
// sqlite-vec, opened and written the way electron/database-sqlite.ts and
// electron/memory-service.ts do it.
//
//   node node_vec.cjs <node_modules> create <db> <dims>
//   node node_vec.cjs <node_modules> insert <db> <id> <json vector>
//   node node_vec.cjs <node_modules> knn <db> <json vector> <limit>
//   node node_vec.cjs <node_modules> get <db> <id>
//   node node_vec.cjs <node_modules> scores <db> <json vector>
//   node node_vec.cjs <node_modules> hammer <db> <prefix> <n> <dims>
//
// Output is one JSON line.
'use strict';
const path = require('path');
const [nm, cmd, file, ...args] = process.argv.slice(2);
const Database = require(path.join(nm, 'better-sqlite3'));
const sqliteVec = require(path.join(nm, 'sqlite-vec'));

const db = new Database(file);
db.pragma('journal_mode = WAL');
db.pragma('busy_timeout = 5000');
db.pragma('foreign_keys = ON');
db.pragma('synchronous = NORMAL');
db.loadExtension(sqliteVec.getLoadablePath());

function insert(id, json) {
    // memory-service.ts addMemory: the vector goes in as JSON text.
    db.prepare('INSERT INTO memories (id, content, metadata, created_at, updated_at) VALUES (?, ?, ?, ?, ?)')
        .run(id, 'content ' + id, '{}', '2026-11-08T00:00:00.000Z', '2026-11-08T00:00:00.000Z');
    db.exec(`INSERT INTO memory_embeddings (memory_id, embedding) VALUES ('${id}', '${json}')`);
}

let out;
switch (cmd) {
    case 'create':
        db.exec(`CREATE TABLE IF NOT EXISTS memories (
            id TEXT PRIMARY KEY, content TEXT NOT NULL, metadata TEXT NOT NULL,
            thread_id TEXT, message_id TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`);
        db.exec(`CREATE VIRTUAL TABLE IF NOT EXISTS memory_embeddings USING vec0(
            memory_id TEXT PRIMARY KEY,
            embedding FLOAT[${Number(args[0])}])`);
        out = { vec_version: db.prepare('SELECT vec_version() v').get().v, sqlite_version: db.prepare('SELECT sqlite_version() v').get().v };
        break;
    case 'insert':
        insert(args[0], args[1]);
        out = { ok: true };
        break;
    case 'knn':
        // memory-service.ts searchMemories.
        out = db.prepare(`SELECT memory_id, 1 - vec_distance_cosine(embedding, ?) as score
            FROM memory_embeddings WHERE score >= ? ORDER BY score DESC LIMIT ?`).all(args[0], 0, Number(args[1]));
        break;
    case 'scores':
        // Every row's score, unfiltered, in memory_id order.
        out = db.prepare(`SELECT memory_id, 1 - vec_distance_cosine(embedding, ?) as score
            FROM memory_embeddings ORDER BY memory_id`).all(args[0]);
        break;
    case 'get': {
        const r = db.prepare('SELECT memory_id, embedding FROM memory_embeddings WHERE memory_id = ?').get(args[0]);
        out = r ? { memory_id: r.memory_id, embedding: Array.from(new Float32Array(r.embedding.buffer, r.embedding.byteOffset, r.embedding.byteLength / 4)) } : null;
        break;
    }
    case 'hammer': {
        const [prefix, n, dims] = [args[0], Number(args[1]), Number(args[2])];
        for (let i = 0; i < n; i++) {
            const v = Array.from({ length: dims }, (_, j) => (i + 1) * (j + 1) / 100);
            db.transaction(() => insert(`${prefix}${i}`, JSON.stringify(v)))();
        }
        out = { ok: true };
        break;
    }
    default:
        throw new Error('unknown command ' + cmd);
}
db.close();
process.stdout.write(JSON.stringify(out) + '\n');
