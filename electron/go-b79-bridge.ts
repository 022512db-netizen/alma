// go-bridge(b79): /api/todos (server-go/PLAN.md "B79"). The Go server checks
// the body and builds the stored list; the per-thread lists stay here, where
// the TodoWrite tool writes them during a turn. Two ops:
//
// 'get': {threadId} → {todos}, that thread's list.
// 'set': {threadId: string | null, todos} → stores it and broadcasts
//        todo_update (setTodoChangeCallback), answering {todos: []}.

import type express from 'express';
import { getTodosForThread, storeTodosFromGo, type TodoItem } from './tools/todoState';

export function registerB79GoBridge(app: express.Express, authorized: (req: express.Request) => boolean): void {
    app.post('/__alma_go/todos', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { op, threadId, todos } = (req.body ?? {}) as Record<string, unknown>;
        if (op === 'get' && typeof threadId === 'string') return res.json({ todos: getTodosForThread(threadId) });
        if (op === 'set' && (threadId === null || typeof threadId === 'string') && Array.isArray(todos) && todos.every(t => t && typeof t === 'object' && !Array.isArray(t))) {
            storeTodosFromGo(todos as TodoItem[], threadId);
            return res.json({ todos: [] });
        }
        res.status(400).end();
    });
}
