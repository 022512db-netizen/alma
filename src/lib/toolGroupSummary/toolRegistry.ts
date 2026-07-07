import type { ToolDescriptor } from './types';

const K = 'toolGroupSummary';

/**
 * Canonical tool descriptors. Aliases cover Alma/Claude tool names (Read, Bash,
 * Grep…), snake_case variants, and CLI/ACP spellings. Unknown tools fall back to
 * UNKNOWN_DESCRIPTOR. Object fields are matched against the tool's `input` args.
 */
const TOOL_DESCRIPTORS: ToolDescriptor[] = [
    {
        canonical: 'read_file',
        category: 'file_read',
        group: 'read',
        actionKey: `${K}.action.read`,
        objectFields: ['file_path', 'filePath', 'path', 'notebook_path', 'name', 'file'],
        noObjectKey: `${K}.noObject.read`,
    },
    {
        canonical: 'write_file',
        category: 'file_write',
        group: 'modify',
        actionKey: `${K}.action.write`,
        objectFields: ['file_path', 'filePath', 'path'],
        noObjectKey: `${K}.noObject.write`,
    },
    {
        canonical: 'edit_file',
        category: 'file_edit',
        group: 'modify',
        actionKey: `${K}.action.edit`,
        objectFields: ['file_path', 'filePath', 'path', 'notebook_path'],
        noObjectKey: `${K}.noObject.edit`,
    },
    {
        canonical: 'delete_file',
        category: 'file_delete',
        group: 'modify',
        actionKey: `${K}.action.delete`,
        objectFields: ['target_file', 'file_path', 'filePath', 'path', 'file'],
        noObjectKey: `${K}.noObject.delete`,
    },
    {
        canonical: 'list_dir',
        category: 'dir_list',
        group: 'read',
        actionKey: `${K}.action.list`,
        objectFields: ['path', 'target_directory', 'directory', 'root'],
        noObjectKey: `${K}.noObject.list`,
    },
    {
        canonical: 'search_file',
        category: 'file_search',
        group: 'search',
        actionKey: `${K}.action.searchFile`,
        objectFields: ['pattern', 'glob', 'query', 'path'],
        noObjectKey: `${K}.noObject.searchFile`,
    },
    {
        canonical: 'search_content',
        category: 'content_search',
        group: 'search',
        actionKey: `${K}.action.searchContent`,
        objectFields: ['pattern', 'query', 'regex', 'path'],
        noObjectKey: `${K}.noObject.searchContent`,
    },
    {
        canonical: 'read_lints',
        category: 'diagnostics',
        group: 'diagnostics',
        actionKey: `${K}.action.lints`,
        objectFields: ['paths', 'path', 'target'],
        noObjectKey: `${K}.noObject.lints`,
    },
    {
        canonical: 'run_command',
        category: 'command',
        group: 'command',
        actionKey: `${K}.action.command`,
        objectFields: ['command'],
        noObjectKey: `${K}.noObject.command`,
    },
    {
        canonical: 'run_script',
        category: 'command',
        group: 'command',
        actionKey: `${K}.action.command`,
        objectFields: ['description', 'script'],
        noObjectKey: `${K}.noObject.command`,
    },
    {
        canonical: 'web_search',
        category: 'web_search',
        group: 'research',
        actionKey: `${K}.action.webSearch`,
        objectFields: ['query'],
        noObjectKey: `${K}.noObject.webSearch`,
    },
    {
        canonical: 'web_fetch',
        category: 'web_fetch',
        group: 'research',
        actionKey: `${K}.action.webFetch`,
        objectFields: ['url', 'title'],
        noObjectKey: `${K}.noObject.webFetch`,
    },
    {
        canonical: 'codebase_search',
        category: 'codebase_search',
        group: 'search',
        actionKey: `${K}.action.codebaseSearch`,
        objectFields: ['query'],
        noObjectKey: `${K}.noObject.codebaseSearch`,
    },
    {
        canonical: 'todo_write',
        category: 'todo',
        group: 'plan',
        actionKey: `${K}.action.todo`,
        objectFields: [],
        noObjectKey: `${K}.noObject.todo`,
    },
    {
        canonical: 'exit_plan_mode',
        category: 'plan_exit',
        group: 'plan',
        actionKey: `${K}.action.exitPlan`,
        objectFields: [],
        noObjectKey: `${K}.noObject.exitPlan`,
    },
    {
        canonical: 'subtask',
        category: 'subtask',
        group: 'collab',
        actionKey: `${K}.action.subtask`,
        objectFields: ['description', 'subagent_type', 'subagent_name', 'prompt'],
        noObjectKey: `${K}.noObject.subtask`,
    },
    {
        canonical: 'use_skill',
        category: 'skill',
        group: 'other',
        actionKey: `${K}.action.skill`,
        objectFields: ['skill', 'command', 'name'],
        noObjectKey: `${K}.noObject.skill`,
    },
    {
        canonical: 'ask_user_question',
        category: 'user_question',
        group: 'other',
        actionKey: `${K}.action.userQuestion`,
        objectFields: [],
        noObjectKey: `${K}.noObject.userQuestion`,
    },
    {
        canonical: 'image_gen',
        category: 'image_gen',
        group: 'other',
        actionKey: `${K}.action.imageGen`,
        objectFields: ['prompt'],
        noObjectKey: `${K}.noObject.imageGen`,
    },
    {
        canonical: 'mcp_call_tool',
        category: 'mcp_call',
        group: 'external',
        actionKey: `${K}.action.mcpCall`,
        objectFields: ['toolName', 'serverName', 'name'],
        noObjectKey: `${K}.noObject.mcpCall`,
    },
];

