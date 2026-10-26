import { NoSuchToolError, type ToolCallRepairFunction, type ToolSet } from 'ai';

/**
 * Self-healing for malformed tool calls.
 *
 * Weaker models (e.g. composer-2.5-fast via plugin providers) frequently emit
 * tool calls with recoverable mistakes: numeric params as strings ("50" for
 * head_limit/offset/limit), wrong-but-obvious param names (path instead of
 * file_path, glob_pattern instead of pattern), or a missing required field
 * that has a safe generic default (WebFetch prompt). Bouncing the validation
 * error back to the model burns a round-trip and these models often fail the
 * retry the same way — so instead repair the call deterministically against
 * the tool's JSON Schema.
 *
 * Wired into streamText via repairToolCall (chat + subagent
 * paths) and into POST /api/tools/invoke (PTC sandbox / CLI / MCP bridge).
 */

type JsonSchemaLike = {
    type?: string | string[];
    properties?: Record<string, JsonSchemaLike>;
    required?: string[];
    items?: JsonSchemaLike | JsonSchemaLike[];
    anyOf?: JsonSchemaLike[];
    oneOf?: JsonSchemaLike[];
    allOf?: JsonSchemaLike[];
    enum?: unknown[];
    [key: string]: unknown;
};

export type HealResult = {
    input: Record<string, unknown>;
    changed: boolean;
    /** Human-readable summary of each applied fix, for logging. */
    notes: string[];
};

/** Lowercase and strip separators so filePath / file_path / FILE-PATH all match. */
const normalizeKey = (key: string): string => key.toLowerCase().replace(/[^a-z0-9]/g, '');

/**
 * Common wrong parameter names → candidate canonical names, keyed by
 * normalized form. Only applied when the wrong key is NOT a schema property
 * and the candidate IS one, so e.g. Grep's real `path` param is never touched
 * while Read's `path` heals to `file_path`.
 */
const KEY_ALIASES: Record<string, string[]> = {
    path: ['file_path'],
    file: ['file_path'],
    filename: ['file_path'],
    targetfile: ['file_path'],
    globpattern: ['pattern'],
    searchpattern: ['pattern'],
    regex: ['pattern'],
    regexp: ['pattern'],
    query: ['pattern'],
    targetdirectory: ['path'],
    directory: ['path'],
    dir: ['path'],
    folder: ['path'],
    uri: ['url'],
    link: ['url'],
    maxresults: ['head_limit', 'limit'],
    maxcount: ['head_limit', 'limit'],
    cmd: ['command'],
    contents: ['content'],
    body: ['content'],
    text: ['content'],
};

/** Common wrong tool names → candidate canonical tool names (normalized keys). */
const TOOL_NAME_ALIASES: Record<string, string[]> = {
    readfile: ['Read'],
    openfile: ['Read'],
    cat: ['Read'],
    writefile: ['Write'],
    createfile: ['Write'],
    editfile: ['Edit'],
    grepsearch: ['Grep'],
    ripgrep: ['Grep'],
    rg: ['Grep'],
    findfiles: ['Glob'],
    globsearch: ['Glob'],
    fileglob: ['Glob'],
    fetch: ['WebFetch'],
    fetchurl: ['WebFetch'],
    shell: ['Bash'],
    terminal: ['Bash'],
    runcommand: ['Bash'],
};

/**
 * Safe generic values for required fields that models chronically omit.
 * Keyed by tool name; only used when the field is required and still missing
 * after key renames, so it can never override a model-provided value.
 */
const REQUIRED_FALLBACKS: Record<string, Record<string, (input: Record<string, unknown>) => unknown>> = {
    WebFetch: {
        prompt: input =>
            typeof input.url === 'string' && input.url
                ? `Extract the main content of ${input.url} as concise markdown.`
                : 'Extract the main content of this page as concise markdown.',
    },
};

const collectCandidateTypes = (prop: JsonSchemaLike | undefined): Set<string> => {
    const types = new Set<string>();
    const visit = (node: JsonSchemaLike | undefined) => {
        if (!node || typeof node !== 'object') return;
        if (typeof node.type === 'string') types.add(node.type);
        else if (Array.isArray(node.type)) for (const t of node.type) if (typeof t === 'string') types.add(t);
        for (const combiner of [node.anyOf, node.oneOf, node.allOf]) {
            if (Array.isArray(combiner)) for (const branch of combiner) visit(branch);
        }
    };
    visit(prop);
    return types;
};

const matchesType = (value: unknown, type: string): boolean => {
    switch (type) {
        case 'string':
            return typeof value === 'string';
        case 'number':
            return typeof value === 'number';
        case 'integer':
            return typeof value === 'number' && Number.isInteger(value);
        case 'boolean':
            return typeof value === 'boolean';
        case 'array':
            return Array.isArray(value);
        case 'object':
            return typeof value === 'object' && value !== null && !Array.isArray(value);
        case 'null':
            return value === null;
        default:
            return false;
    }
};

