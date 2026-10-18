/** @vitest-environment jsdom */

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { openHttpLink } = vi.hoisted(() => ({ openHttpLink: vi.fn() }));

vi.mock('@/hooks/useOpenHttpLink', () => ({
    useOpenHttpLink: () => openHttpLink,
}));

import { AsyncCode } from './async-code-block';

const inlineNode = { position: { start: { line: 1 }, end: { line: 1 } } };

describe('inline code URLs', () => {
    let host: HTMLDivElement;
    let root: Root;

    beforeEach(() => {
        vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
        openHttpLink.mockReset();
        host = document.createElement('div');
        document.body.appendChild(host);
        root = createRoot(host);
    });

    afterEach(async () => {
        await act(async () => root.unmount());
        host.remove();
        vi.unstubAllGlobals();
    });

    it('renders a URL in backticks as a real, clickable link', async () => {
        await act(async () => root.render(<AsyncCode node={inlineNode as never}>{'https://example.com/a?b=1'}</AsyncCode>));

        const link = host.querySelector('a');
        expect(link?.getAttribute('href')).toBe('https://example.com/a?b=1');
        expect(link?.querySelector('code')?.textContent).toBe('https://example.com/a?b=1');
        link?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
        expect(openHttpLink).toHaveBeenCalledOnce();
    });

    it('leaves ordinary inline code alone', async () => {
        await act(async () => root.render(<AsyncCode node={inlineNode as never}>{'npm run dev'}</AsyncCode>));

        expect(host.querySelector('a')).toBeNull();
        expect(host.querySelector('code')?.textContent).toBe('npm run dev');
    });
});
