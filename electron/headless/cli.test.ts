import { describe, expect, it } from 'vitest';
import { DEFAULT_PORT, parseArgs } from './cli';

describe('alma-server parseArgs', () => {
    it('serves on the default port with no arguments', () => {
        expect(parseArgs([], {})).toMatchObject({ command: 'serve', port: DEFAULT_PORT, e2e: true, newCode: false });
    });

    it('takes the port and data dir from the environment, flags winning', () => {
        expect(parseArgs([], { ALMA_PORT: '24000', ALMA_DATA_DIR: '/srv/alma' })).toMatchObject({ port: 24000, dataDir: '/srv/alma' });
        expect(parseArgs(['--port', '25000'], { ALMA_PORT: '24000' }).port).toBe(25000);
        expect(parseArgs(['--port=25001'], {}).port).toBe(25001);
    });

    it('parses pair options', () => {
        expect(parseArgs(['pair', '--token', 'abc', '--relay', 'https://relay.example.com/', '--no-e2e', '--new-code'], {})).toMatchObject({
            command: 'pair',
            token: 'abc',
            relay: 'https://relay.example.com',
            e2e: false,
            newCode: true,
        });
    });

    it('reports bad input instead of guessing', () => {
        expect(parseArgs(['--port', 'x'], {}).error).toMatch(/port/);
        expect(parseArgs(['--token'], {}).error).toMatch(/token/);
        expect(parseArgs(['--relay', 'relay.example.com'], {}).error).toMatch(/http/);
        expect(parseArgs(['frobnicate'], {}).error).toMatch(/Unknown command/);
        expect(parseArgs(['pair', 'status'], {}).error).toMatch(/Unknown command/);
        expect(parseArgs(['--verbose'], {}).error).toMatch(/Unknown option/);
    });

    it('stops at --help and --version', () => {
        expect(parseArgs(['pair', '--help', '--bogus'], {}).command).toBe('help');
        expect(parseArgs(['-v'], {}).command).toBe('version');
    });
});
