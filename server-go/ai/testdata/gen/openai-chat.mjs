// Goldens for @ai-sdk/openai's Chat Completions model (createOpenAI().chat).
// Case fields: settings (createOpenAI settings minus fetch), env (process.env
// for the case; OPENAI_* are cleared first), modelId.
import { createOpenAI } from '@ai-sdk/openai';
import { runProviderCases } from './lib.mjs';

const ENV = ['OPENAI_API_KEY', 'OPENAI_BASE_URL'];

await runProviderCases('openai-chat', (c, fetch) => {
  // Settings are read lazily (per request); cases run one at a time.
  for (const k of ENV) delete process.env[k];
  Object.assign(process.env, c.env ?? {});
  return createOpenAI({ ...(c.settings ?? {}), fetch }).chat(c.modelId);
});
