// Goldens for @ai-sdk/deepseek (createDeepSeek + the DeepSeek chat model).
// Case fields: settings {baseURL?, apiKey, headers?}.
import { createDeepSeek } from '@ai-sdk/deepseek';
import { runProviderCases } from './lib.mjs';

await runProviderCases('deepseek', (c, fetch) => createDeepSeek({ ...(c.settings ?? {}), fetch }).chat(c.modelId));
