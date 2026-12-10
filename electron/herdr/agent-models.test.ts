import { describe, expect, it } from 'vitest';
import { agentLaunch, agyListedModels, codexCatalogModels, grokCatalogModels, ompListedModels, piListedModels } from './agent-models';

describe('agent models', () => {
    it("lists the models Codex's catalog shows, not the hidden ones, with their levels", () => {
        const text = JSON.stringify({
            models: [
                {
                    slug: 'gpt-6.2-sol',
                    display_name: 'GPT-6.2-Sol',
                    visibility: 'list',
                    description: 'Fast, go-to model.',
                    default_reasoning_level: 'low',
                    supported_reasoning_levels: [{ effort: 'low' }, { effort: 'high' }, null],
                },
                { slug: 'gpt-reserve', display_name: 'GPT-Reserve', visibility: 'hide' },
                { slug: 'gpt-6-luna', display_name: 'gpt-6-luna', visibility: 'list' },
            ],
        });
        expect(codexCatalogModels(text)).toEqual([
            { id: 'gpt-6.2-sol', label: 'GPT-6.2-Sol', description: 'Fast, go-to model.', efforts: ['low', 'high'], defaultEffort: 'low' },
            { id: 'gpt-6-luna' },
        ]);
        expect(codexCatalogModels('not json')).toEqual([]);
    });

    it("reads pi's model table as provider/model, and the ones that don't think", () => {
        const text = [
            'provider      model                 context  max-out  thinking  images',
            'anthropic     claude-opus-5-5       1M       128K     yes       yes',
            'openrouter    z-ai/glm-5            200K     64K      no        no',
            '',
        ].join('\n');
        expect(piListedModels(text)).toEqual([
            { id: 'anthropic/claude-opus-5-5', label: 'claude-opus-5-5', group: 'anthropic' },
            { id: 'openrouter/z-ai/glm-5', label: 'z-ai/glm-5', group: 'openrouter', efforts: [] },
        ]);
    });

    it("reads omp's JSON list by selector", () => {
        const text = JSON.stringify({
            models: [
                { provider: 'magpie', kind: 'chat', id: 'agy-tui/opus', selector: 'magpie/agy-tui/opus', name: 'Opus', reasoning: true, thinking: ['low', 'high'] },
                { provider: 'magpie', kind: 'chat', id: 'orch', selector: 'magpie/orch', name: 'Orchestrator', reasoning: false, thinking: [] },
                { provider: 'magpie', kind: 'image', id: 'img', selector: 'magpie/img' },
            ],
        });
        expect(ompListedModels(text)).toEqual([
            { id: 'magpie/agy-tui/opus', label: 'Opus', group: 'magpie', efforts: ['low', 'high'] },
            { id: 'magpie/orch', label: 'Orchestrator', group: 'magpie', efforts: [] },
        ]);
        expect(ompListedModels('nope')).toEqual([]);
    });

    it("reads agy's id<TAB>name lines", () => {
        expect(agyListedModels('Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\nbad line\nx\tx\n')).toEqual([
            { id: 'gemini-4-neon-high', label: 'Gemini 4 Neon (High)' },
            { id: 'x' },
        ]);
    });

    it("reads Grok Build's catalog in its order, without hidden models", () => {
        const text = JSON.stringify({
            models: {
                'grok-4.7': {
                    info: {
                        id: 'grok-4.7',
                        name: 'Grok 4.7',
                        description: 'Latest',
                        supports_reasoning_effort: true,
                        reasoning_efforts: [
                            { value: 'high', default: true },
                            { value: 'low', default: false },
                        ],
                    },
                },
                hidden: { info: { id: 'hidden', hidden: true } },
                fast: { info: { id: 'grok-fast', name: 'grok-fast', supports_reasoning_effort: false } },
            },
        });
        expect(grokCatalogModels(text)).toEqual([
            { id: 'grok-4.7', label: 'Grok 4.7', description: 'Latest', efforts: ['low', 'high'], defaultEffort: 'high' },
            { id: 'grok-fast', efforts: [] },
        ]);
    });

    it('says how each agent starts on a model and a level', async () => {
        const claude = await agentLaunch('claude');
        expect(claude.models[0]).toEqual({ id: 'opus', label: 'Opus' });
        expect(claude.efforts).toEqual(['low', 'medium', 'high', 'xhigh', 'max']);
        expect(claude.launch).toEqual({ model: ['--model', '{model}'], effort: ['--effort', '{effort}'] });
        expect((await agentLaunch('devin')).launch).toBeUndefined();
        expect((await agentLaunch('opencode')).launch).toBeUndefined();
    });
});
