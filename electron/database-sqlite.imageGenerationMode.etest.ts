import { beforeEach, describe, expect, it } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { File } from 'node:buffer';

Object.defineProperty(globalThis, 'File', { value: File, configurable: true });

let db: import('./database-sqlite').DatabaseService;

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-image-mode-etest-'));
    const { DatabaseService } = await import('./database-sqlite');
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
});

describe('provider image generation mode persistence', () => {
    it('defaults to sync and stores provider and model overrides', () => {
        const provider = db.createProvider('Async Images', 'custom', 'secret', 'https://images.example/v1');
        expect(provider.imageGenerationMode).toBe('sync');

        expect(db.updateProvider(provider.id, { imageGenerationMode: 'async' })?.imageGenerationMode).toBe('async');
        db.updateProviderAvailableModels(provider.id, [
            { id: 'async-model', name: 'Async Model', imageGenerationMode: 'async' },
            { id: 'inherited-model', name: 'Inherited Model', imageGenerationMode: null },
        ]);

        expect(db.getProviderByIdFromDatabaseOnly(provider.id)).toMatchObject({
            imageGenerationMode: 'async',
            availableModels: [
                { id: 'async-model', imageGenerationMode: 'async' },
                { id: 'inherited-model', imageGenerationMode: null },
            ],
        });
    });
});
