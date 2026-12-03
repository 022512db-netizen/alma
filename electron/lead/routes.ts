/** The leads' REST routes (docs/lead.md); the work is in lead.ts. */
import type { Application, Request, Response } from 'express';
import { HerdrRpcError } from '../herdr/client';
import { LeadError, type LeadService } from './lead';

function send(res: Response, run: () => unknown | Promise<unknown>, status = 200): void {
    Promise.resolve()
        .then(run)
        .then(body => res.status(status).json(body))
        .catch(err => {
            if (err instanceof LeadError) return res.status(err.status).json({ error: err.message });
            if (err instanceof HerdrRpcError) return res.status(err.code === 'herdr_unavailable' ? 503 : 400).json({ error: err.message });
            console.warn('[lead]', err);
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        });
}

const body = (req: Request) => (req.body && typeof req.body === 'object' ? req.body : {}) as Record<string, unknown>;
const query = (req: Request) => req.query as Record<string, unknown>;

export function registerLeadRoutes(app: Application, leads: LeadService): void {
    const route = (method: 'get' | 'post', p: string, handler: (req: Request) => unknown, status = 200) =>
        app[method](p, (req: Request, res: Response) => send(res, () => handler(req), status));
    route('get', '/api/lead/links', req => leads.links(query(req)));
    route('get', '/api/lead/all', () => leads.all());
    route('get', '/api/lead/status', req => leads.status(query(req)));
    route('get', '/api/lead/read', req => leads.read(query(req)));
    route('get', '/api/lead/targets', req => leads.targets(query(req)));
    route('post', '/api/lead/start', req => leads.startLead(body(req)));
    route('post', '/api/lead/stop', req => leads.stopLead(body(req)));
    route('post', '/api/lead/goal', req => leads.setGoal(body(req)));
    route('post', '/api/lead/spawn', req => leads.spawn(body(req)), 201);
    route('post', '/api/lead/send', req => leads.send(body(req)));
    route('post', '/api/lead/wait', req => leads.wait(body(req)));
    route('post', '/api/lead/attach', req => leads.attach(body(req)));
    route('post', '/api/lead/archive', req => leads.archive(body(req)));
    route('post', '/api/lead/handoff', req => leads.handoff(body(req)));
    // A herdr chat's PreToolUse hook (hook.ts): plain `allow`, or `deny` and the reason on the next line.
    app.post('/api/lead/gate', (req: Request, res: Response) => {
        let why: string | null = null;
        try {
            why = leads.gate(String(req.get('x-lead-pane') ?? '').trim(), req.body);
        } catch (err) {
            console.warn('[lead] gate', err);
        }
        res.type('text/plain').send(why ? `deny\n${why}\n` : 'allow\n');
    });
}
