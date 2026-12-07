// The models a coding agent can be started on (`--model`) on this computer,
// for a board's Model field to offer in a list rather than leave the user to
// guess a name (Discord: Lifesign):
//
//   claude  Claude Code's `/model` aliases
//   codex   the models Codex's own catalog lists ($CODEX_HOME/models_cache.json)
//   pi      `pi --list-models`: provider/model for every provider pi can use
//
// Any other agent has no list, and the field stays free text.

import { execFile } from 'child_process';
import fs from 'fs';
import { codexCatalogPath } from '../codex-model-catalog';

export interface AgentModel {
    /** What `--model` takes. */
    id: string;
    /** The model's own name, where it has a nicer one than its id. */
    label?: string;
    /** The group it's listed under (pi's provider). */
    group?: string;
}

const CLAUDE_MODELS: AgentModel[] = ['opus', 'sonnet', 'haiku', 'fable', 'opusplan', 'opus[1m]', 'sonnet[1m]'].map(id => ({ id }));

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
        const o = (m ?? {}) as { slug?: unknown; display_name?: unknown; visibility?: unknown };
        if (typeof o.slug !== 'string' || !o.slug || (o.visibility !== undefined && o.visibility !== 'list')) continue;
        out.push({ id: o.slug, ...(typeof o.display_name === 'string' && o.display_name !== o.slug ? { label: o.display_name } : {}) });
    }
    return out;
}

/** `pi --list-models`' table: a header, then `provider  model  context …` rows. */
export function piListedModels(text: string): AgentModel[] {
    const out: AgentModel[] = [];
    const seen = new Set<string>();
    for (const line of text.split(/\r?\n/)) {
        const [provider, model] = line.trim().split(/\s+/);
        if (!provider || !model || (provider === 'provider' && model === 'model')) continue;
        const id = `${provider}/${model}`;
        if (seen.has(id)) continue;
        seen.add(id);
        out.push({ id, label: model, group: provider });
    }
    return out;
}

const PI_TTL_MS = 5 * 60_000;
let piCache: { at: number; models: Promise<AgentModel[]> } | null = null;

function piModels(): Promise<AgentModel[]> {
    if (piCache && Date.now() - piCache.at < PI_TTL_MS) return piCache.models;
    const models = new Promise<AgentModel[]>(resolve => {
        execFile('pi', ['--list-models'], { timeout: 20_000, maxBuffer: 8 << 20, windowsHide: true, shell: process.platform === 'win32' }, (err, stdout) =>
            resolve(err && !stdout ? [] : piListedModels(String(stdout)))
        );
    });
    piCache = { at: Date.now(), models };
    // A failure isn't kept: pi may be set up a minute later.
    void models.then(m => {
        if (!m.length && piCache?.models === models) piCache = null;
    });
    return models;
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
        default:
            return [];
    }
}
