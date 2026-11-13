import { describe, expect, it } from 'vitest';
import { isNoOutputNotice, isNoOutputSentinel } from './noOutputReply';

describe('isNoOutputSentinel', () => {
    it.each([
        '(no output)',
        '（无输出）',
        '(无输出)',
        '（無輸出）',
        '(出力なし)',
        '(No Output)',
        '"(no output)"',
        '**（无输出）**',
        '`(no output)`',
        '无输出',
        'Nothing to report.',
        '巡检完了，没什么新的。\n\n（无输出）',
        "I'll check the Slack tabs first.\n(no output)",
        '磁盘已满，只剩 197MB，我先清理空间，再让它继续干活。 (no output)',
        // A stray token the model let slip inside the bracket (X: Tomyu_2034).
        '(no output京)',
        '(no output dying)',
        '(no output Discussion)',
        '（无输出了）',
    ])('is silence: %s', text => expect(isNoOutputSentinel(text)).toBe(true));
    it.each([
        '',
        '   ',
        '这个命令无输出，所以我换了一种方式查。',
        '无需重复操作，三分钟已到。',
        'The build ran with no output errors.',
        '（无输出）之后我又查了一遍，发现 3 条新消息。',
        'The linter is clean (no output from eslint)',
        '(no output) — but the deploy log says the build failed twice, see above for details',
    ])('is a real reply: %s', text => expect(isNoOutputSentinel(text)).toBe(false));
});

describe('isNoOutputNotice', () => {
    const notice = (text: string) => ({ role: 'assistant', parts: [{ type: 'text', text }] });
    it('matches only posted notices that say nothing', () => {
        expect(isNoOutputNotice(notice('（无输出）'), { personal: { type: 'message' } })).toBe(true);
        expect(isNoOutputNotice(notice('（无输出）'), { personal: { type: 'routine' } })).toBe(true);
        // A turn the model streamed itself is not a notice: leave it be.
        expect(isNoOutputNotice(notice('（无输出）'), {})).toBe(false);
        expect(isNoOutputNotice({ role: 'user', parts: [{ type: 'text', text: '(no output)' }] }, { personal: {} })).toBe(false);
        expect(isNoOutputNotice(notice('Three things happened today.'), { personal: { type: 'message' } })).toBe(false);
    });
});
