// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { formatDistance } from 'date-fns';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useMinuteNow } from './useMinuteNow';

beforeEach(() => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
});
afterEach(() => vi.restoreAllMocks());

it('updates the displayed conversation age without any conversation changes', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-09-13T13:11:00Z'));
    const element = document.createElement('div');
    const root = createRoot(element);
    function Age() {
        const now = useMinuteNow();
        return <span>{formatDistance(new Date('2026-09-13T13:10:00Z'), now)}</span>;
    }
    try {
        await act(() =>
            root.render(
                <>
                    <Age />
                    <Age />
                </>
            )
        );
        expect(element.textContent).toBe('1 minute1 minute');
        expect(vi.getTimerCount()).toBe(1);
        await act(() => vi.advanceTimersByTime(2700000));
        expect(element.textContent).toBe('about 1 hourabout 1 hour');
    } finally {
        await act(() => root.unmount());
        expect(vi.getTimerCount()).toBe(0);
        vi.useRealTimers();
    }
});

it('uses current time for a new message arriving between minute ticks', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-09-13T13:11:00Z'));
    const element = document.createElement('div');
    const root = createRoot(element);
    function Age({ sentAt }: { sentAt: string }) {
        const now = useMinuteNow();
        return <span>{formatDistance(new Date(sentAt), now)}</span>;
    }
    try {
        await act(() => root.render(<Age sentAt="2026-09-13T13:10:00Z" />));
        vi.setSystemTime(new Date('2026-09-13T13:11:50Z'));
        await act(() => root.render(<Age sentAt="2026-09-13T13:11:49Z" />));
        expect(element.textContent).toBe('less than a minute');
        expect(vi.getTimerCount()).toBe(1);
    } finally {
        await act(() => root.unmount());
        expect(vi.getTimerCount()).toBe(0);
        vi.useRealTimers();
    }
});
