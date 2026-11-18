// The slash commands a pane's agent has besides its built-in ones: Claude
// Code's custom commands and skills, Codex's saved prompts, pi's prompts and
// skills, from the user's folder and the pane's project. The composer lists
// them when "/" is typed (Discord: JPlay). Read-only, names and one-line
// descriptions only; a file's body never leaves the computer.

import fs from 'fs';
import path from 'path';

export interface AgentCommand {
    /** Typed after the slash: `review`, `frontend:lint`, `skill:brave-search`. */
    name: string;
    description: string;
    /** What goes after the name (`<file>`), when the command says. */
    hint?: string;
    source: 'command' | 'skill' | 'prompt';
}

const MAX_ENTRIES = 400;
const MAX_HEAD = 8 * 1024;

/** The first part of a file, enough for its frontmatter and first line. */
function head(file: string): string {
    let fd: number | null = null;
    try {
        fd = fs.openSync(file, 'r');
        const buf = Buffer.alloc(MAX_HEAD);
        const n = fs.readSync(fd, buf, 0, MAX_HEAD, 0);
        return buf.subarray(0, n).toString('utf8');
    } catch {
        return '';
    } finally {
        if (fd !== null) fs.closeSync(fd);
    }
}

const unquote = (s: string) => s.trim().replace(/^(['"])(.*)\1$/, '$2');

/** `description`, `argument-hint` and `name` from YAML frontmatter, and the first line of the body. */
export function describeCommand(text: string): { name?: string; description: string; hint?: string } {
    let body = text;
    const fields: Record<string, string> = {};
    const fm = /^---\r?\n([\s\S]*?)\r?\n---\r?\n?/.exec(text);
    if (fm) {
        body = text.slice(fm[0].length);
        for (const line of fm[1].split(/\r?\n/)) {
            const m = /^([A-Za-z][\w-]*):\s*(.*)$/.exec(line);
            if (m && m[2] && !/^[|>]/.test(m[2])) fields[m[1].toLowerCase()] = unquote(m[2]);
        }
    }
    const first = body
        .split(/\r?\n/)
        .map(l => l.trim())
        .find(l => l && !l.startsWith('#') && !l.startsWith('<!--'));
    const description = (fields.description ?? first ?? '').slice(0, 200);
    return { name: fields.name, description, hint: fields['argument-hint'] || undefined };
}

function listDir(dir: string): fs.Dirent[] {
    try {
        return fs.readdirSync(dir, { withFileTypes: true });
    } catch {
        return [];
    }
}

const isDir = (dir: string, e: fs.Dirent) => {
    if (e.isDirectory()) return true;
    if (!e.isSymbolicLink()) return false;
    try {
        return fs.statSync(path.join(dir, e.name)).isDirectory();
    } catch {
        return false;
    }
};

/** `*.md` files in `dir`, and in its folders as `folder:name` when `nested`. */
function markdownCommands(dir: string, nested: boolean, prefix = '', depth = 0): { name: string; file: string }[] {
    const out: { name: string; file: string }[] = [];
    for (const e of listDir(dir)) {
        if (e.name.startsWith('.')) continue;
        if (isDir(dir, e)) {
            if (nested && depth < 3) out.push(...markdownCommands(path.join(dir, e.name), nested, `${prefix}${e.name}:`, depth + 1));
        } else if (e.name.toLowerCase().endsWith('.md')) {
            out.push({ name: prefix + e.name.slice(0, -3), file: path.join(dir, e.name) });
        }
    }
    return out;
}

/** Skills: a folder each, with a SKILL.md. */
function skills(dir: string): { name: string; file: string }[] {
    return listDir(dir)
        .filter(e => !e.name.startsWith('.') && isDir(dir, e))
        .map(e => ({ name: e.name, file: path.join(dir, e.name, 'SKILL.md') }))
        .filter(s => fs.existsSync(s.file));
}

export interface CommandRoots {
    home: string;
    /** The pane's folder, when herdr knows it. */
    cwd: string | null;
    /** CLAUDE_CONFIG_DIR, when set. */
    claudeConfigDir?: string;
    /** CODEX_HOME, when set. */
    codexHome?: string;
}

/**
 * The agent's own commands and skills found on this computer. The project's
 * come first and win over the user's of the same name, as in the agents.
 */
export function listAgentCommands(agent: string, roots: CommandRoots): AgentCommand[] {
    const found: AgentCommand[] = [];
    const add = (items: { name: string; file: string }[], source: AgentCommand['source'], name: (n: string) => string = n => n) => {
        for (const item of items) {
            if (found.length >= MAX_ENTRIES) return;
            const d = describeCommand(head(item.file));
            const own = source === 'skill' && d.name && /^[\w:.-]+$/.test(d.name) ? d.name : item.name;
            found.push({ name: name(own), description: d.description, hint: d.hint, source });
        }
    };
    const project = roots.cwd;
    if (agent === 'claude') {
        const configs = [...new Set([roots.claudeConfigDir, path.join(roots.home, '.claude')].filter((d): d is string => !!d))];
        if (project) {
            add(markdownCommands(path.join(project, '.claude', 'commands'), true), 'command');
            add(skills(path.join(project, '.claude', 'skills')), 'skill');
        }
        for (const dir of configs) {
            add(markdownCommands(path.join(dir, 'commands'), true), 'command');
            add(skills(path.join(dir, 'skills')), 'skill');
        }
    } else if (agent === 'codex') {
        add(markdownCommands(path.join(roots.codexHome || path.join(roots.home, '.codex'), 'prompts'), false), 'prompt', n => `prompts:${n}`);
    } else if (agent === 'pi') {
        if (project) {
            add(markdownCommands(path.join(project, '.pi', 'prompts'), false), 'prompt');
            add(skills(path.join(project, '.pi', 'skills')), 'skill', n => `skill:${n}`);
        }
        add(markdownCommands(path.join(roots.home, '.pi', 'agent', 'prompts'), false), 'prompt');
        add(skills(path.join(roots.home, '.pi', 'agent', 'skills')), 'skill', n => `skill:${n}`);
    } else if (agent === 'omp') {
        // oh-my-pi reads its own .omp folders first, then the shared .agents
        // (and .agent) ones, then Claude Code's: commands and prompts are
        // typed by name, skills as skill:<name>, as pi's.
        const skill = (n: string) => `skill:${n}`;
        const own = (base: string) => {
            add(markdownCommands(path.join(base, 'commands'), false), 'command');
            add(markdownCommands(path.join(base, 'prompts'), false), 'prompt');
            add(skills(path.join(base, 'skills')), 'skill', skill);
        };
        if (project) own(path.join(project, '.omp'));
        own(path.join(roots.home, '.omp', 'agent'));
        for (const dir of ['.agents', '.agent']) {
            if (project) own(path.join(project, dir));
            own(path.join(roots.home, dir));
        }
        if (project) {
            add(markdownCommands(path.join(project, '.claude', 'commands'), true), 'command');
            add(skills(path.join(project, '.claude', 'skills')), 'skill', skill);
        }
        add(markdownCommands(path.join(roots.home, '.claude', 'commands'), true), 'command');
        add(skills(path.join(roots.home, '.claude', 'skills')), 'skill', skill);
    }
    const seen = new Set<string>();
    return found.filter(c => {
        if (seen.has(c.name)) return false;
        seen.add(c.name);
        return true;
    });
}
