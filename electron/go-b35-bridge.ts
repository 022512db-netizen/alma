// go-bridge(b35): the subagent task records the Go agents routes read
// (server-go/PLAN.md "B35"). taskManager keeps them in this process's
// memory (loaded from tasks.json once, then updated by running subagents),
// so Go asks for them here and owns the rest: the CLI agent probes, the
// sorting and mapping, the subagent messages in the database and the JSONL
// logs on disk. Records come back as the text JSON.stringify makes, so a
// lone surrogate shows up as an escape Go can see (and defer on).

import type express from 'express';

const asRecord = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

export function registerB35GoBridge(app: express.Express, authorized: (req: express.Request) => boolean): void {
    // op 'list': every record without its in-memory messages (GET /api/agents).
    // op 'get': one record by id with them (GET /api/agents/tasks/:taskId, and
    // the 404/409 answers of POST .../resume); found:false when there is none.
    app.post('/__alma_go/agents/tasks', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { op, id } = asRecord(req.body);
        try {
            const { listTasks, getTask } = await import('./tools/taskManager');
            if (op === 'list') {
                const records = listTasks().map(t => {
                    const { messages: _messages, ...rest } = t;
                    return rest;
                });
                return res.json({ found: true, text: JSON.stringify(records) });
            }
            if (op === 'get' && typeof id === 'string') {
                const task = getTask(id);
                if (!task) return res.json({ found: false });
                return res.json({ found: true, text: JSON.stringify(task) });
            }
        } catch (error) {
            return res.status(500).json({ error: error instanceof Error ? error.message : String(error) });
        }
        res.status(400).json({ error: 'bad bridge request' });
    });
}
