import { describe, expect, it } from 'vitest';
import { announcedNextStep } from './announced-next-step';

const stop = (text: string) => announcedNextStep({ finishReason: 'stop', toolCalls: [], text });

// The same cases as server-go TestAnnouncedNextStep.
describe('announcedNextStep', () => {
    it('continues a step that announced what it would do and stopped', () => {
        expect(stop('同时我先排查 19 的 .bashrc 有没有拖慢启动的东西：')).toBe(true);
        expect(stop('**Next, checking the logs:**\n')).toBe(true);
    });

    // Discord: fan — 它会说好的，然后就没有下文了.
    it('continues a step whose last clause says it is about to act', () => {
        for (const t of ['好的，我来看一下。', '好的，我这就去改', '收到，马上处理', '明白了。让我先看看日志', '好，我先跑一下测试。', '正在处理…', 'OK, let me check the logs.', "Sure, I'll fix it now.", 'Got it. I will now run the tests']) {
            expect(stop(t), t).toBe(true);
        }
    });

    it('leaves a finished answer, an offer, a sign-off, a question, a step that called a tool, and other stops alone', () => {
        for (const t of [
            'Done. Everything works.',
            '已修好，测试都通过了。',
            '如果需要，我来改一下文档。',
            "If you want, I'll update the docs.",
            '我先到这，有问题再找我。',
            '后面我继续盯着。',
            '要我现在去改吗？',
            'Let me know if anything else breaks.',
            "I'll be here if you need anything.",
            '我改好了。',
            '好的',
        ]) {
            expect(stop(t), t).toBe(false);
        }
        expect(announcedNextStep({ finishReason: 'stop', toolCalls: [{}], text: 'Running it:' })).toBe(false);
        expect(announcedNextStep({ finishReason: 'length', toolCalls: [], text: 'Running it:' })).toBe(false);
        expect(announcedNextStep(undefined)).toBe(false);
    });
});
