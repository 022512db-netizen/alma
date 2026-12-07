import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { waylandGlobals } from './wayland-pointer';

/** A compositor that answers get_registry + sync with these globals. */
function fakeCompositor(globals: string[]): Promise<{ socketPath: string; close(): void }> {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'wl-'));
    const socketPath = path.join(dir, 'wayland-9');
    const msg = (object: number, opcode: number, body: Buffer) => {
        const head = Buffer.alloc(8);
        head.writeUInt32LE(object);
        head.writeUInt32LE(((8 + body.length) << 16) | opcode, 4);
        return Buffer.concat([head, body]);
    };
    const global = (name: number, iface: string, version: number) => {
        const str = Buffer.from(`${iface}\0`);
        const n = Buffer.alloc(8);
        n.writeUInt32LE(name);
        n.writeUInt32LE(str.length, 4);
        const v = Buffer.alloc(4);
        v.writeUInt32LE(version);
        return Buffer.concat([n, str, Buffer.alloc((4 - (str.length % 4)) % 4), v]);
    };
    const server = net.createServer(sock => {
        let got = 0;
        sock.on('data', d => {
            got += d.length;
            if (got < 24) return; // get_registry (12) + sync (12)
            globals.forEach((g, i) => sock.write(msg(2, 0, global(i + 1, g, 1))));
            const done = Buffer.alloc(4);
            sock.write(msg(3, 0, done));
        });
    });
    return new Promise(resolve => server.listen(socketPath, () => resolve({ socketPath, close: () => server.close() })));
}

describe('waylandGlobals (Discord: lantian_x)', () => {
    it('lists what the compositor offers', async () => {
        const c = await fakeCompositor(['wl_compositor', 'zwlr_screencopy_manager_v1', 'xdg_wm_base']);
        try {
            const g = await waylandGlobals(c.socketPath);
            expect(g.has('zwlr_screencopy_manager_v1')).toBe(true);
            expect(g.has('wl_compositor')).toBe(true);
            expect(g.size).toBe(3);
        } finally {
            c.close();
        }
    });

    it('rejects with no display', async () => {
        await expect(waylandGlobals(null)).rejects.toThrow();
    });
});
