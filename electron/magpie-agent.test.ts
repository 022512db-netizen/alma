import { describe, expect, it } from 'vitest';
import { magpieAgentUserAgent } from './magpie-agent';

describe('magpieAgentUserAgent', () => {
    it('names Alma first on a request with a Magpie gateway key', () => {
        const h = new Headers({ Authorization: 'Bearer sk-magpie-key-abc', 'User-Agent': 'ai-sdk/openai/3.0.1' });
        expect(magpieAgentUserAgent(h, '0.4.1243')).toBe('Alma/0.4.1243 ai-sdk/openai/3.0.1');
        expect(magpieAgentUserAgent(new Headers({ 'x-api-key': 'sk-magpie-old' }), '1.0')).toBe('Alma/1.0');
        expect(magpieAgentUserAgent(new Headers({ 'x-goog-api-key': 'sk-magpie-key-g' }), '')).toBe('Alma');
    });

    it('leaves other requests, and one that names Alma already, as they are', () => {
        expect(magpieAgentUserAgent(new Headers({ Authorization: 'Bearer sk-openai', 'User-Agent': 'ai-sdk/openai' }), '1')).toBeNull();
        expect(magpieAgentUserAgent(new Headers({ Authorization: 'Bearer magpie-alma' }), '1')).toBeNull();
        expect(magpieAgentUserAgent(new Headers({ Authorization: 'Bearer sk-magpie-key-a', 'User-Agent': 'Alma/1 x' }), '1')).toBeNull();
    });
});
