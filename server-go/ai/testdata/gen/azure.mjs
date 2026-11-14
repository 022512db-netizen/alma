// Goldens for @ai-sdk/azure (createAzure). Case fields: settings (createAzure
// settings minus fetch), env (AZURE_* are cleared first), api
// ("chat" | "responses" | "languageModel"), modelId (deployment).
import { createAzure } from '@ai-sdk/azure';
import { runProviderCases } from './lib.mjs';

const ENV = ['AZURE_API_KEY', 'AZURE_RESOURCE_NAME'];

await runProviderCases('azure', (c, fetch) => {
  for (const k of ENV) delete process.env[k];
  Object.assign(process.env, c.env ?? {});
  const p = createAzure({ ...(c.settings ?? {}), fetch });
  switch (c.api) {
    case 'chat':
      return p.chat(c.modelId);
    case 'responses':
      return p.responses(c.modelId);
    default:
      return p.languageModel(c.modelId);
  }
});
