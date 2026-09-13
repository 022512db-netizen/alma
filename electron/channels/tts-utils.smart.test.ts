import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({ toolModel: vi.fn(), resolveModel: vi.fn(), generateText: vi.fn() }));
vi.mock('../database-sqlite', () => ({ databaseService: {} }));
vi.mock('../tool-model', () => ({ getEffectiveToolModel: mocks.toolModel }));
vi.mock('../model-utils', () => ({ parseModelString: (value: string) => ({ providerId: value.split(':')[0], modelId: value.split(':').slice(1).join(':') }) }));
vi.mock('../ai-model', () => ({ getAIModelByProviderId: mocks.resolveModel }));
vi.mock('ai', () => ({ generateText: mocks.generateText }));
import { shouldSendVoiceSmart } from './tts-utils';

beforeEach(() => vi.resetAllMocks());
describe('smart voice model resolution shared by all channels', () => {
    it('waits for the actual model instead of passing a Promise to the SDK', async () => {
        mocks.toolModel.mockResolvedValue({ model: 'fixture:namespace:model' });
        const model = { modelId: 'namespace:model' };
        let resolve: ((value: typeof model) => void) | undefined;
        mocks.resolveModel.mockReturnValue(
            new Promise<typeof model>(done => {
                resolve = done;
            })
        );
        mocks.generateText.mockResolvedValue({ text: 'VOICE' });
        const decision = shouldSendVoiceSmart('你好', false, true, '[fixture]: 早上好');
        await vi.waitFor(() => expect(mocks.resolveModel).toHaveBeenCalledWith('fixture', 'namespace:model'));
        expect(mocks.generateText).not.toHaveBeenCalled();
        if (!resolve) throw new Error('Model resolver was not called');
        resolve(model);
        expect(await decision).toBe(true);
        expect(mocks.generateText.mock.calls[0][0].model).toBe(model);
        expect(mocks.generateText.mock.calls[0][0].prompt).toContain('[fixture]: 早上好');
    });
    it('does not call the SDK when no model resolves', async () => {
        mocks.toolModel.mockResolvedValue({ model: 'fixture:missing' });
        mocks.resolveModel.mockResolvedValue(null);
        expect(await shouldSendVoiceSmart('你好', false, false)).toBe(false);
        expect(mocks.generateText).not.toHaveBeenCalled();
    });
    it('does not make a model request for the existing voice-input rule', async () => {
        expect(await shouldSendVoiceSmart('你好', true, false)).toBe(true);
        expect(mocks.toolModel).not.toHaveBeenCalled();
        expect(mocks.generateText).not.toHaveBeenCalled();
    });
    it('returns a text decision when model initialization fails', async () => {
        mocks.toolModel.mockResolvedValue({ model: 'fixture:unavailable' });
        mocks.resolveModel.mockRejectedValue(new Error('fixture unavailable'));
        expect(await shouldSendVoiceSmart('你好', false, false)).toBe(false);
        expect(mocks.generateText).not.toHaveBeenCalled();
    });
});
