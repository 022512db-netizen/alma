/** @vitest-environment jsdom */

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { PromptInput } from './prompt-input';

describe('PromptInput file drop', () => {
    let host: HTMLDivElement;
    let root: Root;

    beforeEach(() => {
        vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
        host = document.createElement('div');
        document.body.appendChild(host);
        root = createRoot(host);
    });

    afterEach(async () => {
        await act(async () => root.unmount());
        host.remove();
        vi.unstubAllGlobals();
    });

    it('attaches an unlisted local file by path instead of silently rejecting it', async () => {
        const onFileDrop = vi.fn();
        const file = Object.assign(new File(['sheet'], 'forecast.xlsx'), {
            path: '/tmp/forecast.xlsx',
        });

        await act(async () => {
            root.render(
                <PromptInput onFileDrop={onFileDrop} accept="image/*,.pdf,.txt">
                    <button type="submit">Send</button>
                </PromptInput>
            );
        });

        const event = new Event('drop', { bubbles: true, cancelable: true });
        Object.defineProperty(event, 'dataTransfer', {
            value: { files: [file], types: ['Files'] },
        });

        await act(async () => {
            host.querySelector('form')?.dispatchEvent(event);
            await Promise.resolve();
        });

        expect(event.defaultPrevented).toBe(true);
        expect(onFileDrop).toHaveBeenCalledWith(file, undefined, 'application/octet-stream', '/tmp/forecast.xlsx');
    });
});
