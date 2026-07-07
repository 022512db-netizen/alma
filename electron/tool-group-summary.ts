// Model-generated, localized title for a group of consecutive tool calls.
//
// This is the "upgrade" layer over the deterministic engine in
// src/lib/toolGroupSummary: a single tool-model call produces {en, zh, ja} at
// once. The renderer shows the deterministic phrase instantly and swaps in this
// text once it lands (and is persisted, so it's generated only once per group).

import { generateText } from 'ai';

import { getAIModelByProviderId } from './ai-model';
import { parseModelString } from './model-utils';
import { getEffectiveToolModel } from './tool-model';
import type { ToolGroupSummaryText } from './database-schema';

export interface ToolGroupCall {
    /** Raw tool name, e.g. "Read", "Bash", "mcp__github__search". */
    name: string;
    /** Tool arguments object. */
    input?: unknown;
}

export interface GeneratedToolGroupSummary {
    summaries: ToolGroupSummaryText;
    model: string;
}

// Arg fields to surface as the "object" of a tool call, in priority order.
const OBJECT_FIELDS = [
    'file_path',
    'filePath',
    'path',
    'notebook_path',
    'target_file',
    'command',
    'pattern',
    'query',
    'url',
    'description',
    'prompt',
    'skill',
    'toolName',
];

const MAX_TITLE_LEN = 48;
const MAX_TOOLS = 24;

function basename(value: string): string {
    const cleaned = value.replace(/[\\/]+$/, '');
    const parts = cleaned.split(/[\\/]/);
    return parts[parts.length - 1] || cleaned;
}

/** Extract a short, human-meaningful arg from a tool's input. */
function keyArg(input: unknown): string | undefined {
    if (!input || typeof input !== 'object') return undefined;
    const rec = input as Record<string, unknown>;
    for (const field of OBJECT_FIELDS) {
        const v = rec[field];
        if (v != null && String(v).trim() !== '') {
            let s = String(v).trim();
            if (/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(s)) {
                const m = s.match(/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\/([^/?#]+)/);
                s = m ? m[1] : s;
            } else if (/[\\/]/.test(s) && !/\s/.test(s)) {
                s = basename(s);
            }
            return s.length > 60 ? `${s.slice(0, 60)}…` : s;
        }
    }
    return undefined;
}

function extractJsonObject(text: string): unknown {
    const match = text.match(/\{[\s\S]*\}/);
    if (!match) return undefined;
    try {
        return JSON.parse(match[0]);
    } catch {
        return undefined;
    }
}

function clean(raw: unknown): string | undefined {
    if (typeof raw !== 'string') return undefined;
    const s = raw
        .trim()
        .replace(/^["'“”]+|["'“”]+$/g, '')
        .trim();
    if (!s) return undefined;
    return s.length > MAX_TITLE_LEN ? s.slice(0, MAX_TITLE_LEN) : s;
}

const SYSTEM_PROMPT = `You label a group of tool calls an AI assistant executed, producing one very short title describing what the group accomplished as a whole.
Rules:
- Imperative, concrete, and specific (name the key file/target/topic when there is one). Not generic like "Ran tools".
- Very short: at most 6 words in English; at most 12 characters for Chinese/Japanese.
- No surrounding quotes, no trailing punctuation.
- Describe the collective intent, not each step.
Return ONLY a JSON object with three localized strings, no prose:
{"en": "...", "zh": "...", "ja": "..."}`;

/**
 * Generate a localized group title via the configured tool model.
 * Returns null when no tool model is available or the response is unusable —
 * the caller then keeps the deterministic client-side phrase.
 */
export async function generateToolGroupSummary(tools: ToolGroupCall[], adjacentText?: string): Promise<GeneratedToolGroupSummary | null> {
    if (tools.length < 2) return null;

    const toolModelResult = await getEffectiveToolModel();
    if (!toolModelResult.model) return null;
    const parsed = parseModelString(toolModelResult.model);
    if (!parsed) return null;
    const aiModel = await getAIModelByProviderId(parsed.providerId, parsed.modelId);
    if (!aiModel) return null;

    const list = tools
        .slice(0, MAX_TOOLS)
        .map((tcall, i) => {
            const arg = keyArg(tcall.input);
            return `${i + 1}. ${tcall.name}${arg ? ` — ${arg}` : ''}`;
        })
        .join('\n');

    const hint = adjacentText ? `\n\nThe assistant's own words around these calls (context only):\n${adjacentText.slice(0, 400)}` : '';

    try {
        const result = await generateText({
            model: aiModel,
            messages: [
                { role: 'system', content: SYSTEM_PROMPT },
                { role: 'user', content: `Tool calls (in order):\n${list}${hint}` },
            ],
        });

        const obj = extractJsonObject(result.text);
        if (!obj || typeof obj !== 'object') return null;
        const rec = obj as Record<string, unknown>;
        const en = clean(rec.en);
        const zh = clean(rec.zh);
        const ja = clean(rec.ja);
        // English is the hard requirement (fallback language); backfill others from it.
        if (!en) return null;
        return {
            summaries: { en, zh: zh ?? en, ja: ja ?? en },
            model: toolModelResult.model,
        };
    } catch (error) {
        console.error('[ToolGroupSummary] generation failed:', error);
        return null;
    }
}
