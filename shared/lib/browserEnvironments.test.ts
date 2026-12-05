import { describe, expect, it } from 'vitest';
import {
    DEFAULT_BROWSER_PARTITION,
    findBrowserEnvironment,
    isBrowserPartition,
    makeBrowserEnvId,
    nextBrowserEnvColor,
    normalizeBrowserEnvironments,
    partitionForEnv,
} from './browserEnvironments';

describe('browser environments', () => {
    it('keeps the default environment on the partition the browser always used', () => {
        expect(partitionForEnv(undefined)).toBe(DEFAULT_BROWSER_PARTITION);
        expect(partitionForEnv('default')).toBe(DEFAULT_BROWSER_PARTITION);
        expect(partitionForEnv('work1')).toBe('persist:alma-browser-env-work1');
        // Anything that is not a plain id can never name another partition.
        expect(partitionForEnv('../x')).toBe(DEFAULT_BROWSER_PARTITION);
        expect(partitionForEnv('A B')).toBe(DEFAULT_BROWSER_PARTITION);
        expect(isBrowserPartition(partitionForEnv('work1'))).toBe(true);
        expect(isBrowserPartition('persist:other')).toBe(false);
    });

    it('drops bad rows and duplicate ids or names, trims names, and defaults the color', () => {
        const envs = normalizeBrowserEnvironments([
            { id: 'a1', name: '  Work  ', color: 'green' },
            { id: 'a1', name: 'Dup id', color: 'red' },
            { id: 'b2', name: 'work', color: 'red' },
            { id: 'default', name: 'Sneaky', color: 'red' },
            { id: 'c3', name: 'Personal', color: 'chartreuse' },
            { id: 'BAD ID', name: 'x' },
            { id: 'd4', name: '   ' },
            null,
            'nope',
        ]);
        expect(envs).toEqual([
            { id: 'a1', name: 'Work', color: 'green' },
            { id: 'c3', name: 'Personal', color: 'blue' },
        ]);
        expect(normalizeBrowserEnvironments(undefined)).toEqual([]);
    });

    it('finds an environment by id or by name in any case', () => {
        const envs = [{ id: 'a1', name: 'Work', color: 'green' }];
        expect(findBrowserEnvironment(envs, 'a1')).toBe(envs[0]);
        expect(findBrowserEnvironment(envs, 'WORK')).toBe(envs[0]);
        expect(findBrowserEnvironment(envs, 'Default')).toBe('default');
        expect(findBrowserEnvironment(envs, 'nope')).toBeNull();
    });

    it('hands out unused ids and the next unused color', () => {
        const envs = [{ id: 'a1', name: 'Work', color: 'blue' }];
        const id = makeBrowserEnvId(envs);
        expect(id).toMatch(/^[a-z0-9-]{1,40}$/);
        expect(id).not.toBe('a1');
        expect(nextBrowserEnvColor(envs)).toBe('green');
    });
});
