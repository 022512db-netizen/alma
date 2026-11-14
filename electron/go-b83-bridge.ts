// go-bridge(b83): GET /api/herdr/chat and /api/herdr/subagent
// (server-go/PLAN.md "B83"). The Go server reads the session file (the
// transcript, the queue, the settings, the subagents and the Claude model
// configuration); finding which file a pane's agent writes needs the hub's
// snapshot, so that one lookup stays here. One op:
//
// {pane} → {found:false} before the herdr routes are registered,
//          {error: code} when the pane has no transcript (transcriptFor's codes),
//          {path, format, sessionId} otherwise.

import type express from 'express';
import { herdrTranscriptForGo } from './herdr';

export function registerB83GoBridge(
    app: express.Express,
    authorized: (req: express.Request) => boolean,
    transcriptFor: (pane: string) => ReturnType<typeof herdrTranscriptForGo> = herdrTranscriptForGo
): void {
    app.post('/__alma_go/herdr/transcript', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { pane } = (req.body ?? {}) as Record<string, unknown>;
        if (typeof pane !== 'string') return res.status(400).json({ error: 'bad bridge request' });
        const out = transcriptFor(pane);
        if (!out) return res.json({ found: false });
        res.json(out);
    });
}
