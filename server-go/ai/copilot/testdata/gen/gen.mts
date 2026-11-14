// Goldens for electron/copilot-sdk (createOpenaiCompatible: .chat and
// .responses). Reads ../cases/*.json and writes ../golden/<case>.json (or
// $GOLDEN_OUT/<case>.json). Case fields: api ('chat' | 'responses'),
// modelId, settings {name?, baseURL?, apiKey?, headers?}.
// Math.random is pinned to 0, so generateId yields "0000000000000000"
// (Settings.GenerateID in golden_test.go).
// Run from the repo root: tsx server-go/ai/copilot/testdata/gen/gen.mts
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createOpenaiCompatible } from '../../../../../electron/copilot-sdk/copilot-provider.ts';
import { errorJSON, fakeFetch, normalize, toCallOptions } from '../../../testdata/gen/lib.mjs';

Math.random = () => 0;

const here = path.dirname(fileURLToPath(import.meta.url));
const casesDir = path.join(here, '..', 'cases');
const outDir = process.env.GOLDEN_OUT ?? path.join(here, '..', 'golden');

// collect keeps a stream that errors mid-way: the error becomes the last part.
async function collect(stream: ReadableStream<unknown>) {
  const out: unknown[] = [];
  const reader = stream.getReader();
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      out.push(value);
    }
  } catch (e) {
    out.push({ type: 'error', error: errorJSON(e) });
  }
  return out;
}

async function run(model: any, c: any, rec: any) {
  const opts = toCallOptions(c.options);
  const g: any = {};
  try {
    if ((c.mode ?? 'stream') === 'stream') {
      const r = await model.doStream(opts);
      g.stream = await collect(r.stream);
    } else {
      const r = await model.doGenerate(opts);
      g.result = {
        content: r.content,
        finishReason: r.finishReason,
        usage: r.usage,
        providerMetadata: r.providerMetadata,
        warnings: r.warnings,
        response: r.response && { id: r.response.id, timestamp: r.response.timestamp, modelId: r.response.modelId },
      };
    }
  } catch (e) {
    g.error = errorJSON(e);
  }
  g.requests = rec.requests;
  return g;
}

fs.mkdirSync(outDir, { recursive: true });
let n = 0;
for (const f of fs.readdirSync(casesDir).filter(f => f.endsWith('.json')).sort()) {
  const c = JSON.parse(fs.readFileSync(path.join(casesDir, f), 'utf8'));
  const rec: any = {};
  let g;
  try {
    const p = createOpenaiCompatible({ ...(c.settings ?? {}), fetch: fakeFetch(c, rec) });
    const model = c.api === 'responses' ? p.responses(c.modelId) : p.chat(c.modelId);
    g = await run(model, c, rec);
  } catch (e) {
    g = { error: errorJSON(e), requests: rec.requests ?? [] };
  }
  fs.writeFileSync(path.join(outDir, f), JSON.stringify(normalize(g), null, 2) + '\n');
  n++;
}
console.log(`copilot: ${n} goldens`);
