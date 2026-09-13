import { describe, expect, it, vi } from 'vitest';
import type { UIMessage } from 'ai';

vi.mock('./tool-model', () => ({
    getEffectiveToolModel: vi.fn(),
}));

vi.mock('./model-utils', () => ({
    parseModelString: vi.fn(),
}));

vi.mock('./ai-model', () => ({
    getAIModelByProviderId: vi.fn(),
}));

import { extractSuggestionsFromResponse } from './suggestion-generator';
import { generateSuggestionsWithToolModel } from './suggestion-generator';
import { getEffectiveToolModel } from './tool-model';
import { parseModelString } from './model-utils';
import { getAIModelByProviderId } from './ai-model';

function assistantText(text: string): UIMessage {
    return {
        id: 'm1',
        role: 'assistant',
        parts: [{ type: 'text', text }],
    };
}

const getEffectiveToolModelMock = vi.mocked(getEffectiveToolModel);
const parseModelStringMock = vi.mocked(parseModelString);
const getAIModelByProviderIdMock = vi.mocked(getAIModelByProviderId);

describe('extractSuggestionsFromResponse', () => {
    it('returns empty for completion/status updates without explicit choices', () => {
        const msg = assistantText('删了，push完了。现在 feat commit 就剩 12 增 8 删，清清爽爽。');
        expect(extractSuggestionsFromResponse(msg)).toEqual([]);
    });

    it('returns empty for informational numbered lists without choice prompt', () => {
        const msg = assistantText('我检查了三个文件：\n1. src/a.ts\n2. src/b.ts\n3. src/c.ts');
        expect(extractSuggestionsFromResponse(msg)).toEqual([]);
    });

    it('extracts explicit numbered choices when user is asked to choose', () => {
        const msg = assistantText('我可以这样做：\n1. 先修复 bug\n2. 先补测试\n请选择一个方案。');
        expect(extractSuggestionsFromResponse(msg)).toEqual(['先修复 bug', '先补测试']);
    });

    it('extracts explicit yes/no binary choices only when written in text', () => {
        const msg = assistantText('Do you want me to proceed with this change? (yes/no)');
        expect(extractSuggestionsFromResponse(msg)).toEqual(['Yes', 'No']);
    });
});

describe('generateSuggestionsWithToolModel', () => {
    it('does not fall back to regex extraction when tool model is unavailable', async () => {
        const msg = assistantText('我可以这样做：\n1. 先修复 bug\n2. 先补测试\n请选择一个方案。');
        getEffectiveToolModelMock.mockResolvedValueOnce({ model: '', isAutoDetected: true });

        const suggestions = await generateSuggestionsWithToolModel(msg);
        expect(suggestions).toEqual([]);
    });

    it('does not fall back to regex extraction when model string parsing fails', async () => {
        const msg = assistantText('Do you want me to proceed with this change? (yes/no)');
        getEffectiveToolModelMock.mockResolvedValueOnce({ model: 'bad-model-format', isAutoDetected: true });
        parseModelStringMock.mockReturnValueOnce(null);

        const suggestions = await generateSuggestionsWithToolModel(msg);
        expect(suggestions).toEqual([]);
    });

    it('does not fall back to regex extraction when provider is unavailable', async () => {
        const msg = assistantText('Do you want me to proceed with this change? (yes/no)');
        getEffectiveToolModelMock.mockResolvedValueOnce({ model: 'openai:gpt-5', isAutoDetected: true });
        parseModelStringMock.mockReturnValueOnce({ providerId: 'openai', modelId: 'gpt-5' });
        getAIModelByProviderIdMock.mockResolvedValueOnce(null);

        const suggestions = await generateSuggestionsWithToolModel(msg);
        expect(suggestions).toEqual([]);
    });
});
