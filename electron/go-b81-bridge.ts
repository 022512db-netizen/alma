// go-bridge(b81): /api/local-embeddings (server-go/PLAN.md "B81"). The Go
// server owns the catalog, the on-disk download state and deleting a model's
// cache; the models run here, in the embedding worker. Two ops:
//
// 'unload':   {id: hfId}    → release a resident model before Go deletes it.
// 'download': {id: modelId} → start loading it and broadcast its progress.

import type express from 'express';
import { localEmbeddingService as service, type DownloadProgress } from './local-embedding-service';

export function registerB81GoBridge(
    app: express.Express,
    authorized: (req: express.Request) => boolean,
    broadcast: (progress: DownloadProgress) => void,
    embeddings: Pick<typeof service, 'releaseForDelete' | 'startDownload'> = service
): void {
    app.post('/__alma_go/local-embeddings', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { op, id } = (req.body ?? {}) as Record<string, unknown>;
        if (typeof id !== 'string' || !id) return res.status(400).end();
        if (op === 'unload') embeddings.releaseForDelete(id);
        else if (op === 'download') embeddings.startDownload(id, broadcast);
        else return res.status(400).end();
        res.json({ ok: true });
    });
}
