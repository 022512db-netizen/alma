import { describe, expect, it } from 'vitest';
import { createAihubmix } from '@aihubmix/ai-sdk-provider';
import {
    AIHUBMIX_OPENAI_BASE_URL,
    AIHUBMIX_REQUEST_ROOT_URL,
    isLegacyAihubmixBaseURL,
    resolveAihubmixOpenAIBaseURL,
    resolveAihubmixSdkRootURL,
} from './aihubmix';

describe('AiHubMix request URL', () => {
    it.each([undefined, null, '', 'https://aihubmix.com', 'https://aihubmix.com/', 'https://aihubmix.com/v1', 'https://aihubmix.com/v1/'])(
        'routes the old built-in value %s through the accessible backup domain',
        value => {
            expect(isLegacyAihubmixBaseURL(value)).toBe(true);
            expect(resolveAihubmixOpenAIBaseURL(value)).toBe(AIHUBMIX_OPENAI_BASE_URL);
            expect(resolveAihubmixSdkRootURL(value)).toBe(AIHUBMIX_REQUEST_ROOT_URL);
        }
    );

    it('preserves a user-supplied proxy URL', () => {
        expect(isLegacyAihubmixBaseURL('https://gateway.example.com/openai/v1')).toBe(false);
        expect(resolveAihubmixOpenAIBaseURL('https://gateway.example.com/openai/v1/')).toBe('https://gateway.example.com/openai/v1');
        expect(resolveAihubmixSdkRootURL('https://gateway.example.com/openai/v1/')).toBe('https://gateway.example.com/openai');
    });

    it('makes the SDK send a built-in chat request to the backup domain', async () => {
        let requestURL = '';
        const aihubmix = createAihubmix({
            apiKey: 'test',
            baseURL: resolveAihubmixSdkRootURL(),
            fetch: async input => {
                requestURL = String(input);
                throw new Error('request captured');
            },
        });

        await expect(
            aihubmix('gpt-4o-mini').doGenerate({
                prompt: [{ role: 'user', content: [{ type: 'text', text: 'hello' }] }],
            })
        ).rejects.toThrow('request captured');

        expect(requestURL).toBe('https://api.inferera.com/v1/chat/completions');
    });
});
