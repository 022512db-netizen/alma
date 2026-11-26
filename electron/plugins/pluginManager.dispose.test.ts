import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../headless/electron-shim', () => ({
    app: { getPath: () => '/tmp/alma-plugin-manager-test', getVersion: () => '0.0.0-test', on: vi.fn() },
    ipcMain: { handle: vi.fn(), on: vi.fn() },
    BrowserWindow: { getAllWindows: () => [] },
    safeStorage: { isEncryptionAvailable: () => false },
    shell: { openExternal: vi.fn() },
    dialog: {},
    nativeTheme: { on: vi.fn(), shouldUseDarkColors: false },
}));

vi.mock('../network', () => ({ networkFetch: vi.fn() }));
vi.mock('../bunPath', () => ({ resolveBunPath: vi.fn(() => 'bun') }));

import { pluginManager } from './pluginManager';
import { pluginHooks } from './hooks';
import type { PluginActivation, PluginInfo } from './types';

/**
 * `PluginActivation.dispose()` may return a Promise. Deactivation (disable,
 * reload, update, uninstall) must await it — bounded — so a plugin can flush
 * pending writes before its hooks are torn down and its files removed.
 */
describe('deactivatePlugin awaits async dispose()', () => {
    const id = 'test.async-dispose';
    // Reach into the manager's private maps: activation normally requires a
    // real plugin bundle on disk, which is not what these tests are about.
    const internals = pluginManager as unknown as {
        plugins: Map<string, PluginInfo>;
        activePlugins: Map<string, PluginActivation>;
        pluginDisposables: Map<string, Array<{ dispose(): void }>>;
    };

    function registerActivePlugin(activation: PluginActivation) {
        internals.plugins.set(id, { id, name: 'Async Dispose', status: 'active', enabled: true } as unknown as PluginInfo);
        internals.activePlugins.set(id, activation);
        internals.pluginDisposables.set(id, []);
    }

    beforeEach(() => {
        vi.useFakeTimers();
        vi.spyOn(console, 'log').mockImplementation(() => {});
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        vi.spyOn(console, 'error').mockImplementation(() => {});
    });

    afterEach(() => {
        internals.plugins.delete(id);
        internals.activePlugins.delete(id);
        internals.pluginDisposables.delete(id);
        pluginHooks.unregisterPlugin(id);
        vi.useRealTimers();
        vi.restoreAllMocks();
    });

    it('waits for the returned promise before unregistering hooks', async () => {
        const order: string[] = [];
        let finishDispose!: () => void;
        const hookHandler = vi.fn();
        pluginHooks.register(id, 'app.willQuit', hookHandler);
        registerActivePlugin({
            dispose: () =>
                new Promise<void>(resolve => {
                    finishDispose = () => {
                        order.push('dispose-settled');
                        resolve();
                    };
                }),
        });

        const deactivation = pluginManager.deactivatePlugin(id).then(ok => {
            order.push('deactivated');
            return ok;
        });
        await Promise.resolve();
        // Hooks are still registered while dispose() is pending.
        expect(pluginHooks.getHooks('app.willQuit').some(h => h.pluginId === id)).toBe(true);

        finishDispose();
        await expect(deactivation).resolves.toBe(true);
        expect(order).toEqual(['dispose-settled', 'deactivated']);
        expect(pluginHooks.getHooks('app.willQuit').some(h => h.pluginId === id)).toBe(false);
        expect(internals.activePlugins.has(id)).toBe(false);
    });

    it('gives up on a dispose() that never settles and still deactivates', async () => {
        registerActivePlugin({ dispose: () => new Promise<void>(() => {}) });

        const deactivation = pluginManager.deactivatePlugin(id);
        await vi.advanceTimersByTimeAsync(5000);
        await expect(deactivation).resolves.toBe(true);
        expect(internals.activePlugins.has(id)).toBe(false);
        expect(console.warn).toHaveBeenCalledWith(expect.stringContaining('did not settle'));
    });

    it('logs a rejected dispose() and still deactivates', async () => {
        registerActivePlugin({ dispose: () => Promise.reject(new Error('flush failed')) });

        await expect(pluginManager.deactivatePlugin(id)).resolves.toBe(true);
        expect(internals.activePlugins.has(id)).toBe(false);
        expect(console.error).toHaveBeenCalledWith(expect.stringContaining('dispose()'), expect.any(Error));
    });

    it('still accepts a synchronous dispose()', async () => {
        const dispose = vi.fn();
        registerActivePlugin({ dispose });

        await expect(pluginManager.deactivatePlugin(id)).resolves.toBe(true);
        expect(dispose).toHaveBeenCalledTimes(1);
        expect(internals.activePlugins.has(id)).toBe(false);
    });
});
