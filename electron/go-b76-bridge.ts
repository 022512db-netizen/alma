// go-bridge(b76): the memory sleep cycle (server-go/PLAN.md "B76"). The Go
// server runs the cycle; two things it reaches back here for:
//
// op 'event': {type, data}, a memory-sleep-* progress event to broadcast on
//   /ws/memory (any other type is refused).
// op 'merge': {providerId?, modelId?, prompt}, a Layer 3 merge whose model is
//   a plugin provider (or whose memory tool model only the plugin providers
//   decide, when no providerId comes). Answers {model:false} when there is no
//   model, {text, inputTokens, outputTokens}, or {error}. A Go caller that
//   hangs up aborts the generation.

import type express from 'express';

export interface MemorySleepBridgeDeps<M> {
    broadcast: (type: string, data: unknown) => void;
    // The memory tool model as "providerId:modelId" parts, or null.
    toolModel: () => Promise<{ providerId: string; modelId: string } | null>;
    model: (providerId: string, modelId: string) => Promise<M | null | undefined>;
    generate: (model: M, prompt: string, signal: AbortSignal) => Promise<{ text: string; usage?: { inputTokens?: number; outputTokens?: number } }>;
}

export function registerB76GoBridge<M>(app: express.Express, authorized: (req: express.Request) => boolean, deps: MemorySleepBridgeDeps<M>): void {
    app.post('/__alma_go/memory-sleep-node', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const body = req.body ?? {};
        if (body.op === 'event') {
            const type: unknown = body.type;
            if (typeof type !== 'string' || !type.startsWith('memory-sleep-')) return res.status(400).end();
            deps.broadcast(type, body.data);
            return res.json({ ok: true });
        }
        if (body.op !== 'merge' || typeof body.prompt !== 'string') return res.status(400).end();
        let providerId: unknown = body.providerId;
        let modelId: unknown = body.modelId;
        if (providerId === undefined) {
            const parsed = await deps.toolModel();
            if (!parsed) return res.json({ model: false });
            ({ providerId, modelId } = parsed);
        }
        if (typeof providerId !== 'string' || typeof modelId !== 'string') return res.status(400).end();
        const aiModel = await deps.model(providerId, modelId);
        if (!aiModel) return res.json({ model: false });
        const abort = new AbortController();
        res.on('close', () => {
            if (!res.writableFinished) abort.abort();
        });
        try {
            const result = await deps.generate(aiModel, body.prompt, abort.signal);
            res.json({ text: result.text, inputTokens: result.usage?.inputTokens, outputTokens: result.usage?.outputTokens });
        } catch (e) {
            res.json({ error: e instanceof Error ? e.message : String(e) });
        }
    });
}
