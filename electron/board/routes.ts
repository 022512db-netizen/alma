/** The boards' REST routes (docs/board.md); the rules are in board.ts. */
import type { Application, Request, Response } from 'express';
import { HerdrRpcError } from '../herdr/client';
import { BoardError, type BoardService } from './board';

type Handler = (req: Request) => unknown | Promise<unknown>;

function send(res: Response, run: () => unknown | Promise<unknown>): void {
    Promise.resolve()
        .then(run)
        .then(body => res.json(body))
        .catch(err => {
            if (err instanceof BoardError) return res.status(err.status).json({ error: { code: err.code, message: err.message } });
            if (err instanceof HerdrRpcError) return res.status(err.code === 'herdr_unavailable' ? 502 : 200).json({ error: { code: err.code, message: err.message } });
            console.warn('[board]', err);
            res.status(500).json({ error: { code: 'internal', message: err instanceof Error ? err.message : String(err) } });
        });
}

const body = (req: Request) => ((req.body && typeof req.body === 'object' ? req.body : {}) as Record<string, unknown>);
/** The conversation a CLI call came from (ALMA_THREAD_ID): the personal agent follows the chats its own turns start. */
const from = (req: Request) => {
    const t = body(req).thread_id;
    return typeof t === 'string' && t.trim() ? { threadId: t.trim() } : undefined;
};

export function registerBoardRoutes(app: Application, boards: BoardService): void {
    const route = (method: 'get' | 'post' | 'patch' | 'delete', path: string, handler: Handler) =>
        app[method](path, (req: Request, res: Response) => send(res, () => handler(req)));

    // Card routes first: `/api/boards/cards/…` is not a board called "cards".
    route('patch', '/api/boards/cards/:cardId', req => boards.updateCard(req.params.cardId, body(req), from(req)));
    route('delete', '/api/boards/cards/:cardId', req => {
        boards.deleteCard(req.params.cardId);
        return { ok: true };
    });
    route('post', '/api/boards/cards/:cardId/run', req => boards.runCard(req.params.cardId, body(req), from(req)));
    route('post', '/api/boards/cards/:cardId/send', req => boards.sendCard(req.params.cardId, body(req), from(req)));
    route('get', '/api/boards/cards/:cardId', req => boards.cardWithBoard(req.params.cardId));
    // The card a herdr chat works on (its pane id): `{ card: null, board: null }` for a chat no card started.
    route('get', '/api/boards/by-pane/:paneId', req => boards.byPane(req.params.paneId));

    route('get', '/api/boards', () => ({ boards: boards.list() }));
    route('post', '/api/boards', req => ({ board: boards.createBoard(body(req)) }));
    route('get', '/api/boards/:boardId', req => boards.get(req.params.boardId));
    route('patch', '/api/boards/:boardId', req => ({ board: boards.updateBoard(req.params.boardId, body(req)) }));
    route('delete', '/api/boards/:boardId', req => {
        boards.deleteBoard(req.params.boardId);
        return { ok: true };
    });
    route('post', '/api/boards/:boardId/cards', req => boards.addCard(req.params.boardId, body(req), from(req)));
}
