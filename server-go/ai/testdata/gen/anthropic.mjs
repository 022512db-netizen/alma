// Goldens for @ai-sdk/anthropic's Messages model (createAnthropic()(modelId)).
// Case fields: settings (createAnthropic settings minus fetch), env
// (process.env for the case; ANTHROPIC_* are cleared first), modelId.
import { createAnthropic } from '@ai-sdk/anthropic';
import { runProviderCases } from './lib.mjs';

const ENV = ['ANTHROPIC_API_KEY', 'ANTHROPIC_BASE_URL'];

await runProviderCases('anthropic', (c, fetch) => {
  for (const k of ENV) delete process.env[k];
  Object.assign(process.env, c.env ?? {});
  return createAnthropic({ ...(c.settings ?? {}), fetch })(c.modelId);
});
