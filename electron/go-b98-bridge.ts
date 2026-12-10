// go-bridge(b98): /api/window-capture (server-go/PLAN.md "B98"). The Go
// server owns the native app's capture-host registration and the capture
// itself; this process still posts keep-awake to the host and lists its
// capture sources, so Go mirrors the registry here. Two ops:
//
// 'set':  {url, token, session?} → registerCaptureNativeHost (keep-awake on a
//         change; session is the app's graphical session, Linux).
// 'drop': {url, token} → forget that host (it did not answer Go's capture).

import type express from 'express';
import { dropCaptureNativeHost, registerCaptureNativeHost } from './window-capture-native-host';

export function registerB98GoBridge(
    app: express.Express,
    authorized: (req: express.Request) => boolean,
    registry: { register: typeof registerCaptureNativeHost; drop: typeof dropCaptureNativeHost } = {
        register: registerCaptureNativeHost,
        drop: dropCaptureNativeHost,
    }
): void {
    app.post('/__alma_go/capture-host', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { op, url, token, session } = (req.body ?? {}) as Record<string, unknown>;
        if (op === 'set') {
            const error = registry.register(url, token, session);
            return res.json({ ok: error === null, error });
        }
        if (op === 'drop' && typeof url === 'string' && typeof token === 'string') {
            registry.drop(url, token);
            return res.json({ ok: true });
        }
        res.status(400).end();
    });
}
