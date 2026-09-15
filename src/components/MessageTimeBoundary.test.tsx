// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, it } from 'vitest';
import { MessageTimeBoundary } from './MessageTimeBoundary';

async function render(props: Parameters<typeof MessageTimeBoundary>[0]) {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    const element = document.createElement('div');
    const root = createRoot(element);
    await act(() => root.render(<MessageTimeBoundary {...props} />));
    return { element, unmount: () => act(() => root.unmount()) };
}

it('shows a calendar boundary only when the day changes between two messages', async () => {
    const changed = await render({ message: { createdAt: '2026-09-13T12:00:00Z' }, previous: { createdAt: '2026-09-10T12:00:00Z' } });
    expect(changed.element.querySelectorAll('time')).toHaveLength(1);
    expect(changed.element.querySelector('time')?.getAttribute('dateTime')).toBe('2026-09-13');
    await changed.unmount();

    const sameDay = await render({ message: { createdAt: '2026-09-13T12:05:00Z' }, previous: { createdAt: '2026-09-13T12:00:00Z' } });
    expect(sameDay.element.querySelector('time')).toBeNull();
    await sameDay.unmount();
});

it('renders nothing above the first message of a thread', async () => {
    const first = await render({ message: { createdAt: '2026-09-13T12:00:00Z' } });
    expect(first.element.innerHTML).toBe('');
    await first.unmount();
});
