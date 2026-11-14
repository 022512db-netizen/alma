// Golden generator for @ai-sdk/google (createGoogleGenerativeAI + the Gemini
// language model). Ids come from a per-case counter (id-0, id-1, ...).
import { createGoogleGenerativeAI } from '@ai-sdk/google';
import { runProviderCases } from './lib.mjs';

await runProviderCases('google', (c, fetch) => {
  let n = 0;
  const google = createGoogleGenerativeAI({
    apiKey: 'test-key',
    ...c.settings,
    fetch,
    generateId: () => `id-${n++}`,
  });
  return google(c.modelId ?? 'gemini-2.5-flash');
});
