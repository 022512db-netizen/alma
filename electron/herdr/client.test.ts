import fs from 'fs';
import net from 'net';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { HerdrClient, herdrSocketCandidates, herdrSocketPath, ipcPath, socketPresent } from './client';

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

describe('ipcPath', () => {
    it('names the pipe herdr listens on in Windows, and leaves other paths alone', () => {
        const sock = 'C:\\Users\\v\\AppData\\Roaming\\herdr\\herdr.sock';
        expect(ipcPath(sock, 'win32')).toBe(`\\\\.\\pipe\\${sock}`);
        expect(ipcPath(`\\\\.\\pipe\\${sock}`, 'win32')).toBe(`\\\\.\\pipe\\${sock}`);
        expect(ipcPath('/home/u/.config/herdr/herdr.sock', 'linux')).toBe('/home/u/.config/herdr/herdr.sock');
    });

    it('counts a Windows pipe path as a socket to try, though it is no file (Discord: Laute)', () => {
        expect(socketPresent('//./pipe/herdr-core', 'win32')).toBe(true);
        expect(socketPresent('\\\\.\\pipe\\herdr-core', 'win32')).toBe(true);
        expect(socketPresent('//./pipe/herdr-core', 'linux')).toBe(false);
        expect(socketPresent(path.join(os.tmpdir(), 'no-such-herdr.sock'))).toBe(false);
    });

    it('reaches a herdr listening at the socket path on this platform', async () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-ipc-'));
        const sock = path.join(dir, 'herdr.sock');
        const server = net.createServer(conn =>
            conn.on('data', d => conn.write(JSON.stringify({ id: JSON.parse(String(d)).id, result: { ok: true } }) + '\n'))
        );
        await new Promise<void>(resolve => server.listen(ipcPath(sock), resolve));
        // herdr on Windows leaves a plain file with its pid at the path.
        if (process.platform === 'win32') fs.writeFileSync(sock, '1:1');
        try {
            expect(await new HerdrClient(() => [sock]).call('ping', {}, 5_000)).toEqual({ ok: true });
        } finally {
            server.close();
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});
