// go-bridge(computer-use, B69): the Go server serves the /api/computer-use
// routes that drive the Swift helper daemon over a connection of its own.
// The daemon's lifetime stays here, with the process that spawns it (macOS
// charges the helper's permissions to its launcher; see computerUseManager's
// adoptOrReplace), and so does the Computer-Use PIP. These endpoints always
// answer 200 with an explicit shape, so a non-200 means "bridge failed".

import type express from 'express';
import { ComputerUseError } from './tools/computerUseConnection';

export interface GoComputerUseHost {
    helperPath: () => string | null;
    /** Connect (spawning the daemon if needed); resolves to its socket path. */
    ensure: () => Promise<string>;
    shutdown: () => Promise<void>;
    noteActivity: (opts: { threadId?: unknown; bundle?: string; pid?: number }) => Promise<void> | void;
}

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

export function registerComputerUseGoBridge(app: express.Express, authorized: (req: express.Request) => boolean, host: GoComputerUseHost): void {
    // { helper_path, socket_path, error, failure }: error is a ComputerUseError
    // ({code, message, hint}), failure the message of anything else.
    app.post('/__alma_go/computer-use/daemon', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const out: Record<string, unknown> = { helper_path: null, socket_path: null, error: null, failure: null };
        try {
            out.helper_path = host.helperPath();
            if (req.body?.ensure === true) out.socket_path = await host.ensure();
        } catch (error) {
            if (error instanceof ComputerUseError) out.error = { code: error.code, message: error.message, hint: error.hint };
            else out.failure = (error as Error)?.message || '';
        }
        res.json(out);
    });
    app.post('/__alma_go/computer-use/shutdown', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        try {
            await host.shutdown();
            res.json({ ok: true });
        } catch (error) {
            res.status(500).json({ error: message(error) });
        }
    });
    // The CU_ACTION_PATHS middleware's PIP bookkeeping, for an action Go serves.
    app.post('/__alma_go/computer-use/activity', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const b = req.body || {};
        try {
            await host.noteActivity({
                threadId: b.threadId || undefined,
                bundle: typeof b.bundle === 'string' ? b.bundle : undefined,
                pid: typeof b.pid === 'number' ? b.pid : undefined,
            });
        } catch {
            // never block an action on PIP bookkeeping
        }
        res.json({ ok: true });
    });
}
