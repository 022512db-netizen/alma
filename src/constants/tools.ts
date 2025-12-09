export type ToolGroupId = 'workspace' | 'shell' | 'web' | 'planning' | 'system';

export type ToolDefinition = {
    labelKey: string;
    descriptionKey: string;
    group: ToolGroupId;
    /** Platform restriction - tool only available on this platform (e.g., 'darwin' for macOS) */
    platformOnly?: string;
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
    AppleScript: {
        labelKey: 'chat.tools.items.AppleScript.label',
        descriptionKey: 'chat.tools.items.AppleScript.description',
        group: 'system',
        platformOnly: 'darwin',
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
    system: 'chat.tools.groups.system',
};

const GROUP_ORDER: ToolGroupId[] = ['web', 'workspace', 'shell', 'system', 'planning'];

/**
 * Get tool groups filtered by platform
 */
export function getToolGroups(platform?: string): ToolGroup[] {
    return GROUP_ORDER.map(groupId => ({
        id: groupId,
        labelKey: GROUP_LABEL_KEYS[groupId],
        tools: (Object.entries(TOOL_DEFINITIONS) as Array<[ToolKey, ToolDefinition]>)
            .filter(([, definition]) => {
                if (definition.group !== groupId) return false;
                // Filter by platform if specified
                if (definition.platformOnly && platform && definition.platformOnly !== platform) {
                    return false;
                }
                return true;
            })
            .map(([key, definition]) => ({
                key,
                labelKey: definition.labelKey,
                descriptionKey: definition.descriptionKey,
            })),
    })).filter(group => group.tools.length > 0); // Remove empty groups
}

// Default tool groups (includes all tools, platform filtering happens at runtime)
export const TOOL_GROUPS: ToolGroup[] = getToolGroups();

/**
 * Get all tool keys filtered by platform
 */
export function getAllToolKeys(platform?: string): ToolKey[] {
    return (Object.entries(TOOL_DEFINITIONS) as Array<[ToolKey, ToolDefinition]>)
        .filter(([, definition]) => {
            if (definition.platformOnly && platform && definition.platformOnly !== platform) {
                return false;
            }
            return true;
        })
        .map(([key]) => key);
}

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
