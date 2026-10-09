import { beforeEach, describe, expect, it } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { File } from 'node:buffer';

Object.defineProperty(globalThis, 'File', { value: File, configurable: true });

/**
 * `providers.models` holds plain id strings, but the launch-time available_models
 * migration read each one as `{ id, name }`. Every launch it saw `undefined` as a
 * missing id and wrote `{ isManual: true }` into available_models; mapping that
 * id-less entry made GET /api/providers 500 for ACP providers, so Settings showed
 * no providers and the tool/vision model selects spun forever (Discord: doubl4door, Nanka).
 */

let db: import('./database-sqlite').DatabaseService;
const sqlite = () => (db as unknown as { sqlite: import('better-sqlite3').Database }).sqlite;
const migrate = () => (db as unknown as { migrateProviderAvailableModels(): void }).migrateProviderAvailableModels();
const storedAvailable = (id: string) =>
    JSON.parse((sqlite().prepare('SELECT available_models FROM providers WHERE id = ?').get(id) as { available_models: string }).available_models);

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-provider-models-etest-'));
    const { DatabaseService } = await import('./database-sqlite');
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
});

describe('provider available_models launch migration', () => {
    it('reads enabled model ids as ids and never writes an id-less entry', () => {
        const provider = db.createProvider('Gemini ACP', 'acp', '', '');
        sqlite()
            .prepare('UPDATE providers SET models = ?, available_models = ? WHERE id = ?')
            .run(JSON.stringify(['Gemini 3.8 Flash', 'enabled-only']), JSON.stringify([{ id: 'Gemini 3.8 Flash', name: 'Gemini 3.8 Flash' }]), provider.id);

        migrate();
        migrate();

        expect(storedAvailable(provider.id)).toEqual([
            { id: 'Gemini 3.8 Flash', name: 'Gemini 3.8 Flash' },
            { id: 'enabled-only', name: 'enabled-only', isManual: true },
        ]);
    });

    it('heals the id-less entry an earlier launch left behind', () => {
        const provider = db.createProvider('Gemini ACP', 'acp', '', '');
        sqlite()
            .prepare('UPDATE providers SET models = ?, available_models = ? WHERE id = ?')
            .run(JSON.stringify(['Gemini 3.8 Flash']), JSON.stringify([{ id: 'Gemini 3.8 Flash', name: 'Gemini 3.8 Flash' }, { isManual: true }]), provider.id);

        migrate();

        expect(storedAvailable(provider.id)).toEqual([{ id: 'Gemini 3.8 Flash', name: 'Gemini 3.8 Flash' }]);
    });
});
