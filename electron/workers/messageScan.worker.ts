/**
 * Whole-table chat_messages scans, off the main thread.
 *
 * A LIKE over every message, or a predicate on a column stored after the large
 * `message` column, reads every row's overflow chain: 1–4 s on a 900 MB
 * profile. On the main thread that froze the app (better-sqlite3 is
 * synchronous); split into rowid ranges, a single range of large rows still
 * took 300–700 ms. Here the scan runs on its own read-only connection (WAL
 * lets it read alongside the main connection) and only the result goes back.
 *
 * The scans are a fixed set; the worker never runs SQL it is sent.
 */
import { parentPort, workerData } from 'node:worker_threads';
import { createRequire } from 'node:module';

export type MessageScanName = 'legacyBase64Images' | 'nullMessageFields';

const SCANS: Record<MessageScanName, string> = {
    // Message ids whose JSON still embeds a base64 image (see runLegacyImageMigrationOnce).
    legacyBase64Images: `SELECT id AS v FROM chat_messages WHERE message LIKE '%;base64,%' OR message LIKE '%"image_base64"%' ORDER BY rowid`,
    // Rowids an old cron bug left with NULL metadata or updated_at.
    nullMessageFields: `SELECT rowid AS v FROM chat_messages WHERE metadata IS NULL OR updated_at IS NULL`,
};

const { dbPath, scan } = workerData as { dbPath: string; scan: MessageScanName };

try {
    const sql = SCANS[scan];
    if (!sql) throw new Error(`unknown scan: ${scan}`);
    const Database = createRequire(import.meta.url)('better-sqlite3');
    const db = new Database(dbPath, { readonly: true, fileMustExist: true });
    try {
        db.pragma('busy_timeout = 5000');
        const values = (db.prepare(sql).all() as Array<{ v: string | number }>).map(r => r.v);
        parentPort?.postMessage({ ok: true, values });
    } finally {
        db.close();
    }
} catch (err) {
    parentPort?.postMessage({ ok: false, error: err instanceof Error ? err.message : String(err) });
}
