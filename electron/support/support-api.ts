/**
 * 零权限客服 HTTP surface. Sessions are user-initiated, ephemeral and
 * tool-less by construction (see supportService.ts). Outbound content is
 * screened server-side too — the UI preview is UX, this is the enforcement.
 */
import type { Application, Request, Response } from 'express';
import { buildExport, screenOutbound, supportService, type SupportExportKind } from './supportService';

type ModelResolver = () => Promise<{ model: unknown; label: string } | null>;

export function registerSupportRoutes(app: Application, resolveModel: ModelResolver): void {
    app.post('/api/support/session', (_req: Request, res: Response) => {
        res.json(supportService.create());
    });

    app.delete('/api/support/session/:id', (req: Request, res: Response) => {
        supportService.destroy(req.params.id);
        res.json({ destroyed: true });
    });

    app.get('/api/support/exports/:kind', async (req: Request, res: Response) => {
        const kind = req.params.kind as SupportExportKind;
        if (!['version', 'errors', 'tasks', 'rearview'].includes(kind)) {
            return res.status(400).json({ error: 'unknown export kind' });
        }
        try {
            res.json(await buildExport(kind));
        } catch (err) {
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });

    app.post('/api/support/session/:id/message', async (req: Request, res: Response) => {
        const text = typeof req.body?.text === 'string' ? req.body.text : '';
        if (!text.trim()) return res.status(400).json({ error: 'text is required' });

        // Outbound defense — enforced here, not just previewed in the UI.
        const outFlags = screenOutbound(text);
        const blocked = outFlags.filter(f => f.severity === 'terminate');
        if (blocked.length) {
            return res.status(422).json({ error: 'blocked_by_defense', flags: blocked });
        }

        const resolved = await resolveModel();
        if (!resolved) {
            return res.status(409).json({ error: '没有可用的模型 — 请先在设置 → Providers 配置一个默认模型。客服使用你自己的模型与算力。' });
        }

        res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache', Connection: 'keep-alive' });
        const send = (obj: unknown) => res.write(`data: ${JSON.stringify(obj)}\n\n`);
        try {
            if (outFlags.length) send({ type: 'outbound_flags', flags: outFlags });
            for await (const event of supportService.chat(req.params.id, text, resolved.model as never)) {
                send(event);
            }
        } catch (err) {
            send({ type: 'error', message: err instanceof Error ? err.message : String(err) });
        }
        res.end();
    });
}
