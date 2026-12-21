import { afterAll, describe, expect, it, vi } from 'vitest';
import * as fs from 'fs';

// Vitest hoists vi.hoisted() above static imports, so node builtins must be imported inside it.
const home = await vi.hoisted(async () => {
    const nodeFs = await import('fs');
    const nodeOs = await import('os');
    const nodePath = await import('path');
    return nodeFs.mkdtempSync(nodePath.join(nodeOs.tmpdir(), 'alma-relay-setup-skill-'));
});
vi.mock('../../../headless/electron-shim', () => ({ app: { getPath: () => home, getAppPath: () => home, isPackaged: false } }));

import { skillsManager } from '../../skillsManager';

describe('bundled relay-setup skill', () => {
    afterAll(() => fs.rmSync(home, { recursive: true, force: true }));

    it('is discovered by skillsManager as an enabled bundled skill with authoritative deployment and wiring steps', async () => {
        skillsManager.setDisabledFoldersSource(() => []);
        const skills = await skillsManager.refresh();
        const skill = skills.find(s => s.name === 'relay-setup');

        expect(skill).toBeDefined();
        expect(skill?.source).toBe('bundled');
        expect(skill?.enabled).toBe(true);
        expect(skill?.content).toContain('https://github.com/yetone/alma-relay');
        expect(skill?.content).toContain('wrangler deploy');
        expect(skill?.content).toContain('docker compose up -d');
        expect(skill?.content).toContain('/healthz');
        expect(skill?.content).toContain('/api/mobile-relay/enable');
        expect(skill?.content).toContain('/api/mobile-relay/probe');
        expect(skill?.content).toContain('RELAY_REGISTRATION_KEY');
    });
});
