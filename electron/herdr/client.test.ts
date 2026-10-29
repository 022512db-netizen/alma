import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { herdrSocketCandidates, herdrSocketPath } from './client';

const home = os.homedir();

describe('herdr sockets', () => {
    it('defaults to ~/.config/herdr', () => {
        expect(herdrSocketPath(undefined, {})).toBe(path.join(home, '.config', 'herdr', 'herdr.sock'));
        expect(herdrSocketPath('work', {})).toBe(path.join(home, '.config', 'herdr', 'sessions', 'work', 'herdr.sock'));
    });

    it('follows XDG_CONFIG_HOME and the socket overrides, as herdr does', () => {
        expect(herdrSocketPath(undefined, { XDG_CONFIG_HOME: '/x' })).toBe(path.join('/x', 'herdr', 'herdr.sock'));
        expect(herdrSocketPath(undefined, { HERDR_SOCKET_PATH: '/s.sock' })).toBe('/s.sock');
        expect(herdrSocketPath(undefined, { HERDR_SOCKET: '/old.sock' })).toBe('/old.sock');
        // A named session ignores the override for the default one.
        expect(herdrSocketPath('work', { HERDR_SOCKET_PATH: '/s.sock', XDG_CONFIG_HOME: '/x' })).toBe(
            path.join('/x', 'herdr', 'sessions', 'work', 'herdr.sock')
        );
    });

    it("tries Alma's environment, then the login shell's, then the plain default", () => {
        const candidates = herdrSocketCandidates([{}, { XDG_CONFIG_HOME: '/x', HERDR_SESSION: 'work' }]);
        expect(candidates).toEqual([
            path.join(home, '.config', 'herdr', 'herdr.sock'),
            path.join('/x', 'herdr', 'sessions', 'work', 'herdr.sock'),
            path.join('/x', 'herdr', 'herdr.sock'),
        ]);
    });
});
