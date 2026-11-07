// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { SWRConfig } from 'swr';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { BroadcastMessage } from '@/services';

const mocks = vi.hoisted(() => ({
    listeners: [] as Array<(message: BroadcastMessage) => void>,
    resolveThreads: null as ((threads: unknown[]) => void) | null,
}));

vi.mock('react-router-dom', () => ({ useNavigate: () => vi.fn() }));
vi.mock('@/services', () => ({}));
vi.mock('@/lib/newChatThreads', () => ({
    newChatThreadManager: {
        getThreads: () =>
            new Promise(resolve => {
                mocks.resolveThreads = resolve;
            }),
        addListener: (listener: (message: BroadcastMessage) => void) => {
            mocks.listeners.push(listener);
            return () => {};
        },
    },
}));

import { useThreads } from './useThreads';

beforeEach(() => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    mocks.listeners.length = 0;
    mocks.resolveThreads = null;
});
afterEach(() => vi.restoreAllMocks());

it('keeps the first thread list when a WS patch arrives while it is loading', async () => {
    const element = document.createElement('div');
    const root = createRoot(element);
    let threadIds: string[] = [];
    function Probe() {
        threadIds = useThreads().threads.map(thread => thread.id);
        return null;
    }
    try {
        await act(() =>
            root.render(
                <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0 }}>
                    <Probe />
                </SWRConfig>
            )
        );
        expect(mocks.resolveThreads).not.toBeNull();

        // The server pushes generating_snapshot as soon as the thread socket
        // connects, which on a slow start lands before /api/threads answers.
        await act(async () => {
            for (const listener of mocks.listeners) listener({ type: 'generating_snapshot', data: { ids: [] } } as BroadcastMessage);
            for (const listener of mocks.listeners) listener({ type: 'thread_generating', data: { id: 't1', isGenerating: false } } as BroadcastMessage);
        });
        await act(async () => {
            mocks.resolveThreads?.([{ id: 't1', title: 'One', updatedAt: '2026-10-14T00:00:00Z' }]);
        });

        expect(threadIds).toEqual(['t1']);
    } finally {
        await act(() => root.unmount());
    }
});

it('keeps the spinner when a stale thread_updated lands after thread_generating', async () => {
    const element = document.createElement('div');
    const root = createRoot(element);
    let generating: Record<string, boolean | undefined> = {};
    function Probe() {
        generating = Object.fromEntries(useThreads().threads.map(thread => [thread.id, thread.isGenerating]));
        return null;
    }
    const send = (message: unknown) => {
        for (const listener of mocks.listeners) listener(message as BroadcastMessage);
    };
    try {
        await act(() =>
            root.render(
                <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0 }}>
                    <Probe />
                </SWRConfig>
            )
        );
        await act(async () => {
            mocks.resolveThreads?.([{ id: 't1', title: 'One', updatedAt: '2026-10-14T00:00:00Z', isGenerating: false }]);
        });

        // The turn's start: the server sends the pre-turn row as thread_updated,
        // then thread_generating:true; the client applies them in reverse order.
        await act(async () => send({ type: 'thread_generating', data: { id: 't1', isGenerating: true } }));
        await act(async () => send({ type: 'thread_updated', data: { id: 't1', title: 'Renamed', updatedAt: '2026-10-15T00:00:00Z', isGenerating: false } }));
        expect(generating.t1).toBe(true);

        await act(async () => send({ type: 'thread_generating', data: { id: 't1', isGenerating: false } }));
        expect(generating.t1).toBe(false);
    } finally {
        await act(() => root.unmount());
    }
});

it('never lets a thread_updated broadcast put a hidden cron thread into the list', async () => {
    const element = document.createElement('div');
    const root = createRoot(element);
    let threadIds: string[] = [];
    function Probe() {
        threadIds = useThreads().threads.map(thread => thread.id);
        return null;
    }
    const send = (message: unknown) => {
        for (const listener of mocks.listeners) listener(message as BroadcastMessage);
    };
    try {
        await act(() =>
            root.render(
                <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0 }}>
                    <Probe />
                </SWRConfig>
            )
        );
        // GET /api/threads already leaves cron runs out.
        await act(async () => {
            mocks.resolveThreads?.([{ id: 't1', title: 'One', updatedAt: '2026-10-14T00:00:00Z' }]);
        });

        // A routine run's side thread gets a message: the server broadcasts its row.
        await act(async () =>
            send({
                type: 'thread_updated',
                data: { id: 'cron1', title: '⏰ Cron: daily check', metadata: { isCron: true }, updatedAt: '2026-10-15T00:00:00Z' },
            })
        );
        // Legacy cron thread: title prefix only.
        await act(async () => send({ type: 'thread_updated', data: { id: 'cron2', title: '⏰ Cron: old job', updatedAt: '2026-10-15T00:00:00Z' } }));
        // Prompt-app threads are left out of the list too.
        await act(async () => send({ type: 'thread_updated', data: { id: 'app1', title: 'App', promptAppId: 'p1', updatedAt: '2026-10-15T00:00:00Z' } }));
        expect(threadIds).toEqual(['t1']);

        // A normal thread still joins the list from a broadcast.
        await act(async () => send({ type: 'thread_updated', data: { id: 't2', title: 'Two', updatedAt: '2026-10-15T00:00:00Z' } }));
        expect(threadIds).toEqual(['t2', 't1']);
    } finally {
        await act(() => root.unmount());
    }
});