const NUMERIC_RE = /^[+-]?(\d+\.?\d*|\.\d+)$/;

/** Coerce a value toward one of the schema-declared types. Returns the original value when no safe coercion applies. */
const coerceValue = (value: unknown, prop: JsonSchemaLike | undefined): unknown => {
    if (!prop) return value;
    const types = collectCandidateTypes(prop);
    if (types.size === 0) return value;
    for (const t of types) if (matchesType(value, t)) return maybeFixEnumCase(value, prop);

    if (typeof value === 'string') {
        const trimmed = value.trim();
        if ((types.has('number') || types.has('integer')) && NUMERIC_RE.test(trimmed)) {
            const num = Number(trimmed);
            if (Number.isFinite(num) && (!types.has('integer') || types.has('number') || Number.isInteger(num))) {
                return num;
            }
        }
        if (types.has('boolean')) {
            const lower = trimmed.toLowerCase();
            if (['true', '1', 'yes', 'on'].includes(lower)) return true;
            if (['false', '0', 'no', 'off'].includes(lower)) return false;
        }
        if (types.has('array') && trimmed.startsWith('[')) {
            try {
                const parsed = JSON.parse(trimmed);
                if (Array.isArray(parsed)) return parsed;
            } catch {
                // not JSON — leave the string as-is
            }
        }
        if (types.has('object') && trimmed.startsWith('{')) {
            try {
                const parsed = JSON.parse(trimmed);
                if (typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)) return parsed;
            } catch {
                // not JSON — leave the string as-is
            }
        }
        return maybeFixEnumCase(value, prop);
    }

    if (types.has('string') && (typeof value === 'number' || typeof value === 'boolean')) {
        return String(value);
    }

    return value;
};

/** Fix wrong-cased enum strings, e.g. output_mode: 'Content' → 'content'. */
const maybeFixEnumCase = (value: unknown, prop: JsonSchemaLike): unknown => {
    if (typeof value !== 'string' || !Array.isArray(prop.enum)) return value;
    if (prop.enum.includes(value)) return value;
    const match = prop.enum.find(candidate => typeof candidate === 'string' && candidate.toLowerCase() === value.toLowerCase());
    return match !== undefined ? match : value;
};

const parseRawInput = (rawInput: unknown): { parsed: Record<string, unknown> | null; reparsed: boolean } => {
    if (typeof rawInput === 'string') {
        const trimmed = rawInput.trim();
        if (trimmed === '') return { parsed: {}, reparsed: true };
        try {
            const parsed = JSON.parse(trimmed);
            if (typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)) {
                return { parsed: parsed as Record<string, unknown>, reparsed: false };
            }
        } catch {
            // fall through to unparseable
        }
        return { parsed: null, reparsed: false };
    }
    if (typeof rawInput === 'object' && rawInput !== null && !Array.isArray(rawInput)) {
        return { parsed: { ...(rawInput as Record<string, unknown>) }, reparsed: false };
    }
    if (rawInput === undefined || rawInput === null) return { parsed: {}, reparsed: false };
    return { parsed: null, reparsed: false };
};

/**
 * Deterministically repair a tool input against its JSON Schema:
 * rename obviously-misnamed keys, coerce scalar types, fix enum casing,
 * and fill curated fallbacks for missing required fields.
 */
