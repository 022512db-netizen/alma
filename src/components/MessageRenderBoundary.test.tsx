// @vitest-environment jsdom
import { act, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, it, vi } from 'vitest';
import type { ChatMessage } from '@/types/chat';
import { MessageRenderBoundary } from './MessageRenderBoundary';

vi.mock('@/hooks/useI18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }));

const msg = (id: string, text: string) => ({ id, message: { id, role: 'user', parts: [{ type: 'text', text }] } }) as unknown as ChatMessage;

let showExtra: (v: boolean) => void = () => {};

// Inserting <b> before the second <span> makes React call parent.insertBefore(b, span2).
// Detaching span2 behind React's back turns that commit into a NotFoundError, the same
// failure that blanked a whole window when it happened inside a message card.
function Fragile() {
    const [extra, setExtra] = useState(false);
    showExtra = setExtra;
    return (
        <div className="fragile">
            <span>one</span>
            {extra && <b>extra</b>}
            <span className="two">two</span>
        </div>
    );
}

it('keeps a commit-phase DOM error inside the failing message', async () => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
    const element = document.createElement('div');
    const root = createRoot(element);
    await act(() =>
        root.render(
            <div>
                <MessageRenderBoundary message={msg('bad', '| a |\n<br>raw text')}>
                    <Fragile />
                </MessageRenderBoundary>
                <MessageRenderBoundary message={msg('good', 'fine')}>
                    <p className="sibling">still here</p>
                </MessageRenderBoundary>
            </div>
        )
    );

    element.querySelector('.two')!.remove();
    await act(() => showExtra(true));

    expect(element.querySelector('.fragile')).toBeNull();
    expect(element.textContent).toContain('chat.renderFailed.title');
    expect(element.textContent).toContain('<br>raw text');
    expect(element.querySelector('.sibling')?.textContent).toBe('still here');
    expect(consoleError.mock.calls.some(call => String(call[0]).includes('[MessageRenderBoundary] message bad'))).toBe(true);

    consoleError.mockRestore();
    await act(() => root.unmount());
});
