import { describe, expect, it } from 'vitest';

import { getOpenCodeGoModelApiFormat, parseOpenCodeGoModels, resolveOpenCodeGoApiFormat, resolveOpenCodeGoBaseURL } from './opencode-go-provider';

describe('resolveOpenCodeGoBaseURL', () => {
    it('keeps Go requests off the balance-billed Zen endpoint', () => {
        expect(resolveOpenCodeGoBaseURL()).toBe('https://opencode.ai/zen/go/v1');
        expect(resolveOpenCodeGoBaseURL('https://opencode.ai/zen/v1/')).toBe('https://opencode.ai/zen/go/v1');
    });

    it('preserves intentional custom gateways', () => {
        expect(resolveOpenCodeGoBaseURL('https://gateway.example.com/opencode-go/')).toBe('https://gateway.example.com/opencode-go');
    });
});

describe('resolveOpenCodeGoApiFormat', () => {
    it('prefers live catalog SDK and endpoint metadata', () => {
        expect(resolveOpenCodeGoApiFormat('future-model', { provider: { npm: '@ai-sdk/anthropic' } })).toBe('anthropic');
        expect(resolveOpenCodeGoApiFormat('qwen-future', { provider: { npm: '@ai-sdk/openai-compatible' } })).toBe('openai-chat');
        expect(resolveOpenCodeGoApiFormat('future-model', { endpoint: 'https://opencode.ai/zen/go/v1/messages' })).toBe('anthropic');
    });

    it('falls back to the documented model families for old catalogs', () => {
        expect(resolveOpenCodeGoApiFormat('minimax-m3')).toBe('anthropic');
        expect(resolveOpenCodeGoApiFormat('qwen3.7-plus')).toBe('anthropic');
        expect(resolveOpenCodeGoApiFormat('kimi-k3')).toBe('openai-chat');
        expect(resolveOpenCodeGoApiFormat('deepseek-v4-pro')).toBe('openai-chat');
    });

    it('uses persisted per-model transport before family fallback', () => {
        expect(getOpenCodeGoModelApiFormat('custom-qwen', [{ id: 'custom-qwen', apiFormat: 'openai-chat' }])).toBe('openai-chat');
        expect(getOpenCodeGoModelApiFormat('custom-model', [{ id: 'custom-model', apiFormat: 'anthropic' }])).toBe('anthropic');
    });
});

describe('parseOpenCodeGoModels', () => {
    it('parses OpenAI-style catalogs and preserves protocol and capability metadata', () => {
        expect(
            parseOpenCodeGoModels({
                data: [
                    {
                        id: 'minimax-m3',
                        name: 'MiniMax M3',
                        description: 'Fast coding model',
                        provider: { npm: '@ai-sdk/anthropic', api: 'https://opencode.ai/zen/go/v1' },
                        limit: { context: 200_000, output: 32_000 },
                        attachment: true,
                        reasoning: true,
                        tool_call: true,
                    },
                ],
            })
        ).toEqual([
            {
                id: 'minimax-m3',
                name: 'MiniMax M3',
                description: 'Fast coding model',
                apiFormat: 'anthropic',
                contextWindow: 200_000,
                maxOutputTokens: 32_000,
                vision: true,
                reasoning: true,
                functionCalling: true,
            },
        ]);
    });

    it('accepts a direct array, skips invalid entries, and de-duplicates IDs', () => {
        expect(
            parseOpenCodeGoModels([
                { id: 'kimi-k3', display_name: 'Kimi K3', endpoint: '/chat/completions' },
                { id: 'kimi-k3', name: 'Duplicate' },
                { name: 'Missing ID' },
                null,
            ])
        ).toEqual([
            {
                id: 'kimi-k3',
                name: 'Kimi K3',
                apiFormat: 'openai-chat',
                contextWindow: undefined,
                maxOutputTokens: undefined,
                vision: undefined,
                reasoning: undefined,
                functionCalling: undefined,
            },
        ]);
    });
});
