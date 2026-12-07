/** The legion's REST routes (docs/legion.md); the work is in legion.ts. */
import type { Application, Request, Response } from 'express';
import { HerdrRpcError } from '../herdr/client';
import { LeadError } from '../lead/lead';
import { LegionError, type LegionService } from './legion';

function send(res: Response, run: () => unknown | Promise<unknown>, status = 200): void {
    Promise.resolve()
        .then(run)
        .then(body => res.status(status).json(body))
        .catch(err => {
            if (err instanceof LegionError || err instanceof LeadError) return res.status(err.status).json({ error: err.message });
            if (err instanceof HerdrRpcError) return res.status(err.code === 'herdr_unavailable' ? 503 : 400).json({ error: err.message });
            console.warn('[legion]', err);
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        });
}

const body = (req: Request) => (req.body && typeof req.body === 'object' ? req.body : {}) as Record<string, unknown>;
const query = (req: Request) => req.query as Record<string, unknown>;

export function registerLegionRoutes(app: Application, legion: LegionService): void {
    const route = (method: 'get' | 'post', p: string, handler: (req: Request) => unknown, status = 200) =>
        app[method](p, (req: Request, res: Response) => send(res, () => handler(req), status));
    route('get', '/api/legion/roster', () => legion.roster());
    route('get', '/api/legion/squads', req => legion.squads(query(req)));
    route('get', '/api/legion/squad', req => legion.squad(query(req)));
    route('get', '/api/legion/ops', req => legion.ops(query(req)));
    route('post', '/api/legion/scaffold', req => legion.scaffold(body(req)), 201);
    route('post', '/api/legion/undo', req => legion.undo(body(req)));
    route('post', '/api/legion/squad/create', req => legion.createSquad(body(req)), 201);
    route('post', '/api/legion/squad/update', req => legion.updateSquad(body(req)));
    route('post', '/api/legion/squad/delete', req => legion.deleteSquad(body(req)));
    route('post', '/api/legion/unit/recruit', req => legion.recruit(body(req)), 201);
    route('post', '/api/legion/unit/update', req => legion.updateUnit(body(req)));
    route('post', '/api/legion/unit/dismiss', req => legion.dismiss(body(req)));
    route('post', '/api/legion/deploy', req => legion.deploy(body(req)), 201);
    route('post', '/api/legion/debrief', req => legion.debrief(body(req)));
}
