import type { ModelMessage } from 'ai';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * Fail open: the configured vision model describes images only for a main
 * model KNOWN not to see them. One no catalog knows gets the images itself.
 */

const state = vi.hoisted(() => ({
    vision: undefined as boolean | undefined,
    visionSetting: { enabled: true, model: 'p:vision-model' } as Record<string, unknown> | undefined,
    getAIModel: vi.fn(async () => null),
}));

vi.mock('./database-sqlite', () => ({
    databaseService: { getSettings: () => ({ settingsData: JSON.stringify({ visionModel: state.visionSetting }) }) },
}));
vi.mock('./ai-model', () => ({ getAIModelByProviderId: state.getAIModel }));
vi.mock('./model-capabilities', () => ({
    getModelCapabilitiesWithOverrides: async () => (state.vision === undefined ? { streaming: true } : { streaming: true, vision: state.vision }),
}));

import { preprocessImagesWithVisionModel } from './vision-model';

const messages: ModelMessage[] = [
    {
        role: 'user',
        content: [
            { type: 'text', text: 'what is this?' },
            { type: 'file', mediaType: 'image/png', filename: 'a.png', data: 'data:image/png;base64,AAAA' },
        ],
    },
];
const opts = { mainModelId: 'qwen-relay-x', mainProviderType: 'openai', mainModelString: 'p:qwen-relay-x' };

describe('preprocessImagesWithVisionModel', () => {
    beforeEach(() => {
        state.getAIModel.mockClear();
        state.visionSetting = { enabled: true, model: 'p:vision-model' };
        vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    });

    it('sends images to a model no catalog knows, even with a vision model set', async () => {
        state.vision = undefined;
        expect(await preprocessImagesWithVisionModel(messages, opts)).toBe(messages);
        expect(state.getAIModel).not.toHaveBeenCalled();
    });

    it('sends images to an unknown model with no vision model set', async () => {
        state.vision = undefined;
        state.visionSetting = undefined;
        expect(await preprocessImagesWithVisionModel(messages, opts)).toBe(messages);
    });

    it('routes a known text-only model through the vision model', async () => {
        state.vision = false;
        await preprocessImagesWithVisionModel(messages, opts);
        expect(state.getAIModel).toHaveBeenCalledWith('p', 'vision-model', expect.anything());
    });

    it('gives a known text-only model the notice when no vision model is set', async () => {
        state.vision = false;
        state.visionSetting = undefined;
        const out = await preprocessImagesWithVisionModel(messages, opts);
        expect(JSON.stringify(out)).not.toContain('data:image/png');
    });
});
