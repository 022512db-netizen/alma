import { describe, expect, it } from 'vitest';
import { compileCustomRules, redactPII } from './piiRedactor';

describe('redactPII custom rules', () => {
    it('redacts what the user asked for — a phone number and an ID number', () => {
        const text = '联系 13812345678，身份证 11010519491231002X，订单 20261121';
        const { redacted, hits } = redactPII(text, { customRules: ['1[3-9]\\d{9}', '\\d{17}[\\dXx]'] });
        expect(redacted).toBe('联系 [REDACTED:CUSTOM]，身份证 [REDACTED:CUSTOM]，订单 20261121');
        expect(hits.CUSTOM).toBe(2);
    });

    it('takes a line that is not a regex as literal text', () => {
        const { redacted } = redactPII('project (secret) plan', { customRules: ['(secret'] });
        expect(redacted).toBe('project [REDACTED:CUSTOM]) plan');
    });

    it('skips blank lines and rules that only match nothing', () => {
        expect(compileCustomRules(['', '   '])).toHaveLength(0);
        const { redacted, hits } = redactPII('abc', { customRules: ['x*'] });
        expect(redacted).toBe('abc');
        expect(hits.CUSTOM).toBeUndefined();
    });

    it('keeps the built-in patterns working alongside', () => {
        const { redacted } = redactPII('key sk-abc123def456ghi789jkl012mno tel 13900000000', { customRules: ['1[3-9]\\d{9}'] });
        expect(redacted).toBe('key [REDACTED:API_KEY] tel [REDACTED:CUSTOM]');
    });
});
