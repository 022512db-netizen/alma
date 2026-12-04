// Shared helpers for the golden generators. Every generator reads
// ../cases/<pkg>/*.json, runs the real TS SDK against the recorded fake
// response in each case and writes ../golden/<pkg>/<case>.json. The Go tests
// replay the same case files (httptest) and must produce the same goldens.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
export const casesDir = pkg => path.join(here, '..', 'cases', pkg);
// GOLDEN_OUT redirects output (e.g. outside a remote runner copy, which is
// pruned to the local tree on every run).
export const goldenDir = pkg => path.join(process.env.GOLDEN_OUT ?? path.join(here, '..', 'golden'), pkg);

export function loadCases(pkg) {
  const dir = casesDir(pkg);
  return fs
    .readdirSync(dir)
    .filter(f => f.endsWith('.json'))
    .sort()
    .map(f => ({ name: f.replace(/\.json$/, ''), ...JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8')) }));
}

export function writeGolden(pkg, name, value) {
  const dir = goldenDir(pkg);
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, name + '.json'), JSON.stringify(normalize(value), null, 2) + '\n');
}

// Headers the SDK computes from the runtime are not part of the contract.
export function normalizeUserAgent(ua) {
  return ua
    .split(' ')
    .filter(t => !t.startsWith('runtime/'))
    .join(' ');
}

// fakeFetch serves case.response (or case.responses[i] for the i-th call)
// and records each request into rec.requests.
// response: {status?, headers?, body?: string, chunks?: string[], json?: any}
export function fakeFetch(c, rec) {
  rec.requests = [];
  return async (input, init = {}) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    const headers = {};
    new Headers(init.headers).forEach((v, k) => {
      headers[k] = k === 'user-agent' ? normalizeUserAgent(v) : v;
    });
    const bodyText = typeof init.body === 'string' ? init.body : init.body == null ? null : String(init.body);
    rec.requests.push({ method: init.method ?? 'GET', url, headers, body: bodyText });
    const r = c.responses ? c.responses[rec.requests.length - 1] : c.response;
    if (!r) throw new Error('no fake response for request #' + rec.requests.length);
    return makeResponse(r);
  };
}

export function makeResponse(r) {
  const chunks = r.chunks ?? [r.json !== undefined ? JSON.stringify(r.json) : (r.body ?? '')];
  const enc = new TextEncoder();
  const stream = new ReadableStream({
    start(controller) {
      for (const ch of chunks) controller.enqueue(enc.encode(ch));
      controller.close();
    },
  });
  return new Response(stream, {
    status: r.status ?? 200,
    headers: r.headers ?? { 'content-type': r.chunks ? 'text/event-stream' : 'application/json' },
  });
}

// toCallOptions turns case JSON into LanguageModelV4CallOptions: file data
// {type:'url'} gets a URL object; everything else is used as is.
export function toCallOptions(o) {
  const opts = structuredClone(o ?? {});
  for (const m of opts.prompt ?? []) {
    if (!Array.isArray(m.content)) continue;
    for (const p of m.content) {
      if (p.data && p.data.type === 'url') p.data = { type: 'url', url: new URL(p.data.url) };
    }
  }
  return opts;
}

export function errorJSON(e) {
  if (!(e instanceof Error)) return e;
  const o = { name: e.name, message: e.message };
  if (e.statusCode !== undefined) o.statusCode = e.statusCode;
  if (e.isRetryable !== undefined) o.isRetryable = e.isRetryable;
  return o;
}

// normalize makes a value JSON-comparable: Dates -> ISO strings (toJSON),
// Errors -> {name,message,...}, bytes -> base64, URLs -> href.
export function normalize(v) {
  return JSON.parse(
    JSON.stringify(v, function (k, val) {
      const raw = this[k];
      if (raw instanceof Error) return errorJSON(raw);
      if (raw instanceof Uint8Array) return Buffer.from(raw).toString('base64');
      if (raw instanceof URL) return raw.href;
      return val;
    }) ?? 'null',
  );
}

export async function collect(stream) {
  const out = [];
  const reader = stream.getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    out.push(value);
  }
  return out;
}

// runModelCase calls doStream/doGenerate on a provider model and returns the
// golden record: {requests, stream|result|error}.
export async function runModelCase(model, c, rec) {
  const opts = toCallOptions(c.options);
  const g = {};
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

// runProviderCases is the whole body of a provider generator: build(c, fetch)
// returns the model for a case.
export async function runProviderCases(pkg, build) {
  let n = 0;
  for (const c of loadCases(pkg)) {
    const rec = {};
    let g;
    try {
      const model = build(c, fakeFetch(c, rec));
      g = await runModelCase(model, c, rec);
    } catch (e) {
      g = { error: errorJSON(e), requests: rec.requests ?? [] };
    }
    writeGolden(pkg, c.name, g);
    n++;
  }
  console.log(`${pkg}: ${n} goldens`);
}
