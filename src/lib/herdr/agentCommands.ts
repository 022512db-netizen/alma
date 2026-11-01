// What "/" offers in a pane's composer: the agent's own slash commands, and
// the custom commands and skills its computer has for it (from
// /api/herdr/commands; a computer on an older Alma has none to give, and the
// built-in ones still show). Discord: JPlay.

export interface HerdrSlashCommand {
    /** Typed after the slash. */
    name: string;
    description: string;
    hint?: string;
    source: 'builtin' | 'command' | 'skill' | 'prompt';
}

const builtin = (name: string, description: string, hint?: string): HerdrSlashCommand => ({ name, description, hint, source: 'builtin' });

/**
 * Claude Code's commands that do their work from the text alone. Those that
 * open a picker on the terminal (/config, /resume, /model with no name…)
 * are left out: the chat can't show the picker, and Claude stays in it.
 */
const CLAUDE: HerdrSlashCommand[] = [
    builtin('compact', 'Clear the conversation but keep a summary in context', '<instructions>'),
    builtin('clear', 'Clear the conversation and free up context'),
    builtin('context', 'Show how the context is used'),
    builtin('cost', 'Show the cost and duration of this session'),
    builtin('init', 'Write a CLAUDE.md with notes on the codebase'),
    builtin('review', 'Review a pull request', '<pr>'),
    builtin('security-review', 'Review the changes on this branch for security issues'),
    builtin('pr-comments', 'Get the comments on a GitHub pull request', '<pr>'),
    builtin('add-dir', 'Add a working directory', '<path>'),
    builtin('model', 'Switch to another model', '<model>'),
];

/** Codex's commands; they open on the screen (see commandShowsOnScreen). */
const CODEX: HerdrSlashCommand[] = [
    builtin('model', 'Choose what model and reasoning effort to use'),
    builtin('permissions', 'Choose what Codex is allowed to do'),
    builtin('review', 'Review any changes and find issues'),
    builtin('new', 'Start a new chat during a conversation'),
    builtin('resume', 'Resume a saved chat'),
    builtin('fork', 'Fork the current chat'),
    builtin('init', 'Create an AGENTS.md file with instructions for Codex'),
    builtin('compact', 'Summarize the conversation to prevent hitting the context limit'),
    builtin('diff', 'Show git diff (including untracked files)'),
    builtin('mention', 'Mention a file'),
    builtin('status', 'Show current session configuration and token usage'),
    builtin('mcp', 'List configured MCP tools'),
    builtin('quit', 'Exit Codex'),
];

/** pi's commands; they open on the screen too. */
const PI: HerdrSlashCommand[] = [
    builtin('model', 'Select model', '<provider/model>'),
    builtin('thinking', 'Set thinking level', '<level>'),
    builtin('new', 'Start a new session'),
    builtin('resume', 'Resume a different session'),
    builtin('compact', 'Manually compact the session context'),
    builtin('tree', 'Navigate the session tree'),
    builtin('fork', 'Create a new fork from a previous user message'),
    builtin('clone', 'Duplicate the current session at the current position'),
    builtin('session', 'Show session info and stats'),
    builtin('name', 'Set session display name'),
    builtin('settings', 'Open settings menu'),
    builtin('scoped-models', 'Enable or disable models for Ctrl+P cycling'),
    builtin('export', 'Export the session'),
    builtin('copy', 'Copy the last agent message to the clipboard'),
    builtin('reload', 'Reload keybindings, extensions, skills, prompts and themes'),
    builtin('hotkeys', 'Show all keyboard shortcuts'),
    builtin('quit', 'Quit pi'),
];

/** The pane's agent's built-in commands; none for a shell or an agent herdr doesn't know. */
export function builtinSlashCommands(agent: string | null): HerdrSlashCommand[] {
    switch (agent) {
        case 'claude':
            return CLAUDE;
        case 'codex':
            return CODEX;
        case 'pi':
            return PI;
        default:
            return [];
    }
}

/** The computer's answer, kept to what it should be; anything else is dropped. */
export function parseSlashCommands(json: unknown): HerdrSlashCommand[] {
    const list = (json as { commands?: unknown } | null)?.commands;
    if (!Array.isArray(list)) return [];
    const out: HerdrSlashCommand[] = [];
    for (const c of list) {
        if (!c || typeof c !== 'object') continue;
        const { name, description, hint, source } = c as Record<string, unknown>;
        if (typeof name !== 'string' || !/^[\w:.-]+$/.test(name)) continue;
        out.push({
            name,
            description: typeof description === 'string' ? description : '',
            hint: typeof hint === 'string' && hint ? hint : undefined,
            source: source === 'skill' || source === 'prompt' ? source : 'command',
        });
    }
    return out;
}

/** The built-ins, then the computer's own; one of the user's with a built-in's name replaces it, as in the agents. */
export function mergeSlashCommands(builtins: HerdrSlashCommand[], own: HerdrSlashCommand[]): HerdrSlashCommand[] {
    const mine = new Set(own.map(c => c.name));
    return [...builtins.filter(c => !mine.has(c.name)), ...own];
}

/**
 * What is typed after the slash while the message is still just a command
 * name ("/", "/rev", "/skill:br"), else null. A path ("/Users/me/x.png") or a
 * command already followed by its arguments isn't one.
 */
export function slashQuery(text: string): string | null {
    const m = /^\/([\w:.-]*)$/.exec(text);
    return m ? m[1] : null;
}

/** The commands for `query`: names that start with it first, then names and descriptions that contain it. */
export function matchSlashCommands(commands: HerdrSlashCommand[], query: string): HerdrSlashCommand[] {
    const q = query.toLowerCase();
    if (!q) return commands;
    const rank = (c: HerdrSlashCommand) => {
        const n = c.name.toLowerCase();
        if (n.startsWith(q) || n.split(':').some(part => part.startsWith(q))) return 0;
        if (n.includes(q)) return 1;
        if (c.description.toLowerCase().includes(q)) return 2;
        return 3;
    };
    return commands
        .map((c, i) => ({ c, i, r: rank(c) }))
        .filter(x => x.r < 3)
        .sort((a, b) => a.r - b.r || a.i - b.i)
        .map(x => x.c);
}
