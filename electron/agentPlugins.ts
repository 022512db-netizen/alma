/**
 * Agent Plugins 1.0 (agent-plugins.org): a folder with a plugin.json, skills
 * in skills/<name>/SKILL.md and MCP servers in mcp.json. Alma looks for them
 * in ~/.agents/plugins/<plugin>/, the spec's own example place, so a plugin
 * installed there for any agent works here too (Discord: xsw).
 * server-go/internal/agentplugins is the same in Go.
 */
import * as fs from 'fs';
import * as path from 'path';

export interface AgentPlugin {
    name: string;
    root: string;
}

export const agentPluginsDir = (home: string): string => path.join(home, '.agents', 'plugins');

/** The plugin's ${PLUGIN_DATA}: ~/.agents/plugins/data/<name>. */
export const agentPluginDataDir = (home: string, name: string): string => path.join(agentPluginsDir(home), 'data', name);

const NAME_RE = /^[a-z0-9]([a-z0-9.-]{0,62}[a-z0-9])?$/;

/** The spec's plugin name: 1–64 of a-z 0-9 - ., alphanumeric at both ends, no "--" or "..". */
export function isValidPluginName(s: string): boolean {
    return NAME_RE.test(s) && !s.includes('--') && !s.includes('..');
}

const SCHEMA_PREFIX = 'https://agent-plugins.org/schemas/';

/**
 * Every plugin under ~/.agents/plugins, in folder-name order. A folder whose
 * plugin.json is missing, unparseable, without the spec's $schema or with a
 * bad name is not a plugin.
 */
export function listAgentPlugins(home: string): AgentPlugin[] {
    const dir = agentPluginsDir(home);
    let names: string[];
    try {
        names = fs.readdirSync(dir).sort();
    } catch {
        return [];
    }
    const out: AgentPlugin[] = [];
    const seen = new Set<string>();
    for (const entry of names) {
        const root = path.join(dir, entry);
        try {
            if (!fs.statSync(root).isDirectory()) continue;
            const m = JSON.parse(fs.readFileSync(path.join(root, 'plugin.json'), 'utf8'));
            const schema = typeof m?.$schema === 'string' ? m.$schema : '';
            const name = typeof m?.name === 'string' ? m.name : '';
            if (!schema.startsWith(SCHEMA_PREFIX) || !isValidPluginName(name) || seen.has(name)) continue;
            seen.add(name);
            out.push({ name, root });
        } catch {
            // not a plugin
        }
    }
    return out;
}

/** Each plugin's skills/ folder that exists. */
export function agentPluginSkillDirs(home: string): string[] {
    const out: string[] = [];
    for (const p of listAgentPlugins(home)) {
        const d = path.join(p.root, 'skills');
        try {
            if (fs.statSync(d).isDirectory()) out.push(d);
        } catch {
            // no skills
        }
    }
    return out;
}

/** An MCP server of a plugin is named the plugin's name when it is the same, else "<plugin>-<server>". */
export const agentPluginServerName = (plugin: string, server: string): string => (server === plugin ? plugin : `${plugin}-${server}`);

const sortedKeys = (o: Record<string, unknown>): string[] => Object.keys(o).sort();

function convert(home: string, p: AgentPlugin, s: unknown): Record<string, unknown> | null {
    if (!s || typeof s !== 'object' || Array.isArray(s)) return null;
    const c = s as Record<string, unknown>;
    const type = typeof c.type === 'string' ? c.type : '';
    if (type === 'stdio') {
        let command = typeof c.command === 'string' ? c.command : '';
        if (!command) return null;
        const data = agentPluginDataDir(home, p.name);
        const expand = (v: string) => v.split('${PLUGIN_ROOT}').join(p.root).split('${PLUGIN_DATA}').join(data);
        if (command.startsWith('./')) command = path.join(p.root, command.slice(2));
        const args: string[] = [];
        if (Array.isArray(c.args)) {
            for (const a of c.args) {
                if (typeof a !== 'string') return null;
                args.push(expand(a));
            }
        }
        const env: Record<string, string> = {};
        if (c.env && typeof c.env === 'object' && !Array.isArray(c.env)) {
            const e = c.env as Record<string, unknown>;
            for (const k of sortedKeys(e)) {
                const v = e[k];
                if (typeof v !== 'string' || k === 'PLUGIN_ROOT' || k === 'PLUGIN_DATA') return null;
                env[k] = expand(v);
            }
        }
        env.PLUGIN_ROOT = p.root;
        env.PLUGIN_DATA = data;
        let cwd = p.root;
        if (typeof c.cwd === 'string' && c.cwd) {
            cwd = expand(c.cwd);
            if (!path.isAbsolute(cwd)) cwd = path.join(p.root, cwd);
        }
        try {
            fs.mkdirSync(data, { recursive: true });
        } catch {
            // the server reports it
        }
        return { command, args, env, cwd };
    }
    if (type === 'streamable-http' || type === 'sse') {
        const url = typeof c.url === 'string' ? c.url : '';
        if (!url.startsWith('http://') && !url.startsWith('https://')) return null;
        const o: Record<string, unknown> = { url };
        if (c.headers && typeof c.headers === 'object' && !Array.isArray(c.headers)) {
            const h = c.headers as Record<string, unknown>;
            const headers: Record<string, string> = {};
            for (const k of sortedKeys(h)) {
                if (typeof h[k] === 'string') headers[k] = h[k] as string;
            }
            o.headers = headers;
        }
        o.transport = type;
        return o;
    }
    return null;
}

/**
 * Every plugin's mcp.json, as entries of Alma's mcp.json: stdio {command,
 * args, env, cwd}, remote {url, headers, transport}. A "./" command is made
 * absolute; ${PLUGIN_ROOT} and ${PLUGIN_DATA} are expanded in args, env values
 * and cwd, and set in env. A server the spec says is invalid is left out.
 */
export function agentPluginMcpServers(home: string): Record<string, Record<string, unknown>> {
    const out: Record<string, Record<string, unknown>> = {};
    for (const p of listAgentPlugins(home)) {
        let servers: Record<string, unknown>;
        try {
            const f = JSON.parse(fs.readFileSync(path.join(p.root, 'mcp.json'), 'utf8'));
            servers = f?.mcpServers;
            if (!servers || typeof servers !== 'object' || Array.isArray(servers)) continue;
        } catch {
            continue;
        }
        for (const k of sortedKeys(servers)) {
            const c = convert(home, p, servers[k]);
            if (c) out[agentPluginServerName(p.name, k)] = c;
        }
    }
    return out;
}

/** The servers Alma starts: mcp.json's own, then each plugin server whose name mcp.json does not use. */
export function withAgentPluginServers<T>(servers: Record<string, T> | undefined, home: string): Record<string, T> {
    const plugins = agentPluginMcpServers(home);
    if (Object.keys(plugins).length === 0) return servers ?? {};
    const out: Record<string, T> = { ...(servers ?? {}) };
    for (const [k, v] of Object.entries(plugins)) {
        if (!(k in out)) out[k] = v as T;
    }
    return out;
}
