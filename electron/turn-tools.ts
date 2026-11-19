/**
 * go-bridge(turntools): the per-turn tool set's built-in definitions come from
 * the Go server's catalog (server-go/internal/turntools/builtin_tools.json,
 * recorded from builtInTools by turn-tools.golden.test.ts).
 *
 * The Go server puts ALMA_GO_TURN_TOOLS_BUILTIN=<key>:<digest>,... in Node's
 * env (unless ALMA_NODE_TURN_TOOLS_BUILTIN=1): each catalog key with the
 * first 16 hex digits of the sha256 of its compact wire JSON. A Go-driven
 * prepare then sends a built-in tool as `{name, builtin: <catalog key>}`
 * (plus its native / mcp tags) and Go fills in type, description and
 * inputSchema. Only a tool that IS Node's builtInTools[name] (the same
 * object), and whose live definition hashes to the catalog's, is sent that
 * way: a plugin or MCP tool of the same name, a built-in some code replaced,
 * or a definition that differs here (a platform-dependent description) still
 * carries its own definition.
 */
import { createHash } from 'crypto';
import { toolSchemas } from './go-turn-bridge';
import { builtInEditTools, builtInTools } from './tools/builtInTools';

export const HASHLINE_EDIT_KEY = 'EditHashline';

export type BuiltInCatalog = { tools: Array<Record<string, unknown>>; hashlineEdit: Record<string, unknown> };

/** The catalog: every builtInTools entry in order, plus the hashline Edit. */
export async function builtInCatalogEntries(tools: Record<string, any>, hashlineEdit: any): Promise<BuiltInCatalog> {
    const [edit] = await toolSchemas({ Edit: hashlineEdit });
    return { tools: await toolSchemas(tools), hashlineEdit: edit };
}

/** The catalog digest of one wire entry (turntools.digest). */
export function catalogDigest(entry: Record<string, unknown>): string {
    return createHash('sha256').update(JSON.stringify(entry)).digest('hex').slice(0, 16);
}

let parsedEnv: string | undefined;
let goDigests: Map<string, string> | null = null;

/** The Go catalog's digests by key, or null when Go does not fill in built-ins. */
function catalogDigests(): Map<string, string> | null {
    const raw = process.env.ALMA_GO_TURN_TOOLS_BUILTIN;
    if (!raw || process.env.ALMA_NODE_TURN_TOOLS_BUILTIN === '1') return null;
    if (raw !== parsedEnv) {
        parsedEnv = raw;
        goDigests = new Map();
        for (const kv of raw.split(',')) {
            const i = kv.lastIndexOf(':');
            if (i > 0) goDigests.set(kv.slice(0, i), kv.slice(i + 1));
        }
    }
    return goDigests;
}

/** Whether Go fills in this turn's built-in definitions. */
export function builtInToolsInGo(): boolean {
    return catalogDigests() !== null;
}

// The live definition's digest, once per tool object.
const liveDigests = new WeakMap<object, Promise<string>>();

function liveDigest(name: string, tool: object): Promise<string> {
    let d = liveDigests.get(tool);
    if (!d) {
        d = toolSchemas({ [name]: tool }).then(([entry]) => (entry ? catalogDigest(entry) : ''));
        liveDigests.set(tool, d);
    }
    return d;
}

/**
 * The catalog key prepare sends for `tool` under `name`, or undefined to send
 * its definition.
 */
export async function builtinToolKey(name: string, tool: unknown): Promise<string | undefined> {
    const digests = catalogDigests();
    if (!digests || !tool || typeof tool !== 'object') return undefined;
    let key: string | undefined;
    if (name === 'Edit') {
        key = tool === builtInEditTools.strReplace ? 'Edit' : tool === builtInEditTools.hashline ? HASHLINE_EDIT_KEY : undefined;
    } else if (Object.prototype.hasOwnProperty.call(builtInTools, name) && (builtInTools as Record<string, unknown>)[name] === tool) {
        key = name;
    }
    if (!key) return undefined;
    const want = digests.get(key);
    if (!want) return undefined;
    return (await liveDigest(name, tool)) === want ? key : undefined;
}
