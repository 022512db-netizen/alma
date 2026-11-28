import { describe, expect, it } from 'vitest';
import { couldBecomeNoOutputSentinel, isNoOutputNotice, isNoOutputSentinel, isSilentReply, isWholeNoOutputSentinel } from './noOutputReply';
// The cases every port (desktop-native Go, iOS, Android) is tested against too.
import cases from './noOutputReply.cases.json';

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

describe('shared cases (noOutputReply.cases.json)', () => {
    it.each(cases.text)('text $text', c => {
        expect(isWholeNoOutputSentinel(c.text)).toBe(c.whole);
        expect(couldBecomeNoOutputSentinel(c.text)).toBe(c.prefix);
        expect(isNoOutputSentinel(c.text)).toBe(c.any);
    });
    it.each(cases.messages)('message: $name', c => {
        const m = { role: c.role, parts: c.parts };
        expect(isSilentReply(m, c.metadata as Record<string, unknown>)).toBe(c.silent);
        expect(isSilentReply(m, c.metadata as Record<string, unknown>, { streaming: true })).toBe(c.silentStreaming);
    });
});

describe('isSilentReply', () => {
    it('streams the sentinel without ever showing it, and shows a real reply once it is one', () => {
        const at = (text: string, streaming: boolean) =>
            isSilentReply({ role: 'assistant', parts: [{ type: 'step-start' }, { type: 'text', text }] }, {}, { streaming });
        for (const partial of ['（', '（无', '（无输', '（无输出', '（无输出）']) expect(at(partial, true)).toBe(true);
        expect(at('（无输出）', false)).toBe(true);
        // A real reply that starts like it is held for a token or two, then shown for good.
        expect(at('(no output from', true)).toBe(true);
        expect(at('(no output from the linter, so the tree is clean)', true)).toBe(false);
        expect(at('(no output from the linter, so the tree is clean)', false)).toBe(false);
    });
});
