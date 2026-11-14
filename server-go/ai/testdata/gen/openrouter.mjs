// Goldens for @openrouter/ai-sdk-provider (createOpenRouter + the chat model).
// Case fields: settings {baseURL?, apiKey, headers?, appName?, appUrl?,
// api_keys?, compatibility?, extraBody?}, chatSettings? (OpenRouterChatSettings).
// Math.random is pinned to 0 so the bundled id generator yields
// "0000000000000000" (mirrored by Settings.GenerateID in golden_test.go).
import { createOpenRouter } from '@openrouter/ai-sdk-provider';
import { runProviderCases } from './lib.mjs';

Math.random = () => 0;

await runProviderCases('openrouter', (c, fetch) =>
  createOpenRouter({ ...(c.settings ?? {}), fetch }).chat(c.modelId, c.chatSettings ?? {}),
);
