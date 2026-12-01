/**
 * The tool selection a send without a tool picker gets.
 *
 * The iOS and Android apps have no tool picker: every send carries
 * `tools: ["__auto__"]` and `enabledMCPServerIds: []`. The desktop composer
 * sends the thread's saved selection, else Settings → Chat's default tool
 * selection (all / none / auto), and in auto mode every enabled MCP server.
 * So a chat started on the phone ran on auto-picked tools with no MCP even
 * when the desktop default was "all", and when the tool analysis picked
 * nothing the model had only ToolSearch and said that no tools (no Skill,
 * no Read) were enabled in the conversation (Discord: emmm).
 *
 * This reads such a send the way the desktop composer would for the same
 * thread. Any other send (a hand-picked list, auto with MCP servers named)
 * is the sender's own choice and is kept.
 */

export const AUTO_TOOLS = '__auto__';

/** src/constants/tools.ts / desktop-native composer_tools.go, in definition order. */
export const ALL_BUILT_IN_TOOL_KEYS = [
    'Task',
    'TodoWrite',
    'EnterPlanMode',
    'ExitPlanMode',
    'Skill',
    'SlashCommand',
    'Bash',
    'BashOutput',
    'KillShell',
    'Glob',
    'Grep',
    'Read',
    'Edit',
    'Write',
    'NotebookEdit',
    'WebFetch',
    'WebSearch',
    'ToolSearch',
] as const;

export type ClientToolSelectionInput = {
    tools: unknown;
    enabledMCPServerIds: unknown;
    /** chat_threads.tools: a list, "__auto__", or unset. */
    threadTools: unknown;
    /** settings.chat.defaultToolSelection. */
    defaultToolSelection: unknown;
    /** The tools of the connected MCP servers (id = buildMCPToolId). */
    mcpTools: ReadonlyArray<{ id: string; serverName: string }>;
};

export type ClientToolSelection =
    | { tools: unknown; enabledMCPServerIds: unknown; resolved: false }
    | { tools: string[]; enabledMCPServerIds: string[]; resolved: string };

/** True for the pickerless send: exactly ["__auto__"] and no MCP servers. */
export function isPickerlessSend(tools: unknown, enabledMCPServerIds: unknown): boolean {
    return (
        Array.isArray(tools) &&
        tools.length === 1 &&
        tools[0] === AUTO_TOOLS &&
        (enabledMCPServerIds === undefined || enabledMCPServerIds === null || (Array.isArray(enabledMCPServerIds) && enabledMCPServerIds.length === 0))
    );
}

function uniq(xs: string[]): string[] {
    return [...new Set(xs)];
}

export function resolveClientToolSelection(input: ClientToolSelectionInput): ClientToolSelection {
    const { tools, enabledMCPServerIds } = input;
    if (!isPickerlessSend(tools, enabledMCPServerIds)) return { tools, enabledMCPServerIds, resolved: false };

    const allServers = uniq(input.mcpTools.map(t => t.serverName));

    // The thread's own selection, as the desktop composer saved it.
    if (Array.isArray(input.threadTools)) {
        const keys = input.threadTools.filter((k): k is string => typeof k === 'string');
        const picked = new Set(keys);
        const servers = uniq(input.mcpTools.filter(t => picked.has(t.id)).map(t => t.serverName));
        return { tools: keys, enabledMCPServerIds: servers, resolved: 'thread' };
    }
    if (input.threadTools === AUTO_TOOLS) {
        return { tools: [AUTO_TOOLS], enabledMCPServerIds: allServers, resolved: 'thread-auto' };
    }

    // No selection saved: the default a new desktop chat starts with.
    switch (input.defaultToolSelection) {
        case 'all':
            return {
                tools: [...ALL_BUILT_IN_TOOL_KEYS, ...input.mcpTools.map(t => t.id)],
                enabledMCPServerIds: allServers,
                resolved: 'default-all',
            };
        case 'none':
            return { tools: [], enabledMCPServerIds: [], resolved: 'default-none' };
        default:
            return { tools: [AUTO_TOOLS], enabledMCPServerIds: allServers, resolved: 'default-auto' };
    }
}
