/**
 * Regression guard: the Computer Use daemon must serve MULTIPLE clients at once.
 *
 * `Daemon.swift`'s `serve()` is a long-lived per-connection read loop. It used to
 * be dispatched on a SERIAL queue, so the first client — Electron's main process,
 * which holds a persistent connection — monopolised the queue forever. Every
 * later client (the Computer Use MCP server that agent tool calls actually go
 * through, and the CLI) connected and was never served: every action timed out,
 * while the identical action over the main process's own connection returned in
 * milliseconds. That asymmetry is what hid the bug — all testing went through the
 * already-connected path.
 *
 * This test encodes the invariant directly: two concurrent connections, both
 * answered. Set ALMA_CU_TEST_SOCKET to the exact socket of the intended Alma
 * helper, which is now namespaced per binary. An explicitly configured missing
 * socket must fail, not silently skip. Without that opt-in, or off macOS, it is
 * skipped: a leftover legacy socket is not proof that the intended daemon is
 * live, nor permission to test an unrelated installed application's helper.
 */

import { describe, expect, it } from 'vitest';
import { createConnection, type Socket } from 'node:net';

const configuredSocket = process.env.ALMA_CU_TEST_SOCKET;
const socketPath = configuredSocket || '';
const daemonReachable = process.platform === 'darwin' && Boolean(configuredSocket);

/** One request/response over its own connection. Resolves with the parsed reply. */
function pingOverOwnConnection(id: string, timeoutMs: number): Promise<Record<string, unknown>> {
    return new Promise((resolve, reject) => {
        let sock: Socket | null = null;
        const timer = setTimeout(() => {
            sock?.destroy();
            reject(new Error(`client ${id} was never served within ${timeoutMs}ms`));
        }, timeoutMs);

        try {
            sock = createConnection({ path: socketPath });
        } catch (err) {
            clearTimeout(timer);
            reject(err);
            return;
        }

        let buf = '';
        sock.on('error', err => {
            clearTimeout(timer);
            reject(err);
        });
        sock.on('data', chunk => {
            buf += chunk.toString();
            // The daemon speaks newline-delimited JSON.
            const nl = buf.indexOf('\n');
            if (nl === -1) return;
            clearTimeout(timer);
            const line = buf.slice(0, nl);
            sock?.destroy();
            try {
                resolve(JSON.parse(line));
            } catch (err) {
                reject(err);
            }
        });
        sock.on('connect', () => {
            sock?.write(`${JSON.stringify({ id, cmd: 'ping', args: {} })}\n`);
        });
    });
}

describe.skipIf(!daemonReachable)('computer-use daemon concurrency', () => {
    it('serves a second client while a first connection is open', async () => {
        // Hold a connection open for the whole test — this is the role Electron's
        // main process plays in production, and the one that used to starve
        // everyone else.
        const holder = createConnection({ path: socketPath });
        await new Promise<void>((resolve, reject) => {
            holder.once('connect', () => resolve());
            holder.once('error', reject);
        });
        holder.write(`${JSON.stringify({ id: 'holder', cmd: 'ping', args: {} })}\n`);

        try {
            // With a serial handler queue this rejects on timeout; with a
            // concurrent one it answers immediately.
            const reply = await pingOverOwnConnection('second-client', 8_000);
            expect(reply).toBeTruthy();
            expect(reply.id).toBe('second-client');
        } finally {
            holder.destroy();
        }
    }, 15_000);
});
