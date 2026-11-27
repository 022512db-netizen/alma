import { describe, expect, it } from 'vitest';
import { announcedNextStep } from './announced-next-step';

describe('announcedNextStep', () => {
    it('continues a step that announced what it would do and stopped', () => {
        expect(announcedNextStep({ finishReason: 'stop', toolCalls: [], text: '同时我先排查 19 的 .bashrc 有没有拖慢启动的东西：' })).toBe(true);
        expect(announcedNextStep({ finishReason: 'stop', toolCalls: [], text: '**Next, checking the logs:**\n' })).toBe(true);
    });

    it('leaves a finished answer, a step that called a tool, and other stops alone', () => {
        expect(announcedNextStep({ finishReason: 'stop', toolCalls: [], text: 'Done. Everything works.' })).toBe(false);
        expect(announcedNextStep({ finishReason: 'stop', toolCalls: [{}], text: 'Running it:' })).toBe(false);
        expect(announcedNextStep({ finishReason: 'length', toolCalls: [], text: 'Running it:' })).toBe(false);
        expect(announcedNextStep(undefined)).toBe(false);
    });
});
