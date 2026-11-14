// go-bridge(b96): two single-purpose ops for routes the Go server serves
// (server-go/PLAN.md "B96").
//
// - /__alma_go/android-boot: POST /api/simulators/android:<avd>/boot runs
//   the emulator in Go; Node keeps only the boot-in-progress map it shares
//   with the live view (android-emulator.ts claimAndroidBoot). `join`
//   waits for a boot already in progress, or holds the AVD's entry for Go
//   and answers a token; `release` settles that entry.
// - /__alma_go/lan-firewall: POST /api/mobile-relay/lan-firewall/allow
//   runs PowerShell in Go; Node answers which LAN direct server runs
//   (`state`) and stores what Go's recheck found (`set`).

import { randomUUID } from 'node:crypto';
import type express from 'express';

import { claimAndroidBoot } from './android-emulator';
import type { LanFirewall } from './lan-direct-server';

export interface B96LanDirect {
    firewallTarget(): { port: number; instance: number } | null;
    storeFirewall(instance: number, found: LanFirewall | null): boolean;
}

export interface B96Deps {
    lanDirect: () => B96LanDirect | null;
    execPath: string;
    claim?: typeof claimAndroidBoot; // tests
}

type Args = Record<string, unknown>;
type Op = (a: Args) => Promise<unknown> | unknown;

function route(app: express.Express, authorized: (req: express.Request) => boolean, path: string, ops: Record<string, Op>) {
    app.post(path, async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const body = (req.body ?? {}) as Args;
        const op = typeof body.op === 'string' && Object.hasOwn(ops, body.op) ? ops[body.op] : undefined;
        if (!op) return res.status(400).end();
        try {
            res.json(await op(body));
        } catch (error) {
            res.json({ threw: error instanceof Error ? error.message : String(error) });
        }
    });
}

export function registerB96GoBridge(app: express.Express, authorized: (req: express.Request) => boolean, deps: B96Deps): void {
    const claim = deps.claim ?? claimAndroidBoot;
    const held = new Map<string, (error: string | null) => string | null>();

    route(app, authorized, '/__alma_go/android-boot', {
        join: async a => {
            const name = String(a.name);
            const c = claim(name);
            if ('pending' in c) {
                try {
                    await c.pending;
                    return { joined: true };
                } catch (error) {
                    return { joined: true, error: (error as Error)?.message || 'boot failed' };
                }
            }
            const token = randomUUID();
            held.set(token, c.settle);
            return { joined: false, token };
        },
        release: a => {
            const settle = held.get(String(a.token));
            if (!settle) return { stale: true };
            held.delete(String(a.token));
            return { error: settle(typeof a.error === 'string' && a.error ? a.error : null) };
        },
    });

    route(app, authorized, '/__alma_go/lan-firewall', {
        state: () => {
            const target = deps.lanDirect()?.firewallTarget() ?? null;
            if (!target) return { running: false };
            return { running: true, port: target.port, instance: target.instance, execPath: deps.execPath };
        },
        set: a => {
            const lan = deps.lanDirect();
            const found = a.found === 'windows' ? 'windows' : null;
            return { stored: !!lan && typeof a.instance === 'number' && lan.storeFirewall(a.instance, found) };
        },
    });
}
