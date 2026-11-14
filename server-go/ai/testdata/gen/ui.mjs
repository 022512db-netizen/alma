// Goldens for the UI message layer (toUIMessageStream, JsonToSseTransformStream,
// readUIMessageStream, convertToModelMessages).
//
// mode 'stream' (default): streamText through the OpenAI chat provider (or
// the responses API with api: 'responses'), with the core.mjs case fields
// (prompt, messages, tools, stopWhen, providerOptions, responses), then
//   ui:   {sendReasoning, sendSources, sendStart, sendFinish, onErrorText,
//          messageMetadata, generateMessageId, originalMessages}
//   read: {message, terminateOnError}
// Golden: {sse, snapshots, readErrors, readError, end, converted, requests}.
//
// mode 'chunks': readUIMessageStream over hand-written chunks (plus
// streamError, thrown after them). Golden: {snapshots, readErrors, readError}.
//
// mode 'convert': convertToModelMessages(messages, {tools,
// ignoreIncompleteToolCalls, convertDataPart}). Golden: {result} | {error}.
import {
  streamText,
  jsonSchema,
  tool,
  dynamicTool,
  stepCountIs,
  toUIMessageStream,
  readUIMessageStream,
  convertToModelMessages,
  JsonToSseTransformStream,
} from 'ai';
import { createOpenAI } from '@ai-sdk/openai';
import { loadCases, fakeFetch, writeGolden, errorJSON, normalize, collect } from './lib.mjs';

// strip mirrors core.mjs strip (importing core.mjs would run it).
function strip(v) {
  if (Array.isArray(v)) return v.map(strip);
  if (v && typeof v === 'object') {
    const o = {};
    for (const [k, val] of Object.entries(v)) {
      if (k === 'performance' || k === 'headers') continue;
      o[k] = strip(val);
    }
    return o;
  }
  return v;
}

function buildTools(spec) {
  if (!spec) return undefined;
  const tools = {};
  for (const [name, t] of Object.entries(spec)) {
    const def = { description: t.description, inputSchema: jsonSchema(t.inputSchema ?? { type: 'object', properties: {} }) };
    if (t.execute) {
      def.execute = async input => {
        if (t.execute.delayMs) await new Promise(r => setTimeout(r, t.execute.delayMs));
        if (t.execute.throw) throw new Error(t.execute.throw);
        return t.execute.result ?? { echo: input };
      };
    }
    tools[name] = t.dynamic ? dynamicTool(def) : tool(def);
  }
  return tools;
}

function errorMessage(e) {
  if (e == null) return 'unknown error';
  if (typeof e === 'string') return e;
  if (e instanceof Error) return e.message;
  return JSON.stringify(e);
}

// streamOf serves items on demand (an error raised in start() would discard
// the queued items), then errors with err or closes.
function streamOf(items, err) {
  let i = 0;
  return new ReadableStream({
    pull(controller) {
      if (i < items.length) controller.enqueue(items[i++]);
      else if (err) controller.error(new Error(err));
      else controller.close();
    },
  });
}

async function read(g, stream, opts) {
  g.snapshots = [];
  g.readErrors = [];
  try {
    for await (const m of readUIMessageStream({
      message: opts?.message,
      stream,
      terminateOnError: opts?.terminateOnError,
      onError: e => g.readErrors.push(errorJSON(e)),
    })) {
      g.snapshots.push(m);
    }
  } catch (e) {
    g.readError = errorJSON(e);
  }
  // let background processing settle (late onError calls).
  await new Promise(r => setTimeout(r, 20));
}

function metadataFn(part) {
  switch (part.type) {
    case 'start':
      return { kind: 'start' };
    case 'finish-step':
      return { kind: 'step' };
    case 'finish':
      return { kind: 'finish', reason: part.finishReason };
  }
  return undefined;
}

async function runStream(c, g) {
  const rec = {};
  let idn = 0;
  const fetch = fakeFetch(c, rec);
  const p = createOpenAI({ apiKey: 'sk-test', fetch });
  const model = c.api === 'responses' ? p.responses(c.modelId ?? 'gpt-4o') : p.chat(c.modelId ?? 'gpt-4o');
  // source ids come from the provider's own generateId.
  let srcn = 0;
  if (c.api === 'responses') model.config.generateId = () => 'src-' + srcn++;
  const tools = buildTools(c.tools);
  const ui = c.ui ?? {};
  try {
    const r = streamText({
      model,
      prompt: c.prompt,
      system: c.system,
      messages: c.messages,
      tools,
      stopWhen: c.stopWhen ? stepCountIs(c.stopWhen) : undefined,
      maxRetries: c.maxRetries,
      providerOptions: c.providerOptions,
      onError: () => {},
      _internal: { generateId: () => 'id-' + idn++, generateCallId: () => 'call-test' },
    });
    const chunks = await collect(
      toUIMessageStream({
        stream: r.stream,
        tools,
        sendReasoning: ui.sendReasoning,
        sendSources: ui.sendSources,
        sendStart: ui.sendStart,
        sendFinish: ui.sendFinish,
        onError: ui.onErrorText ? e => 'ERR: ' + errorMessage(e) : undefined,
        messageMetadata: ui.messageMetadata ? ({ part }) => metadataFn(part) : undefined,
        originalMessages: ui.originalMessages,
        generateMessageId: ui.generateMessageId ? () => 'msg-gen' : undefined,
        onFinish: e => (g.end = e),
      }),
    );
    g.sse = (await collect(streamOf(chunks).pipeThrough(new JsonToSseTransformStream()))).join('');
    await read(g, streamOf(chunks), c.read);
    const last = g.snapshots[g.snapshots.length - 1];
    if (last) {
      try {
        g.converted = await convertToModelMessages([...(ui.originalMessages ?? []).filter(m => m.id !== last.id), last], { tools });
      } catch (e) {
        g.convertError = errorJSON(e);
      }
    }
  } catch (e) {
    g.thrown = errorJSON(e);
  }
  g.requests = rec.requests;
}

let n = 0;
for (const c of loadCases('ui')) {
  const g = {};
  const mode = c.mode ?? 'stream';
  if (mode === 'chunks') {
    await read(g, streamOf(c.chunks, c.streamError), c.read);
  } else if (mode === 'convert') {
    try {
      g.result = await convertToModelMessages(c.messages, {
        tools: buildTools(c.tools),
        ignoreIncompleteToolCalls: c.ignoreIncompleteToolCalls,
        convertDataPart: c.convertDataPart
          ? part => (part.type === 'data-skip' ? undefined : { type: 'text', text: JSON.stringify(part.data) })
          : undefined,
      });
    } catch (e) {
      g.error = errorJSON(e);
    }
  } else {
    await runStream(c, g);
  }
  writeGolden('ui', c.name, strip(normalize(g)));
  n++;
}
console.log(`ui: ${n} goldens`);