export function healToolInput(schema: JsonSchemaLike | undefined, rawInput: unknown, toolName?: string): HealResult {
    const notes: string[] = [];
    const { parsed, reparsed } = parseRawInput(rawInput);
    if (parsed === null) {
        return { input: {}, changed: false, notes };
    }
    if (reparsed) notes.push('recovered empty/invalid input as {}');

    const properties = schema?.properties && typeof schema.properties === 'object' ? schema.properties : undefined;
    if (!properties) {
        return { input: parsed, changed: reparsed, notes };
    }

    const normalizedToCanonical = new Map<string, string>();
    for (const propName of Object.keys(properties)) {
        normalizedToCanonical.set(normalizeKey(propName), propName);
    }

    const healed: Record<string, unknown> = {};
    let changed = reparsed;

    // Pass 1: rename misnamed keys onto schema properties.
    for (const [key, value] of Object.entries(parsed)) {
        if (key in properties) {
            healed[key] = value;
            continue;
        }
        let target: string | undefined = normalizedToCanonical.get(normalizeKey(key));
        if (!target) {
            for (const candidate of KEY_ALIASES[normalizeKey(key)] ?? []) {
                const canonical = normalizedToCanonical.get(normalizeKey(candidate));
                if (canonical) {
                    target = canonical;
                    break;
                }
            }
        }
        if (target && !(target in parsed) && !(target in healed)) {
            healed[target] = value;
            changed = true;
            notes.push(`renamed '${key}' -> '${target}'`);
        } else {
            // Unknown key with no safe destination: keep it (zod strips unknowns).
            healed[key] = value;
        }
    }

    // Pass 2: coerce values toward their declared types.
    for (const [key, value] of Object.entries(healed)) {
        const prop = properties[key];
        if (!prop) continue;
        const coerced = coerceValue(value, prop);
        if (coerced !== value) {
            healed[key] = coerced;
            changed = true;
            notes.push(`coerced '${key}' (${typeof value} -> ${Array.isArray(coerced) ? 'array' : typeof coerced})`);
        }
    }

    // Pass 3: fill curated fallbacks for still-missing required fields.
    const fallbacks = toolName ? REQUIRED_FALLBACKS[toolName] : undefined;
    if (fallbacks) {
        const required = Array.isArray(schema?.required) ? schema.required : [];
        for (const field of required) {
            if (healed[field] === undefined && fallbacks[field]) {
                healed[field] = fallbacks[field](healed);
                changed = true;
                notes.push(`filled required '${field}' with fallback`);
            }
        }
    }

    return { input: healed, changed, notes };
}

/** Resolve a wrong tool name (casing, separators, common aliases) to an available one. */
export function resolveToolName(requested: string, availableNames: string[]): string | null {
    if (availableNames.includes(requested)) return requested;
    const normalizedToCanonical = new Map<string, string>();
    for (const name of availableNames) {
        normalizedToCanonical.set(normalizeKey(name), name);
    }
    const requestedNorm = normalizeKey(requested);
    const direct = normalizedToCanonical.get(requestedNorm);
    if (direct) return direct;
    for (const candidate of TOOL_NAME_ALIASES[requestedNorm] ?? []) {
        const canonical = normalizedToCanonical.get(normalizeKey(candidate));
        if (canonical) return canonical;
    }
    // Gemini sometimes namespaces the name it calls ("default_api:AttemptCompletion",
    // "functions.Read"); retry with the bare name.
    const bare = stripToolNamespace(requested);
    if (bare !== requested) return resolveToolName(bare, availableNames);
    return null;
}

/** "default_api:AttemptCompletion" / "functions.Read" → the name after the last ':' or '.'. */
export function stripToolNamespace(name: string): string {
    const m = /^[A-Za-z0-9_-]+(?:[:.][A-Za-z0-9_-]+)*[:.]([A-Za-z0-9_-]+)$/.exec(name);
    return m ? m[1] : name;
}

/**
 * Extract the JSON Schema from an AI SDK tool's inputSchema. Both zodSchema()
 * and jsonSchema() wrappers expose a `.jsonSchema` getter; anything else
 * (raw zod, standard schema) returns undefined and healing is skipped.
 */
export function getToolInputJsonSchema(tool: unknown): JsonSchemaLike | undefined {
    const inputSchema = (tool as { inputSchema?: unknown } | null | undefined)?.inputSchema;
    if (!inputSchema || typeof inputSchema !== 'object') return undefined;
    const jsonSchema = (inputSchema as { jsonSchema?: unknown }).jsonSchema;
    if (jsonSchema && typeof jsonSchema === 'object') return jsonSchema as JsonSchemaLike;
    return undefined;
}

/**
 * streamText repairToolCall hook: heals NoSuchToolError (wrong
 * tool name) and InvalidToolInputError (wrong param names / types / missing
 * required with safe fallback). Returns null when nothing was repairable so
 * the original error flows back to the model unchanged.
 */
export const repairToolCall: ToolCallRepairFunction<ToolSet> = async ({ toolCall, tools, inputSchema, error }) => {
    try {
        let toolName = toolCall.toolName;
        if (NoSuchToolError.isInstance(error)) {
            const resolved = resolveToolName(toolName, Object.keys(tools));
            if (!resolved) return null;
            toolName = resolved;
        }

        const schema = (await inputSchema({ toolName })) as JsonSchemaLike;
        const { input, changed, notes } = healToolInput(schema, toolCall.input, toolName);
        const renamedTool = toolName !== toolCall.toolName;
        if (!renamedTool && !changed) return null;

        const summary = [...(renamedTool ? [`tool '${toolCall.toolName}' -> '${toolName}'`] : []), ...notes].join('; ');
        console.log(`[ToolCallRepair] healed ${toolCall.toolName} call: ${summary}`);

        return {
            ...toolCall,
            toolName,
            input: JSON.stringify(input),
        };
    } catch (repairError) {
        console.warn('[ToolCallRepair] repair attempt failed:', repairError);
        return null;
    }
};
