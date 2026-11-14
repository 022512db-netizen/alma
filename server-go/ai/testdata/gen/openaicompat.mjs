// Goldens for @ai-sdk/openai-compatible (chat model + createOpenAICompatible).
// Case fields: settings {name, baseURL, apiKey?, headers?, queryParams?,
// includeUsage?, supportsStructuredOutputs?, transform?, extractor?}.
// transform/extractor select the presets mirrored in openaicompat/golden_test.go.
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';
import { runProviderCases } from './lib.mjs';

const fingerprint = raw => raw?.system_fingerprint ?? null;

const extractor = {
  extractMetadata: async ({ parsedBody }) => ({ test: { systemFingerprint: fingerprint(parsedBody) } }),
  createStreamExtractor: () => {
    let fp = null;
    return {
      processChunk(raw) {
        const v = raw?.system_fingerprint;
        if (v != null) fp = v;
      },
      buildMetadata: () => ({ test: { systemFingerprint: fp } }),
    };
  },
};

await runProviderCases('openaicompat', (c, fetch) => {
  const { transform, extractor: useExtractor, ...s } = c.settings ?? {};
  const provider = createOpenAICompatible({
    ...s,
    fetch,
    ...(transform ? { transformRequestBody: args => ({ ...args, custom_flag: true }) } : {}),
    ...(useExtractor ? { metadataExtractor: extractor } : {}),
  });
  return provider.chatModel(c.modelId);
});
