// Goldens for @ai-sdk/openai's Responses model (createOpenAI().responses).
// Case fields: modelId (default gpt-4o), settings (extra createOpenAI
// settings: headers, organization, project). Source ids come from a per-case
// counter generateId ('id-0', 'id-1', ...), mirrored by the Go test.
import { createOpenAI } from '@ai-sdk/openai';
import { runProviderCases } from './lib.mjs';

await runProviderCases('openai-responses', (c, fetch) => {
  const model = createOpenAI({
    apiKey: 'test-key',
    baseURL: 'https://api.openai.test/v1',
    ...(c.settings ?? {}),
    fetch,
  }).responses(
    c.modelId ?? 'gpt-4o',
  );
  let n = 0;
  model.config.generateId = () => 'id-' + n++;
  return model;
});
