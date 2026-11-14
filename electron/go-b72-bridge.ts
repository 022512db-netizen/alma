// go-bridge(b72): the project-card consult and draft routes run in the Go
// server (server-go/PLAN.md "B72"). Two narrow ops stay in Node:
//
// op 'references': buildReferencedSection — the @-pointers' cards and body
//   excerpts, which only Node's reference providers can resolve.
// op 'propose': the draft route's own POST to …/project-card/propose, for a
//   proposal the Go handler leaves to Node.

import type express from 'express';
import { buildReferencedSection } from './projectCardConsult';

const asRecord = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

export function registerB72GoBridge(app: express.Express, authorized: (req: express.Request) => boolean, port: () => number): void {
    app.post('/__alma_go/project-card', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const body = asRecord(req.body);
        try {
            if (body.op === 'references') {
                const refs = Array.isArray(body.refs) ? (body.refs as Array<{ uri: string; label: string }>) : [];
                const section = await buildReferencedSection(refs, String(body.workspaceId)).catch(err => {
                    console.warn('[ProjectCardConsult] resolving references failed:', err);
                    return '';
                });
                return res.json({ section });
            }
            if (body.op === 'propose') {
                const r = await fetch(`http://localhost:${port()}/api/workspaces/${body.workspaceId}/project-card/propose`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify(body.body),
                });
                return res.json({ status: r.status, payload: await r.json() });
            }
        } catch (error) {
            return res.status(500).json({ error: error instanceof Error ? error.message : String(error) });
        }
        res.status(400).json({ error: 'bad bridge request' });
    });
}
