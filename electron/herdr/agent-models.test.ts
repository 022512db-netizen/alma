import { describe, expect, it } from 'vitest';
import { codexCatalogModels, piListedModels } from './agent-models';

describe('agent models', () => {
    it("lists the models Codex's catalog shows, not the hidden ones", () => {
        const text = JSON.stringify({
            models: [
                { slug: 'gpt-6.2-sol', display_name: 'GPT-6.2-Sol', visibility: 'list' },
                { slug: 'gpt-reserve', display_name: 'GPT-Reserve', visibility: 'hide' },
                { slug: 'gpt-6-luna', display_name: 'gpt-6-luna', visibility: 'list' },
            ],
        });
        expect(codexCatalogModels(text)).toEqual([{ id: 'gpt-6.2-sol', label: 'GPT-6.2-Sol' }, { id: 'gpt-6-luna' }]);
        expect(codexCatalogModels('not json')).toEqual([]);
    });

    it("reads pi's model table as provider/model", () => {
        const text = [
            'provider      model                 context  max-out  thinking  images',
            'anthropic     claude-opus-5-5       1M       128K     yes       yes',
            'openrouter    z-ai/glm-5            200K     64K      yes       no',
            '',
        ].join('\n');
        expect(piListedModels(text)).toEqual([
            { id: 'anthropic/claude-opus-5-5', label: 'claude-opus-5-5', group: 'anthropic' },
            { id: 'openrouter/z-ai/glm-5', label: 'z-ai/glm-5', group: 'openrouter' },
        ]);
    });
});
