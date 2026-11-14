// Goldens for streamText (ai core) driven by the OpenAI chat provider.
// Case fields: prompt | system | messages, tools ({name: {description,
// inputSchema, dynamic?, execute?: {result} | {throw}, plus delayMs}}), toolChoice,
// activeTools, stopWhen (step count), maxRetries, include, abortAfterParts,
// responses (one fake chat-completions response per model call).
// mode 'generate' runs generateText instead (no parts).
// Golden: {requests, parts, steps, end, errors, abort, rejection, text}.
import { generateText, streamText, jsonSchema, tool, dynamicTool, stepCountIs } from 'ai';
import { createOpenAI } from '@ai-sdk/openai';
import { loadCases, fakeFetch, writeGolden, errorJSON } from './lib.mjs';

// strip drops values that depend on wall-clock time or the transport.
export function strip(v) {
  if (Array.isArray(v)) return v.map(strip);
  if (v && typeof v === 'object' && !(v instanceof Error) && !(v instanceof Date)) {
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

let n = 0;
for (const c of loadCases('core')) {
  const rec = {};
  const g = { parts: [], steps: [], errors: [] };
  const ac = new AbortController();
  let idn = 0;
  const fetch = fakeFetch(c, rec);
  const model = createOpenAI({ apiKey: 'sk-test', fetch }).chat(c.modelId ?? 'gpt-4o');
  if (c.mode === 'generate') {
    try {
      const r = await generateText({
        model,
        prompt: c.prompt,
        system: c.system,
        messages: c.messages,
        tools: buildTools(c.tools),
        toolChoice: c.toolChoice,
        stopWhen: c.stopWhen ? stepCountIs(c.stopWhen) : undefined,
        maxRetries: c.maxRetries,
        include: c.include,
        onStepFinish: s => g.steps.push(s),
        onFinish: e => (g.end = e),
        _internal: { generateId: () => 'id-' + idn++, generateCallId: () => 'call-test' },
      });
      g.text = r.text;
      g.totalUsage = r.totalUsage;
    } catch (e) {
      g.rejection = errorJSON(e);
    }
  } else try {
    const r = streamText({
      model,
      prompt: c.prompt,
      system: c.system,
      messages: c.messages,
      tools: buildTools(c.tools),
      toolChoice: c.toolChoice,
      activeTools: c.activeTools,
      stopWhen: c.stopWhen ? stepCountIs(c.stopWhen) : undefined,
      maxRetries: c.maxRetries,
      include: c.include,
      abortSignal: ac.signal,
      onStepFinish: s => g.steps.push(s),
      onFinish: e => (g.end = e),
      onError: ({ error }) => g.errors.push(errorJSON(error)),
      onAbort: e => (g.abort = { steps: e.steps.length }),
      _internal: { generateId: () => 'id-' + idn++, generateCallId: () => 'call-test' },
    });
    for await (const p of r.fullStream) {
      g.parts.push(p);
      if (c.abortAfterParts && g.parts.length === c.abortAfterParts) ac.abort();
    }
    try {
      g.text = await r.text;
    } catch (e) {
      g.rejection = errorJSON(e);
    }
  } catch (e) {
    g.thrown = errorJSON(e);
  }
  g.requests = rec.requests;
  writeGolden('core', c.name, strip(JSON.parse(JSON.stringify(g, function (k, val) {
    const raw = this[k];
    return raw instanceof Error ? errorJSON(raw) : val;
  }))));
  n++;
}
console.log(`core: ${n} goldens`);
