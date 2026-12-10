// The models a coding agent can be started on (`--model`) on this computer,
// for a board's Model field to offer in a list rather than leave the user to
// guess a name (Discord: Lifesign), and for a new chat's model and thinking
// pickers, which start the agent on what they picked:
//
//   claude  Claude Code's `/model` aliases
//   codex   the models Codex's own catalog lists ($CODEX_HOME/models_cache.json)
//   pi      `pi --list-models`: provider/model for every provider pi can use
//   omp     `omp models --json`
//   agy     `agy models`
//   grok    Grok Build's catalog (~/.grok/models_cache.json)
//
// Any other agent has no list, and the field stays free text.

import { execFile } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { codexCatalogPath } from '../codex-model-catalog';

export interface AgentModel {
    /** What `--model` takes. */
    id: string;
    /** The model's own name, where it has a nicer one than its id. */
    label?: string;
    /** The group it's listed under (pi's provider). */
    group?: string;
    /** What the agent's own catalog says of it. */
    description?: string;
    /** The thinking levels it takes, where they're its own ([] = none); else the agent's. */
    efforts?: string[];
    /** The level it starts on when none is asked for. */
    defaultEffort?: string;
}

/**
 * What GET /api/herdr/models answers: the models, the thinking levels the
 * agent takes, and the arguments that start it on a model and a level
 * (`{model}` and `{effort}` stand for the picks). An agent with no `launch`
 * can't be started on one, and a new chat offers no picker for it.
 */
export interface AgentLaunch {
    models: AgentModel[];
    efforts: string[];
    launch?: { model?: string[]; effort?: string[] };
}

