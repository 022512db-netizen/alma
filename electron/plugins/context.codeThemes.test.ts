import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

// G372: a theme a plugin's code registers while it activates is kept as
// data for Go's report and does not make the plugin live; one registered
// later, or one that is not plain strings, still does.
describe('plugin code themes', () => {
    let dir = '';
    let ctx: typeof import('./context');
    beforeAll(async () => {
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-codethemes-'));
        process.env.ALMA_USER_DATA_DIR = dir;
        ctx = await import('./context');
    });
    afterAll(() => {
        fs.rmSync(dir, { recursive: true, force: true });
    });

    const make = (id: string) =>
        ctx.createPluginContext({
            plugin: { id, name: id, author: 'Ann', manifest: { id, name: id } } as never,
            checkPermission: () => true,
            getSettings: () => ({}),
            saveSettings: async () => {},
        } as never);

    it('keeps the activation themes as data', () => {
        const c = make('g372-a');
        ctx.setPluginActivating('g372-a', true);
        c.ui.theme.register({ name: 'night', displayName: 'Night', type: 'dark', colors: { background: '#0a0a0a' } as never, description: 'Late' });
        ctx.setPluginActivating('g372-a', false);
        expect(ctx.pluginLiveUsesOf('g372-a')).toEqual([]);
        expect(JSON.stringify(ctx.pluginCodeThemesOf('g372-a'))).toBe(
            '[{"name":"night","displayName":"Night","type":"dark","colors":{"background":"#0a0a0a"},"description":"Late"}]'
        );
        c.ui.theme.register({ name: 'later', displayName: 'Later', type: 'light', colors: {} as never });
        expect(ctx.pluginLiveUsesOf('g372-a')).toEqual(['ui.theme.register']);
    });

    it('counts a theme that is not plain strings', () => {
        const c = make('g372-b');
        ctx.setPluginActivating('g372-b', true);
        c.ui.theme.register({ name: 'odd', displayName: 'Odd', type: 'dark', colors: { background: 1 } as never });
        ctx.setPluginActivating('g372-b', false);
        expect(ctx.pluginLiveUsesOf('g372-b')).toEqual(['ui.theme.register']);
        expect(ctx.pluginCodeThemesOf('g372-b')).toEqual([]);
    });
});
