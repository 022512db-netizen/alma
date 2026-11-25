// The HTTP routes this server registers, as the Go server's lazy mode needs
// them (server-go/internal/server/noderoutes.go): with no plugin enabled the
// table is static, so a Go server whose Node child is idle answers the 404
// of a path no route takes itself instead of starting Node for it.
// ALMA_NODE_ROUTE_TABLE=<file> records every route and path-scoped mount and
// writes them there when the 404 catch-all is registered (a route added
// after it is one /api requests never reach). Unset, nothing is wrapped.

import fs from 'fs';
import type { Application } from 'express';

type Row = { method: string; path: string; regexp?: boolean; flags?: string };

const METHODS = ['get', 'post', 'put', 'delete', 'patch', 'all', 'head', 'options', 'use'] as const;

let rows: Row[] | null = null;

function record(method: string, p: unknown): void {
    if (!rows) return;
    if (typeof p === 'string') rows.push({ method, path: p });
    else if (p instanceof RegExp) rows.push({ method, path: p.source, regexp: true, ...(p.flags ? { flags: p.flags } : {}) });
    else if (Array.isArray(p)) for (const x of p) record(method, x);
}

/** Wraps app's route methods to record their paths (ALMA_NODE_ROUTE_TABLE only). */
export function recordRouteTable(app: Application): void {
    if (!process.env.ALMA_NODE_ROUTE_TABLE) return;
    rows = [];
    const target = app as unknown as Record<string, (...args: unknown[]) => unknown>;
    for (const m of METHODS) {
        const orig = target[m];
        target[m] = function (this: unknown, ...args: unknown[]) {
            // app.get(name) with one string argument is the settings getter.
            if (!(m === 'get' && args.length === 1) && typeof args[0] !== 'function') record(m.toUpperCase(), args[0]);
            return orig.apply(this, args);
        };
    }
}

/** Writes the routes recorded so far (call where the /api catch-all goes in). */
export function writeRouteTable(): void {
    const file = process.env.ALMA_NODE_ROUTE_TABLE;
    if (!file || !rows) return;
    try {
        fs.writeFileSync(file, JSON.stringify(rows, null, 1));
    } catch (err) {
        console.warn('[route-table]', err instanceof Error ? err.message : err);
    }
}
