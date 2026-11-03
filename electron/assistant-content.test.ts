import { describe, expect, it } from 'vitest';
import type { ModelMessage, UIMessage } from 'ai';

import {
    dropHollowAssistantModelMessages,
    dropHollowAssistantUIMessages,
    hasAssistantContentParts,
    isHollowAssistantModelMessage,
    isHollowAssistantUIMessage,
} from './assistant-content';

const ui = (id: string, role: UIMessage['role'], parts: unknown[]): UIMessage => ({ id, role, parts }) as unknown as UIMessage;
const mm = (message: unknown): ModelMessage => message as ModelMessage;

describe('hollow assistant UIMessages', () => {
    it('flags rows with only step-start, only reasoning, or only blank text', () => {
        expect(isHollowAssistantUIMessage(ui('a', 'assistant', []))).toBe(true);
        expect(isHollowAssistantUIMessage(ui('a', 'assistant', [{ type: 'step-start' }]))).toBe(true);
        expect(isHollowAssistantUIMessage(ui('a', 'assistant', [{ type: 'step-start' }, { type: 'reasoning', text: 'thinking...' }]))).toBe(true);
        expect(
            isHollowAssistantUIMessage(
                ui('a', 'assistant', [
                    { type: 'text', text: '  \n' },
                    { type: 'source-url', url: 'x' },
                ])
            )
        ).toBe(true);
    });

    it('keeps rows with text, a tool step or a file, and never flags user rows', () => {
        expect(
            isHollowAssistantUIMessage(
                ui('a', 'assistant', [
                    { type: 'reasoning', text: 'r' },
                    { type: 'text', text: 'hi' },
                ])
            )
        ).toBe(false);
        expect(isHollowAssistantUIMessage(ui('a', 'assistant', [{ type: 'step-start' }, { type: 'tool-bash', toolCallId: 'c', state: 'output-error' }]))).toBe(
            false
        );
        expect(isHollowAssistantUIMessage(ui('a', 'assistant', [{ type: 'dynamic-tool', toolCallId: 'c', state: 'output-available' }]))).toBe(false);
        expect(isHollowAssistantUIMessage(ui('a', 'assistant', [{ type: 'file', url: 'data:', mediaType: 'image/png' }]))).toBe(false);
        expect(isHollowAssistantUIMessage(ui('u', 'user', []))).toBe(false);
        expect(hasAssistantContentParts(undefined)).toBe(false);
    });

    it('drops only the hollow rows and returns the same array when there are none', () => {
        const clean = [ui('u1', 'user', [{ type: 'text', text: 'q' }]), ui('a1', 'assistant', [{ type: 'text', text: 'a' }])];
        expect(dropHollowAssistantUIMessages(clean)).toBe(clean);

        // The reported shape: an aborted turn left reasoning only, the next turn went on.
        const wedged = [
            ui('u1', 'user', [{ type: 'text', text: 'q1' }]),
            ui('a1', 'assistant', [{ type: 'step-start' }, { type: 'reasoning', text: 'let me think' }]),
            ui('u2', 'user', [{ type: 'text', text: 'q2' }]),
            ui('a2', 'assistant', [{ type: 'step-start' }]),
            ui('u3', 'user', [{ type: 'text', text: 'q3' }]),
        ];
        expect(dropHollowAssistantUIMessages(wedged).map(m => m.id)).toEqual(['u1', 'u2', 'u3']);
    });
});

describe('hollow assistant ModelMessages', () => {
    it('flags empty / blank / reasoning-only assistant content', () => {
        expect(isHollowAssistantModelMessage(mm({ role: 'assistant', content: '' }))).toBe(true);
        expect(isHollowAssistantModelMessage(mm({ role: 'assistant', content: [] }))).toBe(true);
        expect(
            isHollowAssistantModelMessage(
                mm({
                    role: 'assistant',
                    content: [
                        { type: 'reasoning', text: 'r' },
                        { type: 'text', text: ' ' },
                    ],
                })
            )
        ).toBe(true);
    });

    it('keeps text, tool calls and non-assistant messages', () => {
        expect(isHollowAssistantModelMessage(mm({ role: 'assistant', content: 'ok' }))).toBe(false);
        expect(
            isHollowAssistantModelMessage(
                mm({
                    role: 'assistant',
                    content: [
                        { type: 'reasoning', text: 'r' },
                        { type: 'tool-call', toolCallId: 'c', toolName: 'x', input: {} },
                    ],
                })
            )
        ).toBe(false);
        expect(isHollowAssistantModelMessage(mm({ role: 'user', content: '' }))).toBe(false);

        const messages = [
            mm({ role: 'user', content: 'q' }),
            mm({ role: 'assistant', content: [{ type: 'reasoning', text: 'r' }] }),
            mm({ role: 'user', content: 'go on' }),
        ];
        expect(dropHollowAssistantModelMessages(messages).map(m => m.role)).toEqual(['user', 'user']);
        const clean = [mm({ role: 'user', content: 'q' })];
        expect(dropHollowAssistantModelMessages(clean)).toBe(clean);
    });
});
