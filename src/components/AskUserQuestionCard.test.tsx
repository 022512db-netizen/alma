// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
const mocks = vi.hoisted(() => ({ respond: vi.fn(), record: vi.fn() }));
vi.mock('@/hooks', () => ({
    usePendingUserQuestionsByThread: () => new Map(),
    respondToUserQuestion: mocks.respond,
    recordResolvedUserQuestion: mocks.record,
    useResolvedUserQuestion: () => undefined,
}));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, fallback?: string) => fallback || key }) }));
import { AskUserQuestionCard } from './AskUserQuestionCard';
import type { PendingUserQuestion } from '@/hooks/usePendingUserQuestions';
const question: PendingUserQuestion = {
    requestId: 'one',
    source: 'claude',
    threadId: 'thread-one',
    createdAt: 1,
    metadata: { toolCallId: 'call-one' },
    questions: [{ header: 'Fixture', question: '选择标记', multiSelect: false, allowCustomAnswer: true, options: [{ label: '甲' }, { label: '乙' }] }],
};
let unmount = async () => {};
afterEach(async () => {
    await unmount();
    vi.resetAllMocks();
});
const render = async () => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    const element = document.createElement('div');
    document.body.append(element);
    const root = createRoot(element);
    unmount = async () => {
        await act(() => root.unmount());
        element.remove();
    };
    await act(() => root.render(<AskUserQuestionCard question={question} />));
    const option = Array.from(element.querySelectorAll('button')).find(button => button.textContent === '甲');
    if (!option) throw new Error('Option not rendered');
    await act(() => option.click());
    const submit = element.querySelector<HTMLButtonElement>('button[aria-label="Submit"]');
    return { element, submit: submit || Array.from(element.querySelectorAll('button')).find(button => button.textContent?.includes('Submit')) };
};
describe('question submission needs a real host receipt', () => {
    it('does not mark an answer resolved before acknowledgement', async () => {
        let resolve: (() => void) | undefined;
        mocks.respond.mockImplementation(
            () =>
                new Promise<void>(done => {
                    resolve = done;
                })
        );
        const { submit } = await render();
        if (!submit) throw new Error('Submit button not rendered');
        await act(async () => {
            submit.click();
            await Promise.resolve();
        });
        expect(mocks.record).not.toHaveBeenCalled();
        await act(async () => resolve?.());
        expect(mocks.record).toHaveBeenCalledWith(
            expect.objectContaining({
                requestId: 'one',
                threadId: 'thread-one',
                toolCallId: 'call-one',
                action: 'accept',
                answers: [{ selected: ['甲'], custom: undefined }],
            })
        );
    });
    it('keeps the card and draft on failure, and allows a successful retry', async () => {
        mocks.respond.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
        const { element, submit } = await render();
        if (!submit) throw new Error('Submit button not rendered');
        await act(async () => {
            submit.click();
            await Promise.resolve();
        });
        expect(element.querySelector('[role="alert"]')?.textContent).toContain('Could not submit');
        expect(mocks.record).not.toHaveBeenCalled();
        expect(submit.disabled).toBe(false);
        await act(async () => {
            submit.click();
            await Promise.resolve();
        });
        expect(mocks.record).toHaveBeenCalledOnce();
        expect(element.querySelector('[role="alert"]')).toBeNull();
    });
});
