// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, it } from 'vitest';
import { MessageTimeBoundary } from './MessageTimeBoundary';
it('shows a calendar boundary and lets the user reveal the exact persisted send time', async () => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    const element = document.createElement('div');
    const root = createRoot(element);
    await act(() => root.render(<MessageTimeBoundary message={{ createdAt: '2026-09-13T01:00:00Z' }} previous={{ createdAt: '2026-09-10T01:00:00Z' }} />));
    expect(element.querySelectorAll('time')).toHaveLength(2);
    const button = element.querySelector('button')!;
    await act(() => button.click());
    expect(button.getAttribute('aria-expanded')).toBe('true');
    expect(button.querySelector('time')?.getAttribute('dateTime')).toBe('2026-09-13T01:00:00.000Z');
    await act(() => root.unmount());
});