/** alias (lowercase) -> canonical. Built once. */
const ALIAS_TO_CANONICAL = new Map<string, string>();
/** canonical -> descriptor. */
const CANONICAL_TO_DESCRIPTOR = new Map<string, ToolDescriptor>();

/** Human-facing tool-name aliases → canonical id. */
const EXTRA_ALIASES: Record<string, string[]> = {
    read_file: ['read', 'read-file', 'readfile', 'view', 'cat_file'],
    write_file: ['write', 'write_to_file', 'create_file', 'writefile'],
    edit_file: ['edit', 'multiedit', 'multi_edit', 'replace_in_file', 'apply_patch', 'str_replace', 'notebookedit', 'notebook_edit'],
    delete_file: ['delete_files', 'delete-file', 'rm_file', 'remove_file'],
    list_dir: ['ls', 'list-dir', 'list_files', 'list-files', 'listdirectory'],
    search_file: ['glob', 'search-file', 'search_files', 'findfiles', 'find_files'],
    search_content: ['grep', 'search-content', 'ripgrep', 'rg'],
    read_lints: ['read-lints', 'lints', 'diagnostics', 'get_diagnostics'],
    run_command: ['bash', 'bashoutput', 'killshell', 'execute', 'execute_command', 'run_terminal_cmd', 'shell', 'terminal'],
    run_script: ['run-script', 'ptc', 'code_execution'],
    web_search: ['websearch', 'web-search', 'search_web'],
    web_fetch: ['webfetch', 'web-fetch', 'fetch', 'fetch_url', 'browse'],
    codebase_search: ['codebasesearch', 'semantic_search'],
    todo_write: ['todowrite', 'todo-write', 'update_todos', 'todo'],
    exit_plan_mode: ['exitplanmode', 'exit-plan-mode'],
    subtask: ['task', 'agent', 'dispatch_agent', 'run_subagent'],
    use_skill: ['skill', 'use-skill', 'invoke_skill', 'runskill'],
    ask_user_question: ['askuserquestion', 'ask-user-question', 'ask_followup_question'],
    image_gen: ['imagegen', 'generate_image', 'image_generation'],
};

for (const desc of TOOL_DESCRIPTORS) {
    CANONICAL_TO_DESCRIPTOR.set(desc.canonical, desc);
    ALIAS_TO_CANONICAL.set(desc.canonical.toLowerCase(), desc.canonical);
    for (const alias of EXTRA_ALIASES[desc.canonical] ?? []) {
        ALIAS_TO_CANONICAL.set(alias.toLowerCase(), desc.canonical);
    }
}

export const UNKNOWN_DESCRIPTOR: ToolDescriptor = {
    canonical: 'unknown',
    category: 'unknown',
    group: 'other',
    actionKey: `${K}.action.run`,
    objectFields: [],
    noObjectKey: `${K}.noObject.unknown`,
};

/** Normalise a raw tool name to a canonical id (best effort). */
export function normalizeToolName(raw: string): string {
    if (typeof raw !== 'string' || !raw) return 'unknown';
    const lower = raw.toLowerCase();
    if (ALIAS_TO_CANONICAL.has(lower)) return ALIAS_TO_CANONICAL.get(lower)!;
    // MCP tools are namespaced (mcp__server__tool or mcp_...).
    if (lower.startsWith('mcp__') || lower.startsWith('mcp_')) return 'mcp_call_tool';
    return raw;
}

/** Resolve a descriptor for any raw tool name (never throws). */
export function getToolDescriptor(rawName: string): ToolDescriptor {
    const canonical = normalizeToolName(rawName);
    return CANONICAL_TO_DESCRIPTOR.get(canonical) ?? { ...UNKNOWN_DESCRIPTOR, canonical: canonical || 'unknown' };
}
