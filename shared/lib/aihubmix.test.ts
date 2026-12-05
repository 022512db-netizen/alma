import { describe, expect, it } from 'vitest';
import { AIHUBMIX_OPENAI_BASE_URL, isLegacyAihubmixBaseURL, resolveAihubmixOpenAIBaseURL } from './aihubmix';

describe('AiHubMix request URL', () => {
    it.each([undefined, null, '', 'https://aihubmix.com', 'https://aihubmix.com/', 'https://aihubmix.com/v1', 'https://aihubmix.com/v1/'])(
        'routes the old built-in value %s through the accessible backup domain',
        value => {
            expect(isLegacyAihubmixBaseURL(value)).toBe(true);
            expect(resolveAihubmixOpenAIBaseURL(value)).toBe(AIHUBMIX_OPENAI_BASE_URL);
        }
    );

    it('preserves a user-supplied proxy URL', () => {
        expect(isLegacyAihubmixBaseURL('https://gateway.example.com/openai/v1')).toBe(false);
        expect(resolveAihubmixOpenAIBaseURL('https://gateway.example.com/openai/v1/')).toBe('https://gateway.example.com/openai/v1');
    });
});
