import { describe, expect, it } from 'vitest';
import { mentionsName } from './teamMentions';

describe('mentionsName', () => {
    it('matches the whole display name at an @, case-insensitively', () => {
        expect(mentionsName('@Been Test Member 明天下午三点交稿', 'Been Test Member')).toBe(true);
        expect(mentionsName('hey @been test member, tomorrow', 'Been Test Member')).toBe(true);
        expect(mentionsName('(@Been) 明天', 'Been')).toBe(true);
    });
    it('does not take a longer word or a bare name for a mention', () => {
        expect(mentionsName('@Been 明天', 'Ben')).toBe(false);
        expect(mentionsName('@Bennett 明天', 'Ben')).toBe(false);
        expect(mentionsName('Been 明天', 'Been')).toBe(false);
        expect(mentionsName('mail@been.dev', 'been')).toBe(false);
    });
    it('reads CJK names without a trailing boundary', () => {
        expect(mentionsName('@张三明天下午三点', '张三')).toBe(true);
        expect(mentionsName('@张三丰明天', '张三')).toBe(true);
    });
});
