// go-bridge(b78): the loopback handoff routes (server-go/PLAN.md "B78").
// The Go server checks every body; what is pending lives with the turn that
// waits on it, here. One endpoint, four ops:
//
// 'questions' / 'approvals': the pending lists.
// 'answer-question': {requestId, response: {action, answers?}}.
// 'answer-approval': {requestId, response: {action, reason?}}.
//
// Answers {status, body}, body being the exact text Response.json sends.

import type express from 'express';
import { getPendingToolApprovals, respondToToolApproval } from './tool-approval';
import { getPendingUserQuestions, respondToPendingUserQuestion } from './user-question';

type QuestionResponse = Parameters<typeof respondToPendingUserQuestion>[1];
type ApprovalResponse = Exclude<Parameters<typeof respondToToolApproval>[1], boolean>;

const answer = (status: number, body: unknown) => ({ status, body: JSON.stringify(body) });

export function registerB78GoBridge(app: express.Express, authorized: (req: express.Request) => boolean): void {
    app.post('/__alma_go/handoff', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { op, requestId, response } = (req.body ?? {}) as Record<string, unknown>;
        if (op === 'questions') return res.json(answer(200, getPendingUserQuestions()));
        if (op === 'approvals') return res.json(answer(200, getPendingToolApprovals()));
        if (typeof requestId !== 'string' || !response || typeof response !== 'object' || Array.isArray(response)) return res.status(400).end();
        let ok: boolean;
        if (op === 'answer-question') ok = respondToPendingUserQuestion(requestId, response as QuestionResponse);
        else if (op === 'answer-approval') ok = respondToToolApproval(requestId, response as ApprovalResponse);
        else return res.status(400).end();
        res.json(answer(ok ? 200 : 409, { ok }));
    });
}
