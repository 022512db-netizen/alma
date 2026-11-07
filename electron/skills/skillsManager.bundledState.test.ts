import { afterAll, describe, expect, it, vi } from 'vitest';
import * as fs from 'fs';

const home = await vi.hoisted(async () => {
    const nodeFs = await import('fs');
    const nodeOs = await import('os');
    const nodePath = await import('path');
    return nodeFs.mkdtempSync(nodePath.join(nodeOs.tmpdir(), 'alma-skill-bundled-state-'));
});
vi.mock('electron', () => ({ app: { getPath: () => home, getAppPath: () => home, isPackaged: false } }));

import { skillsManager, type SkillDBState } from './skillsManager';

describe('bundled skill enabled state', () => {
    afterAll(() => fs.rmSync(home, { recursive: true, force: true }));

    it('keeps a bundled skill off after the app comes back from a different path (AppImage remount)', async () => {
        const states = new Map<string, SkillDBState>();
        skillsManager.setDisabledFoldersSource(() => []);
        skillsManager.setDBCallbacks(
            async () => [...states.values()],
            async state => {
                states.set(state.id, { ...state });
            }
        );

        // The user turned web-fetch and web-search off while the AppImage was
        // mounted at an earlier /tmp/.mount_* path (the id hashes that path).
        states.set('old-fetch', {
            id: 'old-fetch',
            path: '/tmp/.mount_AlmaAb12Cd/resources/bundled-skills/web-fetch',
            enabled: false,
            sortOrder: 3,
            updatedAt: '2026-11-01T00:00:00.000Z',
        });
        states.set('old-search', {
            id: 'old-search',
            path: '/tmp/.mount_AlmaAb12Cd/resources/bundled-skills/web-search',
            enabled: false,
            sortOrder: 4,
            updatedAt: '2026-11-01T00:00:00.000Z',
        });
        // An even older launch had web-search on; the newest choice wins.
        states.set('older-search', {
            id: 'older-search',
            path: '/tmp/.mount_AlmaZz99Yy/resources/bundled-skills/web-search',
            enabled: true,
            sortOrder: 4,
            updatedAt: '2026-10-01T00:00:00.000Z',
        });

        const skills = await skillsManager.refresh();
        const byName = (name: string) => skills.find(s => s.name === name)!;
        expect(byName('web-fetch').source).toBe('bundled');
        expect(byName('web-fetch').enabled).toBe(false);
        expect(byName('web-search').enabled).toBe(false);
        expect(byName('web-fetch').sortOrder).toBe(3);
        // Untouched bundled skills still default to on.
        expect(skills.find(s => s.source === 'bundled' && !['web-fetch', 'web-search'].includes(s.name))?.enabled).toBe(true);

        // Turning it back on in this launch is saved and honoured on the next remount.
        await skillsManager.updateSkillEnabled(byName('web-fetch').id, true);
        // Next launch: every saved id now belongs to a path that no longer exists.
        const saved = [...states.values()];
        states.clear();
        saved.forEach((state, i) => states.set(`stale-${i}`, { ...state, id: `stale-${i}` }));
        const reloaded = await skillsManager.refresh();
        expect(reloaded.find(s => s.name === 'web-fetch')!.enabled).toBe(true);
    });
});
