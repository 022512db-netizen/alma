// go-bridge(b37): the Chrome Relay (server-go/PLAN.md "B37"). The Go server
// owns the extension's socket, its token and the extension folder; Node's
// element tools reach the socket through /__alma_go/chrome-relay-node and
// keep a mirror of the connection state the Go server pushes here.
//
// op 'state': {seq, connected, attachedTabs}, for isConnected() and
//   getAttachedTabs() (the agent's tool analysis reads them synchronously).
// op 'extension-source': where this install keeps the bundled extension
//   (it depends on Electron's app paths), for the Go server to copy.
// op 'html-to-markdown' / 'readability-source' (B71): Turndown and the
//   Readability bundle for the Go server's read; the element tools
//   themselves (and readDom's refs) live in Go.

import type express from 'express';
import { chromeRelayManager, htmlToMarkdown, readabilitySource } from './tools/chromeRelayManager';

const asRecord = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

export function registerB37GoBridge(app: express.Express, authorized: (req: express.Request) => boolean): void {
    app.post('/__alma_go/chrome-relay', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const body = asRecord(req.body);
        try {
            if (body.op === 'state') {
                chromeRelayManager.applyGoState(body);
                return res.json({});
            }
            if (body.op === 'extension-source') {
                return res.json({ path: chromeRelayManager.bundledExtensionPath() });
            }
            if (body.op === 'html-to-markdown') {
                try {
                    return res.json({ markdown: htmlToMarkdown(body.html as string) });
                } catch (error) {
                    // Turndown's own TypeError, which read reports as its 500.
                    return res.json({ error: error instanceof Error ? error.message : String(error) });
                }
            }
            if (body.op === 'readability-source') {
                return res.json({ source: readabilitySource() });
            }
        } catch (error) {
            return res.status(500).json({ error: error instanceof Error ? error.message : String(error) });
        }
        res.status(400).json({ error: 'bad bridge request' });
    });
}
