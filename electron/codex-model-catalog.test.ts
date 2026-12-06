import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { codexCatalogPath, codexFastModelIds, isCodexAcpCommand, withCodexCatalogFast } from './codex-model-catalog';

function catalog(models: unknown): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'codex-cat-'));
    const file = path.join(dir, 'models_cache.json');
    fs.writeFileSync(file, JSON.stringify({ fetched_at: '2026-12-06T00:00:00Z', models }));
    return file;
}

describe('codex model catalog', () => {
    it('reads the models Codex gives a fast tier', () => {
        const file = catalog([
            { slug: 'gpt-6.2-sol', additional_speed_tiers: ['fast', 'ultrafast'], service_tiers: [{ id: 'priority' }, { id: 'ultrafast' }] },
            { slug: 'gpt-6.2-astra', service_tiers: [{ id: 'priority' }] },
            { slug: 'codex-mini', additional_speed_tiers: [] },
            { display_name: 'no slug', additional_speed_tiers: ['fast'] },
        ]);
        expect([...codexFastModelIds(file)].sort()).toEqual(['gpt-6.2-astra', 'gpt-6.2-sol']);
    });

    it('is empty without a readable catalog', () => {
        expect(codexFastModelIds('/nonexistent/models_cache.json').size).toBe(0);
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'codex-cat-'));
        fs.writeFileSync(path.join(dir, 'bad.json'), '{');
        expect(codexFastModelIds(path.join(dir, 'bad.json')).size).toBe(0);
    });

    it('follows CODEX_HOME', () => {
        expect(codexCatalogPath({ CODEX_HOME: '/x/codex' })).toBe(path.join('/x/codex', 'models_cache.json'));
        expect(codexCatalogPath({})).toBe(path.join(os.homedir(), '.codex', 'models_cache.json'));
    });

    it('knows a Codex adapter', () => {
        expect(isCodexAcpCommand('codex-acp')).toBe(true);
        expect(isCodexAcpCommand('npx', ['-y', '@agentclientprotocol/codex-acp@latest'])).toBe(true);
        expect(isCodexAcpCommand('claude-code-acp')).toBe(false);
        expect(isCodexAcpCommand(undefined)).toBe(false);
    });

    it('marks Fast only where nothing is known yet', () => {
        const fast = new Set(['gpt-6.2-sol', 'gpt-6.1-sol', 'gpt-6-sol']);
        const models = [
            { id: 'gpt-6.2-sol', capabilities: { streaming: true } },
            // ran a turn: the live session's answer stands, even without Fast
            { id: 'gpt-6.1-sol', capabilities: { acpEffortLevels: ['low', 'high'] } },
            { id: 'gpt-6-sol', capabilities: { acpFastMode: true } },
            { id: 'other', capabilities: {} },
        ];
        const next = withCodexCatalogFast(models, fast)!;
        expect(next[0].capabilities).toEqual({ streaming: true, acpFastMode: true });
        expect(next[1]).toBe(models[1]);
        expect(next[2]).toBe(models[2]);
        expect(next[3]).toBe(models[3]);
        expect(withCodexCatalogFast(next, fast)).toBeNull();
        expect(withCodexCatalogFast(models, new Set())).toBeNull();
    });
});