const LAUNCH: Record<string, { efforts: string[]; model?: string[]; effort?: string[] }> = {
    claude: { efforts: ['low', 'medium', 'high', 'xhigh', 'max'], model: ['--model', '{model}'], effort: ['--effort', '{effort}'] },
    codex: { efforts: ['low', 'medium', 'high', 'xhigh'], model: ['-m', '{model}'], effort: ['-c', 'model_reasoning_effort={effort}'] },
    pi: { efforts: ['off', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'], model: ['--model', '{model}'], effort: ['--thinking', '{effort}'] },
    omp: { efforts: ['off', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'], model: ['--model', '{model}'], effort: ['--thinking', '{effort}'] },
    agy: { efforts: ['low', 'medium', 'high', 'xhigh', 'max'], model: ['--model', '{model}'], effort: ['--effort', '{effort}'] },
    grok: { efforts: ['low', 'medium', 'high', 'xhigh'], model: ['-m', '{model}'], effort: ['--reasoning-effort', '{effort}'] },
};

const CLAUDE_MODELS: AgentModel[] = [
    { id: 'opus', label: 'Opus' },
    { id: 'sonnet', label: 'Sonnet' },
    { id: 'haiku', label: 'Haiku' },
    { id: 'fable', label: 'Fable' },
    { id: 'opusplan', label: 'Opus Plan Mode' },
    { id: 'opus[1m]', label: 'Opus (1M context)' },
    { id: 'sonnet[1m]', label: 'Sonnet (1M context)' },
];

/** Thinking levels from least to most, as a picker lists them (Grok's catalog lists them the other way). */
const EFFORT_ORDER = ['off', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'];

export function orderEfforts(levels: string[]): string[] {
    const rank = (l: string) => {
        const i = EFFORT_ORDER.indexOf(l);
        return i < 0 ? EFFORT_ORDER.length : i;
    };
    return levels.map((l, i) => ({ l, i })).sort((a, b) => rank(a.l) - rank(b.l) || a.i - b.i).map(x => x.l);
}

function strings(v: unknown): string[] {
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string' && x !== '') : [];
}

/** Codex's catalog: the models it shows in its own picker, in its order. */
export function codexCatalogModels(text: string): AgentModel[] {
    let data: unknown;
    try {
        data = JSON.parse(text);
    } catch {
        return [];
    }
    const models = (data as { models?: unknown })?.models;
    if (!Array.isArray(models)) return [];
    const out: AgentModel[] = [];
    for (const m of models) {
        const o = (m ?? {}) as {
            slug?: unknown;
            display_name?: unknown;
            visibility?: unknown;
            description?: unknown;
            supported_reasoning_levels?: unknown;
            default_reasoning_level?: unknown;
        };
        if (typeof o.slug !== 'string' || !o.slug || (o.visibility !== undefined && o.visibility !== 'list')) continue;
        const levels = Array.isArray(o.supported_reasoning_levels)
            ? strings(o.supported_reasoning_levels.map(l => (l as { effort?: unknown } | null)?.effort))
            : undefined;
        out.push({
            id: o.slug,
            ...(typeof o.display_name === 'string' && o.display_name !== o.slug ? { label: o.display_name } : {}),
            ...(typeof o.description === 'string' && o.description ? { description: o.description } : {}),
            ...(levels ? { efforts: levels } : {}),
            ...(typeof o.default_reasoning_level === 'string' && o.default_reasoning_level ? { defaultEffort: o.default_reasoning_level } : {}),
        });
    }
    return out;
}

/** `pi --list-models`' table: a header, then `provider  model  context …` rows. */
export function piListedModels(text: string): AgentModel[] {
    const out: AgentModel[] = [];
    const seen = new Set<string>();
    // The header names the columns; "thinking" no is a model that takes no level.
    let thinking = -1;
    for (const line of text.split(/\r?\n/)) {
        const cols = line.trim().split(/\s+/);
        const [provider, model] = cols;
        if (provider === 'provider' && model === 'model') {
            thinking = cols.indexOf('thinking');
            continue;
        }
        if (!provider || !model) continue;
        const id = `${provider}/${model}`;
        if (seen.has(id)) continue;
        seen.add(id);
        out.push({ id, label: model, group: provider, ...(thinking > 1 && cols[thinking] === 'no' ? { efforts: [] } : {}) });
    }
    return out;
}

/** `omp models --json`: each chat model by the selector `--model` takes. */
export function ompListedModels(text: string): AgentModel[] {
    let data: unknown;
    try {
        data = JSON.parse(text.slice(Math.max(0, text.indexOf('{'))));
    } catch {
        return [];
    }
    const models = (data as { models?: unknown })?.models;
    if (!Array.isArray(models)) return [];
    const out: AgentModel[] = [];
    const seen = new Set<string>();
    for (const m of models) {
        const o = (m ?? {}) as { provider?: unknown; kind?: unknown; id?: unknown; selector?: unknown; name?: unknown; reasoning?: unknown; thinking?: unknown };
        if (o.kind !== undefined && o.kind !== 'chat') continue;
        const id = typeof o.selector === 'string' && o.selector ? o.selector : typeof o.id === 'string' ? o.id : '';
        if (!id || seen.has(id)) continue;
        seen.add(id);
        const efforts = o.reasoning === false ? [] : Array.isArray(o.thinking) ? strings(o.thinking) : undefined;
        out.push({
            id,
            ...(typeof o.name === 'string' && o.name && o.name !== id ? { label: o.name } : {}),
            ...(typeof o.provider === 'string' && o.provider ? { group: o.provider } : {}),
            ...(efforts ? { efforts } : {}),
        });
    }
    return out;
}

/** `agy models`: "Fetching…" then an `id<TAB>name` line each. */
export function agyListedModels(text: string): AgentModel[] {
    const out: AgentModel[] = [];
    const seen = new Set<string>();
    for (const line of text.split(/\r?\n/)) {
        const tab = line.indexOf('\t');
        if (tab <= 0) continue;
        const id = line.slice(0, tab).trim();
        const label = line.slice(tab + 1).trim();
        if (!id || /\s/.test(id) || seen.has(id)) continue;
        seen.add(id);
        out.push({ id, ...(label && label !== id ? { label } : {}) });
    }
    return out;
}

/** Grok Build's catalog: its models (not the hidden ones), with their own reasoning levels. */
export function grokCatalogModels(text: string): AgentModel[] {
    let data: unknown;
    try {
        data = JSON.parse(text);
    } catch {
        return [];
    }
    const models = (data as { models?: unknown })?.models;
    if (!models || typeof models !== 'object' || Array.isArray(models)) return [];
    const out: AgentModel[] = [];
    for (const [key, v] of Object.entries(models as Record<string, unknown>)) {
        const info = ((v ?? {}) as { info?: unknown }).info as
            | { id?: unknown; name?: unknown; description?: unknown; hidden?: unknown; supports_reasoning_effort?: unknown; reasoning_efforts?: unknown; reasoning_effort?: unknown }
            | undefined;
        if (!info || info.hidden === true) continue;
        const id = typeof info.id === 'string' && info.id ? info.id : key;
        const levels = Array.isArray(info.reasoning_efforts) ? (info.reasoning_efforts as { value?: unknown; id?: unknown; default?: unknown }[]) : [];
        const efforts = info.supports_reasoning_effort === false ? [] : levels.length ? orderEfforts(strings(levels.map(l => l?.value ?? l?.id))) : undefined;
        const def = levels.find(l => l?.default === true);
        const defaultEffort = typeof def?.value === 'string' ? def.value : typeof info.reasoning_effort === 'string' ? info.reasoning_effort : '';
        out.push({
            id,
            ...(typeof info.name === 'string' && info.name && info.name !== id ? { label: info.name } : {}),
            ...(typeof info.description === 'string' && info.description ? { description: info.description } : {}),
            ...(efforts ? { efforts } : {}),
            ...(defaultEffort && efforts?.length ? { defaultEffort } : {}),
        });
    }
    return out;
}

/** Grok Build's home: $GROK_HOME, else ~/.grok. */
export function grokCatalogPath(env: { GROK_HOME?: string } = process.env): string {
    const home = env.GROK_HOME?.trim();
    return path.join(home || path.join(os.homedir(), '.grok'), 'models_cache.json');
}

const LIST_TTL_MS = 5 * 60_000;
const listCache = new Map<string, { at: number; models: Promise<AgentModel[]> }>();

/** What an agent's own command lists, kept 5 minutes. */
function listedModels(cmd: string, args: string[], parse: (text: string) => AgentModel[]): Promise<AgentModel[]> {
    const key = [cmd, ...args].join(' ');
    const cached = listCache.get(key);
    if (cached && Date.now() - cached.at < LIST_TTL_MS) return cached.models;
    const models = new Promise<AgentModel[]>(resolve => {
        execFile(cmd, args, { timeout: 20_000, maxBuffer: 8 << 20, windowsHide: true, shell: process.platform === 'win32' }, (err, stdout) =>
            resolve(err && !stdout ? [] : parse(String(stdout)))
        );
    });
    listCache.set(key, { at: Date.now(), models });
    // A failure isn't kept: the agent may be set up a minute later.
    void models.then(m => {
        if (!m.length && listCache.get(key)?.models === models) listCache.delete(key);
    });
    return models;
}

function piModels(): Promise<AgentModel[]> {
    return listedModels('pi', ['--list-models'], piListedModels);
}

/** The models `agent` can start on here; empty when it has no list. */
export async function agentModels(agent: string): Promise<AgentModel[]> {
    switch (agent) {
        case 'claude':
            return CLAUDE_MODELS;
        case 'codex':
            try {
                return codexCatalogModels(await fs.promises.readFile(codexCatalogPath(), 'utf8'));
            } catch {
                return [];
            }
        case 'pi':
            return piModels();
        case 'omp':
            return listedModels('omp', ['models', '--json'], ompListedModels);
        case 'agy':
            return listedModels('agy', ['models'], agyListedModels);
        case 'grok':
            try {
                return grokCatalogModels(await fs.promises.readFile(grokCatalogPath(), 'utf8'));
            } catch {
                return [];
            }
        default:
            return [];
    }
}

/** GET /api/herdr/models' answer for agent. */
export async function agentLaunch(agent: string): Promise<AgentLaunch> {
    const models = await agentModels(agent);
    const l = LAUNCH[agent];
    if (!l) return { models, efforts: [] };
    return { models, efforts: l.efforts, launch: { ...(l.model ? { model: l.model } : {}), ...(l.effort ? { effort: l.effort } : {}) } };
}
