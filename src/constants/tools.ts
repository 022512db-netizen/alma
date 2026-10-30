export type ToolGroupId = 'workspace' | 'shell' | 'web' | 'planning';

export type ToolDefinition = {
    labelKey: string;
    descriptionKey: string;
    group: ToolGroupId;
};

export const TOOL_DEFINITIONS = {
    Task: {
        labelKey: 'chat.tools.items.Task.label',
        descriptionKey: 'chat.tools.items.Task.description',
        group: 'planning',
    },
    TodoWrite: {
        labelKey: 'chat.tools.items.TodoWrite.label',
        descriptionKey: 'chat.tools.items.TodoWrite.description',
        group: 'planning',
    },
    EnterPlanMode: {
        labelKey: 'chat.tools.items.EnterPlanMode.label',
        descriptionKey: 'chat.tools.items.EnterPlanMode.description',
        group: 'planning',
    },
    ExitPlanMode: {
        labelKey: 'chat.tools.items.ExitPlanMode.label',
        descriptionKey: 'chat.tools.items.ExitPlanMode.description',
        group: 'planning',
    },
    Skill: {
        labelKey: 'chat.tools.items.Skill.label',
        descriptionKey: 'chat.tools.items.Skill.description',
        group: 'planning',
    },
    SlashCommand: {
        labelKey: 'chat.tools.items.SlashCommand.label',
        descriptionKey: 'chat.tools.items.SlashCommand.description',
        group: 'planning',
    },
    Bash: {
        labelKey: 'chat.tools.items.Bash.label',
        descriptionKey: 'chat.tools.items.Bash.description',
        group: 'shell',
    },
    BashOutput: {
        labelKey: 'chat.tools.items.BashOutput.label',
        descriptionKey: 'chat.tools.items.BashOutput.description',
        group: 'shell',
    },
    KillShell: {
        labelKey: 'chat.tools.items.KillShell.label',
        descriptionKey: 'chat.tools.items.KillShell.description',
        group: 'shell',
    },
    Glob: {
        labelKey: 'chat.tools.items.Glob.label',
        descriptionKey: 'chat.tools.items.Glob.description',
        group: 'workspace',
    },
    Grep: {
        labelKey: 'chat.tools.items.Grep.label',
        descriptionKey: 'chat.tools.items.Grep.description',
        group: 'workspace',
    },
    Read: {
        labelKey: 'chat.tools.items.Read.label',
        descriptionKey: 'chat.tools.items.Read.description',
        group: 'workspace',
    },
    Edit: {
        labelKey: 'chat.tools.items.Edit.label',
        descriptionKey: 'chat.tools.items.Edit.description',
        group: 'workspace',
    },
    Write: {
        labelKey: 'chat.tools.items.Write.label',
        descriptionKey: 'chat.tools.items.Write.description',
        group: 'workspace',
    },
    NotebookEdit: {
        labelKey: 'chat.tools.items.NotebookEdit.label',
        descriptionKey: 'chat.tools.items.NotebookEdit.description',
        group: 'workspace',
    },
    WebFetch: {
        labelKey: 'chat.tools.items.WebFetch.label',
        descriptionKey: 'chat.tools.items.WebFetch.description',
        group: 'web',
    },
    WebSearch: {
        labelKey: 'chat.tools.items.WebSearch.label',
        descriptionKey: 'chat.tools.items.WebSearch.description',
        group: 'web',
    },
    ToolSearch: {
        labelKey: 'chat.tools.items.ToolSearch.label',
        descriptionKey: 'chat.tools.items.ToolSearch.description',
        group: 'planning',
    },
} as const satisfies Record<string, ToolDefinition>;

export type ToolKey = keyof typeof TOOL_DEFINITIONS;

export type ToolGroup = {
    id: ToolGroupId;
    labelKey: string;
    tools: Array<{
        key: ToolKey;
        labelKey: string;
        descriptionKey: string;
    }>;
};

const GROUP_LABEL_KEYS: Record<ToolGroupId, string> = {
    workspace: 'chat.tools.groups.workspace',
    shell: 'chat.tools.groups.shell',
    web: 'chat.tools.groups.web',
    planning: 'chat.tools.groups.planning',
};

const GROUP_ORDER: ToolGroupId[] = ['web', 'workspace', 'shell', 'planning'];

export const TOOL_GROUPS: ToolGroup[] = GROUP_ORDER.map(groupId => ({
    id: groupId,
    labelKey: GROUP_LABEL_KEYS[groupId],
    tools: (Object.entries(TOOL_DEFINITIONS) as Array<[ToolKey, ToolDefinition]>)
        .filter(([, definition]) => definition.group === groupId)
        .map(([key, definition]) => ({
            key,
            labelKey: definition.labelKey,
            descriptionKey: definition.descriptionKey,
        })),
}));

export const ALL_TOOL_KEYS = Object.keys(TOOL_DEFINITIONS) as ToolKey[];

const TOOL_ORDER_INDEX = new Map<ToolKey, number>(ALL_TOOL_KEYS.map((key, index) => [key, index]));

export const sortToolKeys = (keys: ToolKey[]): ToolKey[] => {
    return [...new Set(keys)].sort((a, b) => {
        const aIndex = TOOL_ORDER_INDEX.get(a) ?? 0;
        const bIndex = TOOL_ORDER_INDEX.get(b) ?? 0;
        return aIndex - bIndex;
    });
};

// Special value for auto tool selection mode
export const AUTO_TOOL_SELECTION = '__auto__' as const;
export type ToolSelectionMode = ToolKey[] | typeof AUTO_TOOL_SELECTION;
// Extended type that also supports MCP tools (format: serverName__toolName)
export type ExtendedToolSelectionMode = (ToolKey | string)[] | typeof AUTO_TOOL_SELECTION;

/**
 * The MCP servers whose tools a selection contains. A default of "All tools"
 * carries every enabled server's tools, so the picker must show those servers
 * as selected; otherwise its "Select all", which follows the selected servers,
 * offers 18 tools while the chat is sending 113 (Discord: Margma).
 */
export function mcpServersOfTools(tools: ExtendedToolSelectionMode, mcpTools: ReadonlyArray<{ id: string; serverName: string }>): string[] {
    if (tools === AUTO_TOOL_SELECTION) return [];
    const selected = new Set(tools);
    return [...new Set(mcpTools.filter(tool => selected.has(tool.id)).map(tool => tool.serverName))];
}
