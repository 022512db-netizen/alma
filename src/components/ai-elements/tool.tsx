'use client';

import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import i18n from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { stripToolOutputMarkers } from '@/lib/toolOutputMarkers';
import type { ToolUIPart } from 'ai';
import {
    CheckCircleIcon,
    ChevronDownIcon,
    ClockIcon,
    WrenchIcon,
    XCircleIcon,
    ShieldAlert,
    GlobeIcon,
    SearchIcon,
    TerminalSquareIcon,
    FileTextIcon,
    PencilIcon,
    FilePlusIcon,
    FolderSearchIcon,
    FileSearchIcon,
    BotIcon,
    ListTodoIcon,
    BookOpenIcon,
} from 'lucide-react';
import { SkillSparkIcon, ScriptRunIcon } from '@/components/icons/ToolIcons';
import { CodeBlock, CodeBlockCopyButton } from '@/components/ai-elements/code-block';
import { Response } from '@/components/ai-elements/response';
import { EditToolDiff } from '@/components/ai-elements/edit-tool-diff';
import { WebSearchSources } from '@/components/ai-elements/web-search-sources';
import { createContext, useContext, useEffect, useMemo, useState } from 'react';
import { ToolResultImage } from './tool-result-image';
import type { ComponentProps } from 'react';
import { usePtcLiveCalls } from '@/lib/ptcLiveCalls';
import { parseWebSearchOutput } from '@/lib/webSearchUtils';
import { useSettings } from '@/hooks/useSettings';

// Context to track if tool collapsible is open (for lazy rendering)
// eslint-disable-next-line react-refresh/only-export-components
export const ToolOpenContext = createContext<boolean>(false);

const isPlainObject = (value: unknown): value is Record<string, unknown> => Object.prototype.toString.call(value) === '[object Object]';

// ACP Diff content type (from https://agentclientprotocol.com/protocol/tool-calls#diffs)
interface ACPDiffContent {
    type: 'diff';
    path: string;
    oldText: string | null;
    newText: string;
}

const isACPDiffContent = (value: unknown): value is ACPDiffContent => {
    return isPlainObject(value) && value.type === 'diff' && typeof value.path === 'string' && typeof value.newText === 'string';
};

// Extract diff contents from output (can be a single diff or array of diffs)
const extractDiffContents = (output: unknown): ACPDiffContent[] => {
    if (Array.isArray(output)) {
        return output.filter(isACPDiffContent);
    }
    if (isACPDiffContent(output)) {
        return [output];
    }
    return [];
};

const formatPrimitive = (value: unknown): string => {
    if (typeof value === 'string') {
        return `"${value}"`;
    }

    if (typeof value === 'number' || typeof value === 'boolean' || typeof value === 'bigint') {
        return String(value);
    }

    if (value === null) {
        return 'null';
    }

    if (value === undefined) {
        return 'undefined';
    }

    if (value instanceof Date) {
        return value.toISOString();
    }

    try {
        return JSON.stringify(value);
    } catch {
        return String(value);
    }
};

const formatArguments = (input: unknown): string => {
    if (input === null || input === undefined) {
        return '()';
    }

    if (Array.isArray(input)) {
        if (input.length === 0) {
            return '()';
        }
        const entries = input.map((value, index) => `${index}=${formatPrimitive(value)}`);
        return `(${entries.join(', ')})`;
    }

    if (isPlainObject(input)) {
        const entries = Object.entries(input);
        if (entries.length === 0) {
            return '()';
        }
        return `(${entries.map(([key, value]) => `${key}=${formatPrimitive(value)}`).join(', ')})`;
    }

    return `(${formatPrimitive(input)})`;
};

export type ToolProps = ComponentProps<typeof Collapsible>;

export const Tool = ({ className, defaultOpen = false, onOpenChange, ...props }: ToolProps) => {
    const [isOpen, setIsOpen] = useState(defaultOpen);

    const handleOpenChange = (open: boolean) => {
        setIsOpen(open);
        onOpenChange?.(open);
    };

    return (
        <ToolOpenContext.Provider value={isOpen}>
            <Collapsible className={cn('not-prose w-full rounded-lg', className)} defaultOpen={defaultOpen} onOpenChange={handleOpenChange} {...props} />
        </ToolOpenContext.Provider>
    );
};

// Extended state type that includes permission-requested and permission-denied
export type ToolState = ToolUIPart['state'] | 'permission-requested' | 'permission-denied';

export type ToolHeaderProps = {
    type: string;
    state: ToolState;
    className?: string;
    durationLabel?: string;
    toolName?: string;
    input?: unknown;
};

const LoadingDots = () => (
    <span className="inline-flex items-center gap-0.5 ml-0.5">
        <span className="size-1 rounded-full bg-current animate-bounce [animation-delay:-0.3s]" />
        <span className="size-1 rounded-full bg-current animate-bounce [animation-delay:-0.15s]" />
        <span className="size-1 rounded-full bg-current animate-bounce" />
    </span>
);

const getStatusBadge = (status: ToolState) => {
    // Completed / responded states: minimal icon-only indicator
    if (status === 'output-available' || status === 'approval-responded') {
        return <CheckCircleIcon className="size-3.5 text-emerald-500/70 dark:text-emerald-400/60" />;
    }

    // Running / streaming states: subtle animated dot + text
    if (status === 'input-streaming' || status === 'input-available') {
        return (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground/70">
                <span className="size-1.5 rounded-full bg-amber-500/80 animate-pulse" />
                {status === 'input-streaming' ? 'Pending' : 'Running'}
            </span>
        );
    }

    // Error / denied states: subtle colored text
    if (status === 'output-error' || status === 'output-denied') {
        return (
            <span className="inline-flex items-center gap-1 text-xs text-red-500/80 dark:text-red-400/70">
                <XCircleIcon className="size-3.5" />
                {status === 'output-error' ? 'Error' : 'Denied'}
            </span>
        );
    }

    // Permission states
    if (status === 'permission-requested' || status === 'approval-requested') {
        return (
            <span className="inline-flex items-center gap-1.5 text-xs text-amber-700/80 dark:text-amber-300/70">
                <ShieldAlert className="size-3.5" />
                {status === 'permission-requested' ? 'Permission' : 'Approval'}
                <LoadingDots />
            </span>
        );
    }

    if (status === 'permission-denied') {
        return (
            <span className="inline-flex items-center gap-1 text-xs text-red-500/80 dark:text-red-400/70">
                <XCircleIcon className="size-3.5" />
                Rejected
            </span>
        );
    }

    return null;
};

// Helper to extract display info from WebFetch/WebSearch input
type WebToolDisplayInfo = {
    displayName: string;
    icon: typeof WrenchIcon;
} | null;

const getWebToolDisplayInfo = (toolName: string | undefined, input: unknown): WebToolDisplayInfo => {
    const unwrapped = isPlainObject(input) && 'args' in input && isPlainObject(input.args) ? input.args : input;
    if (!isPlainObject(unwrapped)) return null;

    if (toolName === 'WebFetch' && typeof unwrapped.prompt === 'string') {
        return { displayName: unwrapped.prompt, icon: GlobeIcon };
    }
    if (toolName === 'WebSearch' && typeof unwrapped.query === 'string') {
        return { displayName: unwrapped.query, icon: SearchIcon };
    }
    return null;
};

// Helper to extract Bash tool subtitle (description or command)
const getBashToolSubtitle = (toolName: string | undefined, input: unknown): string | null => {
    if (toolName !== 'Bash') return null;
    const unwrapped = isPlainObject(input) && 'args' in input && isPlainObject(input.args) ? input.args : input;
    if (!isPlainObject(unwrapped)) return null;

    // Prefer description, fallback to command
    if (typeof unwrapped.description === 'string' && unwrapped.description.trim()) {
        return unwrapped.description;
    }
    if (typeof unwrapped.command === 'string' && unwrapped.command.trim()) {
        return unwrapped.command;
    }
    return null;
};

// Map of tool names to their representative icons
type ToolIcon = React.ComponentType<React.SVGProps<SVGSVGElement>>;
const toolIconMap: Record<string, ToolIcon> = {
    // File operations
    Read: FileTextIcon,
    Edit: PencilIcon,
    Write: FilePlusIcon,
    // Search operations
    Grep: FileSearchIcon,
    Glob: FolderSearchIcon,
    // Web operations
    WebFetch: GlobeIcon,
    WebSearch: SearchIcon,
    // System operations
    Bash: TerminalSquareIcon,
    // Agent/Task operations
    Task: BotIcon,
    // Todo operations
    TodoWrite: ListTodoIcon,
    // Notebook operations
    NotebookEdit: BookOpenIcon,
    // Skill
    Skill: SkillSparkIcon,
    // Programmatic tool calling (PTC): runs a JS/TS script in the sandbox
    run_script: ScriptRunIcon,
};

// Helper to get the icon for a tool
const getToolIcon = (toolName: string | undefined): ToolIcon => {
    if (!toolName) return WrenchIcon;
    return toolIconMap[toolName] ?? WrenchIcon;
};

// Map raw tool ids to human-readable display names. Most tools already read
// well, but internal/snake_case names (e.g. `run_script`) confuse users.
const toolDisplayNameMap: Record<string, string> = {
    run_script: 'Run Code',
};

// Helper to get a readable display name for a tool, falling back to the raw type
const getToolDisplayName = (toolName: string | undefined, fallback: string): string => {
    if (toolName && toolDisplayNameMap[toolName]) return toolDisplayNameMap[toolName];
    return fallback;
};

// Helper to get a short parameter preview for any tool (for collapsed state)
const getToolParamsPreview = (toolName: string | undefined, input: unknown): string | null => {
    // Skip tools that already have custom display handling
    if (!toolName || toolName === 'Bash' || toolName === 'WebFetch' || toolName === 'WebSearch') return null;

    const unwrapped = isPlainObject(input) && 'args' in input && isPlainObject(input.args) ? input.args : input;
    if (!isPlainObject(unwrapped)) return null;

    // Tool-specific key parameter extraction
    const getKeyParam = (): string | null => {
        switch (toolName) {
            case 'Grep':
            case 'Glob':
                return typeof unwrapped.pattern === 'string' ? unwrapped.pattern : null;
            case 'Read':
            case 'Edit':
            case 'Write': {
                if (typeof unwrapped.file_path === 'string') {
                    // Extract filename from path
                    const parts = unwrapped.file_path.split('/');
                    return parts[parts.length - 1] || unwrapped.file_path;
                }
                return null;
            }
            case 'Task':
                return typeof unwrapped.description === 'string' ? unwrapped.description : null;
            case 'run_script':
                // Show the model-authored description, never the raw script source.
                // Returns null (header falls back to the tool name) while the
                // description is still streaming in or if the model omitted it.
                return typeof unwrapped.description === 'string' && unwrapped.description.trim() ? unwrapped.description : null;
            default: {
                // For other tools, try to find a meaningful first parameter
                const entries = Object.entries(unwrapped);
                if (entries.length === 0) return null;
                // Prefer common field names
                for (const key of ['pattern', 'query', 'path', 'file_path', 'url', 'name', 'description', 'prompt']) {
                    const val = unwrapped[key];
                    if (typeof val === 'string' && val.trim()) return val;
                }
                // Fallback to first string value
                const firstString = entries.find(([, v]) => typeof v === 'string' && (v as string).trim());
                return firstString ? (firstString[1] as string) : null;
            }
        }
    };

    const param = getKeyParam();
    if (!param) return null;

    // Truncate if too long (max ~40 chars to keep it concise)
    const maxLen = 40;
    if (param.length > maxLen) {
        return param.slice(0, maxLen) + '…';
    }
    return param;
};

export const ToolHeader = ({ className, type, state, durationLabel, toolName, input, ...props }: ToolHeaderProps) => {
    const webToolInfo = getWebToolDisplayInfo(toolName, input);
    const bashSubtitle = getBashToolSubtitle(toolName, input);
    const paramsPreview = getToolParamsPreview(toolName, input);
    const isBashTool = toolName === 'Bash';
    const hasCustomDisplay = webToolInfo !== null || isBashTool;
    // Use tool-specific icon from the icon map
    const IconComponent = getToolIcon(toolName);
    // For Bash tool, show subtitle as display name; for WebFetch/WebSearch, show their custom display
    const displayName = isBashTool ? bashSubtitle : (webToolInfo?.displayName ?? getToolDisplayName(toolName, type));
    const isRunning = state === 'input-streaming' || state === 'input-available';
    const showAnimation = hasCustomDisplay && isRunning;
    // Show params preview for tools that don't have custom display (not Bash/WebFetch/WebSearch)
    const showParamsPreview = paramsPreview && !hasCustomDisplay;

    // Determine if displayName should truncate (for tools with long custom display like WebFetch/WebSearch)
    const shouldTruncateDisplayName = hasCustomDisplay && !isBashTool;

    return (
        <CollapsibleTrigger
            className={cn(
                'group flex w-full items-center justify-between gap-4 rounded-lg -ml-2.5 px-2.5 py-2 transition-colors duration-150 hover:bg-muted/50',
                className
            )}
            {...props}
        >
            <div className="flex items-center gap-2 min-w-0 flex-1 overflow-hidden">
                <IconComponent className="size-4 shrink-0 text-muted-foreground" />
                <span
                    className={cn(
                        'text-sm text-left',
                        shouldTruncateDisplayName ? 'flex-1 min-w-0 overflow-hidden text-ellipsis whitespace-nowrap font-medium' : 'shrink-0',
                        isBashTool && 'font-mono text-muted-foreground',
                        !isBashTool && !shouldTruncateDisplayName && 'font-medium',
                        showAnimation && 'shimmer-text shimmer-text-active'
                    )}
                    title={displayName || undefined}
                >
                    {displayName}
                </span>
                {showParamsPreview && (
                    <span
                        className="flex-1 min-w-0 overflow-hidden text-ellipsis whitespace-nowrap text-left text-xs text-muted-foreground/70 font-mono"
                        title={paramsPreview}
                    >
                        {paramsPreview}
                    </span>
                )}
            </div>
            <div className="flex items-center gap-2 shrink-0">
                {getStatusBadge(state)}
                {durationLabel ? (
                    <div className="flex items-center gap-1 text-xs text-muted-foreground font-mono">
                        <ClockIcon className="size-3.5 shrink-0" />
                        <span className="whitespace-nowrap">{durationLabel}</span>
                    </div>
                ) : null}
            </div>
            <ChevronDownIcon className="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-data-[state=open]:rotate-180" />
        </CollapsibleTrigger>
    );
};

export type ToolContentProps = ComponentProps<typeof CollapsibleContent>;

export const ToolContent = ({ className, ...props }: ToolContentProps) => (
    <CollapsibleContent
        className={cn(
            'data-[state=closed]:fade-out-0 data-[state=closed]:slide-out-to-top-2 data-[state=open]:slide-in-from-top-2 text-popover-foreground outline-none data-[state=closed]:animate-out data-[state=open]:animate-in',
            className
        )}
        {...props}
    />
);

// Bash tool content - shows command and output only
export type BashToolContentProps = {
    input?: unknown;
    output?: unknown;
    errorText?: string;
    streamingOutput?: { stdout: string; stderr: string };
    isStreaming?: boolean;
    /** Segment rail context: one compact `$ command` + output block, no section headings. */
    bare?: boolean;
};

// Helper to extract Bash command from input
const getBashCommand = (input: unknown): string | null => {
    const unwrapped = isPlainObject(input) && 'args' in input && isPlainObject(input.args) ? input.args : input;
    if (!isPlainObject(unwrapped)) return null;
    if (typeof unwrapped.command === 'string') return unwrapped.command;
    return null;
};

// Helper to extract Bash output (stdout/stderr)
interface BashOutput {
    stdout: string;
    stderr: string;
    exitCode: number;
}

const getBashOutput = (output: unknown): BashOutput | null => {
    if (!isPlainObject(output)) return null;
    if (typeof output.stdout === 'string' || typeof output.stderr === 'string') {
        return {
            stdout: typeof output.stdout === 'string' ? output.stdout : '',
            stderr: typeof output.stderr === 'string' ? output.stderr : '',
            exitCode: typeof output.exitCode === 'number' ? output.exitCode : 0,
        };
    }
    return null;
};

// Helper to detect if output is JSON
const isJsonOutput = (text: string): boolean => {
    const trimmed = text.trim();
    if ((trimmed.startsWith('{') && trimmed.endsWith('}')) || (trimmed.startsWith('[') && trimmed.endsWith(']'))) {
        try {
            JSON.parse(trimmed);
            return true;
        } catch {
            return false;
        }
    }
    return false;
};

// Bash output display - shows stdout/stderr with line limit and syntax highlighting
const BashOutputDisplay = ({
    output,
    streamingOutput,
    isStreaming,
}: {
    output?: unknown;
    streamingOutput?: { stdout: string; stderr: string };
    isStreaming?: boolean;
}) => {
    const [isExpanded, setIsExpanded] = useState(false);
    const bashOutput = getBashOutput(output);
    const hasStreamingOutput = !!(streamingOutput?.stdout || streamingOutput?.stderr);

    // Use streaming output while running, then switch to final output
    const displayOutput =
        isStreaming && hasStreamingOutput
            ? [streamingOutput.stdout, streamingOutput.stderr].filter(Boolean).join('\n')
            : bashOutput
              ? [bashOutput.stdout, bashOutput.stderr].filter(Boolean).join('\n')
              : null;

    if (!displayOutput && !isStreaming) return null;

    const lines = displayOutput?.split('\n') || [];
    const totalLines = lines.length;
    const hasMoreLines = totalLines > STREAMING_LINE_LIMIT;
    const hiddenLines = totalLines - STREAMING_LINE_LIMIT;
    const displayedOutput = isExpanded ? displayOutput : lines.slice(0, STREAMING_LINE_LIMIT).join('\n');

    // Detect if output is JSON for syntax highlighting
    const isJson = displayOutput ? isJsonOutput(displayOutput) : false;

    return (
        <div className="space-y-2 p-4 pt-2">
            <div className="flex items-center gap-2">
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.output')}</h4>
                {isStreaming && hasStreamingOutput && (
                    <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                        <span className="size-1.5 rounded-full bg-amber-500 animate-pulse" />
                        Running
                    </span>
                )}
            </div>
            <div className="rounded-md border border-muted bg-muted/40 text-sm">
                <div className={isExpanded ? 'overflow-auto max-h-[60vh]' : 'overflow-hidden'}>
                    {displayedOutput && <CodeBlock code={displayedOutput} language={isJson ? 'json' : 'plaintext'} className="border-none bg-transparent" />}
                </div>
                {hasMoreLines && (
                    <div className="px-4 py-2 border-t border-border/60">
                        <button type="button" className="text-xs text-primary hover:underline" onClick={() => setIsExpanded(prev => !prev)}>
                            {isExpanded ? 'Collapse output' : `Show ${hiddenLines} more line${hiddenLines > 1 ? 's' : ''}...`}
                        </button>
                    </div>
                )}
            </div>
        </div>
    );
};

export const BashToolContent = ({ input, output: rawOutput, errorText, streamingOutput, isStreaming, bare }: BashToolContentProps) => {
    // The `[alma compacted …]` / `[TRUNCATED for storage …]` markers are for the model, not the reader.
    const output = useMemo(() => stripToolOutputMarkers(rawOutput), [rawOutput]);
    const command = getBashCommand(input);
    const bashOutput = getBashOutput(output);

    // Compact rail rendering: one quiet block — `$ command`, then the output
    // below a hairline. No COMMAND/OUTPUT headings, no nested boxes.
    if (bare) {
        const hasStreamingOutput = !!(streamingOutput?.stdout || streamingOutput?.stderr);
        const displayOutput =
            isStreaming && hasStreamingOutput
                ? [streamingOutput!.stdout, streamingOutput!.stderr].filter(Boolean).join('\n')
                : bashOutput
                  ? [bashOutput.stdout, bashOutput.stderr].filter(Boolean).join('\n')
                  : '';
        return (
            <ToolContent>
                <div className="my-1 overflow-hidden rounded-md border border-border/60 bg-muted/30 font-mono text-xs">
                    {command && <div className="px-3 py-2 whitespace-pre-wrap break-all text-foreground/90">$ {command}</div>}
                    {displayOutput && (
                        <div className="max-h-72 overflow-auto border-t border-border/50 px-3 py-2 whitespace-pre-wrap text-muted-foreground">
                            {displayOutput}
                        </div>
                    )}
                    {errorText && <div className="border-t border-border/50 px-3 py-2 whitespace-pre-wrap text-red-600 dark:text-red-400">{errorText}</div>}
                </div>
            </ToolContent>
        );
    }

    return (
        <ToolContent>
            {/* Command */}
            {command && (
                <div className="space-y-2 p-4 pb-2">
                    <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.command')}</h4>
                    <CodeBlock code={command} language="bash" className="border border-dashed border-border/60 bg-muted/40" />
                </div>
            )}
            {/* Output - use BashOutputDisplay for Bash-specific formatting */}
            {bashOutput || streamingOutput ? (
                <BashOutputDisplay output={output} streamingOutput={streamingOutput} isStreaming={isStreaming} />
            ) : (
                <ToolOutput output={output} errorText={errorText} />
            )}
        </ToolContent>
    );
};

export type ToolInputProps = ComponentProps<'div'> & {
    input?: ToolUIPart['input'] | unknown;
    output?: unknown;
    toolName?: string;
    /** Segment rail context: render the Edit/Write diff with no heading or file-path bar. */
    bareDiff?: boolean;
};

// Type guard for Edit tool input
interface EditToolInput {
    file_path: string;
    old_string: string;
    new_string: string;
    replace_all?: boolean;
}

const isEditToolInput = (input: unknown): input is EditToolInput => {
    return isPlainObject(input) && typeof input.file_path === 'string' && typeof input.old_string === 'string' && typeof input.new_string === 'string';
};

// Type for Edit tool output (to get start_line)
interface EditToolOutput {
    file_path: string;
    replacements: number;
    changed: boolean;
    preview?: string;
    start_line?: number;
}

const isEditToolOutput = (output: unknown): output is EditToolOutput => {
    return isPlainObject(output) && typeof output.file_path === 'string' && typeof output.replacements === 'number';
};

// Type guard for Write tool input
interface WriteToolInput {
    file_path: string;
    content: string;
    create_directories?: boolean;
}

const isWriteToolInput = (input: unknown): input is WriteToolInput => {
    return isPlainObject(input) && typeof input.file_path === 'string' && typeof input.content === 'string';
};

// ACP Provider may wrap tool input in {toolCallId, toolName, args} format
// This function extracts the actual args if wrapped
const unwrapACPInput = (input: unknown): unknown => {
    if (isPlainObject(input) && 'args' in input && isPlainObject(input.args)) {
        return input.args;
    }
    return input;
};

// --- Elegant arguments rendering -------------------------------------------

// Keys whose string values should be treated as source code (syntax-highlighted block)
const CODE_LIKE_KEY = /^(code|script|source|content|sql|query|patch|diff|body|html|css|svg|markdown|md|template|prompt)$/i;

// Infer a syntax-highlighting language for a code-like field
const inferArgLanguage = (key: string, langHint: string | undefined): string => {
    const k = key.toLowerCase();
    if (k === 'code' || k === 'script' || k === 'source') return langHint || 'typescript';
    if (k === 'sql' || k === 'query') return 'sql';
    if (k === 'patch' || k === 'diff') return 'diff';
    if (k === 'html') return 'html';
    if (k === 'css') return 'css';
    if (k === 'svg') return 'xml';
    if (k === 'markdown' || k === 'md') return 'markdown';
    return langHint || 'plaintext';
};

// Decide whether a value should render as a full code/JSON block vs. an inline scalar
const isWebSearchToolName = (toolName: string | undefined): boolean => {
    const normalizedToolName = toolName?.replace(/[-_]/g, '').toLowerCase();
    return normalizedToolName === 'websearch';
};

const isWebSearchQuery = (toolName: string | undefined, key: string): boolean => {
    return isWebSearchToolName(toolName) && key.toLowerCase() === 'query';
};

const isBlockValue = (toolName: string | undefined, key: string, value: unknown): boolean => {
    if (Array.isArray(value) || isPlainObject(value)) return true;
    if (typeof value === 'string') {
        // A search query is prose, not SQL. Running it through Shiki on every
        // expansion adds a language load and a large HTML parse for no benefit.
        if (isWebSearchQuery(toolName, key)) return false;
        return CODE_LIKE_KEY.test(key) || value.includes('\n') || value.length > 120;
    }
    return false;
};

const formatScalar = (value: unknown): string => {
    if (typeof value === 'string') return value;
    return formatPrimitive(value);
};

const ToolArgumentsView = ({ input, toolName }: { input: Record<string, unknown>; toolName?: string }) => {
    const entries = Object.entries(input);
    if (entries.length === 0) {
        return <span className="text-sm text-muted-foreground italic">{i18n.t('toolBlock.noArguments')}</span>;
    }

    const langHint = typeof input.language === 'string' ? (input.language as string) : undefined;
    const scalars = entries.filter(([key, value]) => !isBlockValue(toolName, key, value));
    const blocks = entries.filter(([key, value]) => isBlockValue(toolName, key, value));

    return (
        <div className="space-y-3">
            {scalars.length > 0 && (
                <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1.5">
                    {scalars.map(([key, value]) => (
                        <div key={key} className="contents">
                            <dt className="font-mono text-xs text-muted-foreground/70 pt-0.5">{key}</dt>
                            <dd className="font-mono text-xs text-foreground break-words min-w-0">{formatScalar(value)}</dd>
                        </div>
                    ))}
                </dl>
            )}
            {blocks.map(([key, value]) => {
                const isStructured = Array.isArray(value) || isPlainObject(value);
                const code = isStructured ? JSON.stringify(value, null, 2) : String(value);
                const language = isStructured ? 'json' : inferArgLanguage(key, langHint);
                return (
                    <div key={key} className="space-y-1.5">
                        <span className="font-mono text-xs text-muted-foreground/70">{key}</span>
                        <CodeBlock code={code} language={language} className="border border-dashed border-border/60 bg-muted/40">
                            <CodeBlockCopyButton className="size-7 text-muted-foreground hover:text-foreground" />
                        </CodeBlock>
                    </div>
                );
            })}
        </div>
    );
};

export const ToolInput = ({ className, input: rawInput, output, toolName, bareDiff, ...props }: ToolInputProps) => {
    const isToolOpen = useContext(ToolOpenContext);
    const [hasBeenOpened, setHasBeenOpened] = useState(isToolOpen);
    const { settings } = useSettings();
    // Full diff rendering can jank on low-end hardware — a settings toggle swaps it
    // for a lightweight summary (issue alma-releases#35).
    const showEditDiffPreview = settings?.ui?.showEditDiffPreview ?? true;

    // Unwrap ACP input format if needed
    const input = useMemo(() => unwrapACPInput(rawInput), [rawInput]);

    // Track if the tool has been opened at least once (for lazy rendering)
    useEffect(() => {
        if (isToolOpen && !hasBeenOpened) {
            setHasBeenOpened(true);
        }
    }, [isToolOpen, hasBeenOpened]);

    // Check if this is an Edit or Write tool
    const isEditTool = toolName === 'Edit' && isEditToolInput(input);
    const isWriteTool = toolName === 'Write' && isWriteToolInput(input);
    const isDiffTool = isEditTool || isWriteTool;

    // Plain-object inputs get the structured key/value view; everything else
    // falls back to the compact one-line representation.
    const isObjectInput = isPlainObject(input);

    // Only format the fallback string when opened (for non-diff, non-object tools)
    const formatted = useMemo(() => {
        if (!hasBeenOpened || isDiffTool || isObjectInput) return '';
        return formatArguments(input);
    }, [hasBeenOpened, input, isDiffTool, isObjectInput]);

    // Lazy rendering placeholder
    if (!hasBeenOpened) {
        return (
            <div className={cn('space-y-2 overflow-hidden p-4', className)} {...props}>
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.arguments')}</h4>
                <div className="rounded-md border border-dashed border-border/60 bg-muted/40 p-4 text-sm text-muted-foreground">
                    <span className="italic">{i18n.t('toolBlock.expandArguments')}</span>
                </div>
            </div>
        );
    }

    // Diff preview disabled → lightweight summary instead of the full virtualized diff
    if (isDiffTool && !showEditDiffPreview) {
        const filePath = isEditTool ? (input as EditToolInput).file_path : (input as WriteToolInput).file_path;
        const newText = isEditTool ? (input as EditToolInput).new_string : (input as WriteToolInput).content;
        const oldText = isEditTool ? (input as EditToolInput).old_string : '';
        const addedLines = newText ? newText.split('\n').length : 0;
        const removedLines = oldText ? oldText.split('\n').length : 0;
        return (
            <div className={cn('space-y-2 overflow-hidden p-4', className)} {...props}>
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{isEditTool ? 'Changes' : 'Content'}</h4>
                <div className="rounded-md border border-border/60 bg-muted/40 p-3 text-sm text-muted-foreground">
                    <div className="truncate text-left font-mono text-xs">{filePath}</div>
                    <div className="mt-1 text-xs">
                        <span className="text-emerald-600 dark:text-emerald-400">+{addedLines}</span>
                        {removedLines > 0 && <span className="ml-1 text-red-600 dark:text-red-400">−{removedLines}</span>}
                        <span className="ml-1">lines — diff preview disabled in Settings</span>
                    </div>
                </div>
            </div>
        );
    }

    // Render Edit tool with diff view. bareDiff (segment rail context): the
    // terse row already names the file — just the diff, no heading, no path bar.
    if (isEditTool) {
        const editInput = input as EditToolInput;
        const startLine = isEditToolOutput(output) ? output.start_line : undefined;
        return (
            <div className={cn('space-y-2 overflow-hidden', bareDiff ? 'py-1' : 'p-4', className)} {...props}>
                {!bareDiff && <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.changes')}</h4>}
                <EditToolDiff
                    oldString={editInput.old_string}
                    newString={editInput.new_string}
                    filePath={bareDiff ? undefined : editInput.file_path}
                    startLine={startLine}
                />
            </div>
        );
    }

    // Render Write tool with diff view (new file, so old_string is empty)
    if (isWriteTool) {
        const writeInput = input as WriteToolInput;
        return (
            <div className={cn('space-y-2 overflow-hidden', bareDiff ? 'py-1' : 'p-4', className)} {...props}>
                {!bareDiff && <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.content')}</h4>}
                <EditToolDiff oldString="" newString={writeInput.content} filePath={bareDiff ? undefined : writeInput.file_path} />
            </div>
        );
    }

    return (
        <div className={cn('space-y-2 overflow-hidden p-4', className)} {...props}>
            <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.arguments')}</h4>
            {isObjectInput ? (
                <ToolArgumentsView input={input as Record<string, unknown>} toolName={toolName} />
            ) : (
                <div className="rounded-md border border-dashed border-border/60 bg-muted/40 p-4 text-sm">
                    <code className="block whitespace-pre-wrap font-mono text-sm text-foreground">{formatted}</code>
                </div>
            )}
        </div>
    );
};

// Streaming output display with line limit
const STREAMING_LINE_LIMIT = 10;

interface StreamingOutputDisplayProps extends ComponentProps<'div'> {
    streamingOutput: { stdout: string; stderr: string };
}

const StreamingOutputDisplay = ({ className, streamingOutput, ...props }: StreamingOutputDisplayProps) => {
    const [isExpanded, setIsExpanded] = useState(false);

    const combinedOutput = [streamingOutput.stdout, streamingOutput.stderr].filter(Boolean).join('\n');
    const lines = combinedOutput.split('\n');
    const totalLines = lines.length;
    const hasMoreLines = totalLines > STREAMING_LINE_LIMIT;
    const hiddenLines = totalLines - STREAMING_LINE_LIMIT;

    const displayedOutput = isExpanded ? combinedOutput : lines.slice(0, STREAMING_LINE_LIMIT).join('\n');

    return (
        <div className={cn('space-y-2 p-4', className)} {...props}>
            <div className="flex items-center gap-2">
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.output')}</h4>
                <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                    <span className="size-1.5 rounded-full bg-amber-500 animate-pulse" />
                    Running
                </span>
            </div>
            <div className="rounded-md border border-muted bg-muted/40 px-4 py-3 text-sm">
                <div className={isExpanded ? 'overflow-auto max-h-[60vh]' : 'overflow-hidden'}>
                    <pre className="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-foreground">{displayedOutput}</pre>
                </div>
                {hasMoreLines && (
                    <div className="mt-2 pt-2 border-t border-border/60">
                        <button type="button" className="text-xs text-primary hover:underline" onClick={() => setIsExpanded(prev => !prev)}>
                            {isExpanded ? 'Collapse output' : `Show ${hiddenLines} more line${hiddenLines > 1 ? 's' : ''}...`}
                        </button>
                    </div>
                )}
            </div>
        </div>
    );
};

export type ToolOutputProps = ComponentProps<'div'> & {
    output?: unknown;
    errorText?: ToolUIPart['errorText'];
    defaultCollapsed?: boolean;
    streamingOutput?: { stdout: string; stderr: string };
    isStreaming?: boolean;
    toolName?: string;
    /** The caller renders the image(s) itself (e.g. inline under the card), so the Result section should skip them. */
    suppressImages?: boolean;
};

export interface ToolImagePayload {
    /** Exactly one of `base64` (inline payload) or `url` (already persisted to gallery_cache) is set. */
    images: Array<{ base64?: string; url?: string; mime: string }>;
    caption?: string;
}

// Detect image output so callers can render thumbnails instead of dumping the
// base64 string as JSON. Three shapes:
//   (1) Alma's built-in Read / Screenshot: flat { image_base64, mime_type }
//   (2) MCP spec: { content: [{type:'text',text}, {type:'image',data,mimeType}, ...] }
//       — computer-use MCP server, Playwright MCP, etc.
//   (3) Hosted provider tools (OpenAI Responses image_generation): the base64 is
//       swapped for a gallery_cache URL before the message is stored, so the
//       result arrives as { image_url, mime_type } — see hostedProviderTools.ts.
// eslint-disable-next-line react-refresh/only-export-components
export const extractToolImagePayload = (output: unknown): ToolImagePayload | null => {
    if (!isPlainObject(output)) return null;

    // Flat shape (built-in tools).
    const flatB64 = (output.image_base64 ?? output.thumbBase64) as unknown;
    const flatUrl = (output.image_url ?? output.imageUrl) as unknown;
    const flatMime = (output.mime_type as unknown) ?? (output.mediaType as unknown) ?? (output.mimeType as unknown) ?? 'image/jpeg';
    if (typeof flatB64 === 'string' && flatB64.length >= 16 && typeof flatMime === 'string') {
        const caption = typeof output.content === 'string' ? output.content : undefined;
        return { images: [{ base64: flatB64, mime: flatMime }], caption };
    }
    if (typeof flatUrl === 'string' && flatUrl.length > 0 && typeof flatMime === 'string') {
        // Hosted image tools caption with `revised_prompt` (the prompt the
        // provider actually rendered), everything else with `content`.
        const caption = typeof output.content === 'string' ? output.content : typeof output.revised_prompt === 'string' ? output.revised_prompt : undefined;
        return { images: [{ url: flatUrl, mime: flatMime }], caption };
    }

    // MCP content-array shape.
    if (Array.isArray(output.content)) {
        const images: Array<{ base64: string; mime: string }> = [];
        const texts: string[] = [];
        for (const part of output.content as unknown[]) {
            if (!isPlainObject(part)) continue;
            if (part.type === 'image' && typeof part.data === 'string' && part.data.length >= 16) {
                const mime = typeof part.mimeType === 'string' ? part.mimeType : 'image/jpeg';
                images.push({ base64: part.data, mime });
            } else if (part.type === 'text' && typeof part.text === 'string') {
                texts.push(part.text);
            }
        }
        if (images.length > 0) {
            return { images, caption: texts.join('\n\n') || undefined };
        }
    }

    return null;
};

// Skill tool returns a markdown string (skill heading + directory + instructions).
const isSkillMarkdownOutput = (toolName: string | undefined, output: unknown): output is string =>
    toolName === 'Skill' && typeof output === 'string' && output.trim().length > 0;

// A single tool call made INSIDE a run_script sandbox. Shared by the persisted
// result (toolCalls) and live `ptc_inner_call` streaming events.
export interface PtcInnerCall {
    id?: string;
    name: string;
    ok?: boolean;
    status?: 'running' | 'completed' | 'error';
    durationMs?: number;
    error?: string;
    /** Serialized, truncated preview of the call args (UI only). */
    args?: string;
    /** Serialized, truncated preview of the call result (UI only — never sent to the model). */
    resultPreview?: string;
    resultTokens?: number;
}

const innerCallState = (c: PtcInnerCall): 'running' | 'completed' | 'error' =>
    c.status ?? (c.ok === true ? 'completed' : c.ok === false ? 'error' : 'completed');

const fmtDur = (ms?: number) => (typeof ms !== 'number' ? '' : ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(1)}s`);

// One inner-call row, expandable to reveal args + result preview.
const PtcCallRow = ({ call }: { call: PtcInnerCall }) => {
    const [open, setOpen] = useState(false);
    const state = innerCallState(call);
    const hasDetail = !!(call.args || call.resultPreview || call.error);
    const argsIsJson = call.args ? isJsonOutput(call.args) : false;
    const resIsJson = call.resultPreview ? isJsonOutput(call.resultPreview) : false;
    return (
        <li className="text-xs">
            <button
                type="button"
                disabled={!hasDetail}
                onClick={() => setOpen(v => !v)}
                className={cn('flex w-full items-center gap-2 px-3 py-1.5 text-left', hasDetail && 'hover:bg-muted/50')}
            >
                {state === 'running' ? (
                    <span className="size-2 shrink-0 rounded-full bg-amber-500/80 animate-pulse" />
                ) : state === 'error' ? (
                    <XCircleIcon className="size-3 shrink-0 text-red-600 dark:text-red-400" />
                ) : (
                    <CheckCircleIcon className="size-3 shrink-0 text-emerald-600 dark:text-emerald-400" />
                )}
                <span className="font-mono text-foreground/90">{call.name}</span>
                {call.durationMs !== undefined && <span className="text-muted-foreground/70 tabular-nums">{fmtDur(call.durationMs)}</span>}
                {typeof call.resultTokens === 'number' && call.resultTokens > 0 && (
                    <span className="text-muted-foreground/50 tabular-nums">{call.resultTokens.toLocaleString()} tok</span>
                )}
                {call.error && !open && (
                    <span className="flex-1 truncate text-red-600/90 dark:text-red-400/90" title={call.error}>
                        {call.error}
                    </span>
                )}
                {hasDetail && (
                    <ChevronDownIcon className={cn('ml-auto size-3 shrink-0 text-muted-foreground/60 transition-transform', !open && '-rotate-90')} />
                )}
            </button>
            {open && hasDetail && (
                <div className="space-y-1.5 px-3 pb-2">
                    {call.args && (
                        <div>
                            <div className="mb-0.5 text-[10px] uppercase tracking-wide text-muted-foreground/60">args</div>
                            <div className="rounded border border-muted bg-muted/40 overflow-hidden">
                                <div className="max-h-48 overflow-auto">
                                    <CodeBlock
                                        code={call.args}
                                        language={argsIsJson ? 'json' : 'plaintext'}
                                        className="border-none bg-transparent text-[11px]"
                                    />
                                </div>
                            </div>
                        </div>
                    )}
                    {call.resultPreview && (
                        <div>
                            <div className="mb-0.5 text-[10px] uppercase tracking-wide text-muted-foreground/60">result</div>
                            <div className="rounded border border-muted bg-muted/40 overflow-hidden">
                                <div className="max-h-48 overflow-auto">
                                    <CodeBlock
                                        code={call.resultPreview}
                                        language={resIsJson ? 'json' : 'plaintext'}
                                        className="border-none bg-transparent text-[11px]"
                                    />
                                </div>
                            </div>
                        </div>
                    )}
                    {call.error && (
                        <pre className="whitespace-pre-wrap break-words rounded border border-destructive/40 bg-destructive/10 px-2 py-1.5 font-mono text-[11px] text-destructive">
                            {call.error}
                        </pre>
                    )}
                </div>
            )}
        </li>
    );
};

const PtcInnerCallList = ({ calls }: { calls: PtcInnerCall[] }) => (
    <ul className="rounded-md border border-muted bg-muted/30 divide-y divide-muted/60">
        {calls.map((c, i) => (
            <PtcCallRow key={c.id ?? i} call={c} />
        ))}
    </ul>
);

// Live inner-call list for a run_script tool part that is still running. Reads the
// streaming store keyed by the part's toolCallId. Renders nothing until the first
// `ptc_inner_call` event arrives. Once the run completes, ScriptResultView shows
// the persisted calls instead.
export const PtcLiveCalls = ({ toolCallId }: { toolCallId?: string }) => {
    const calls = usePtcLiveCalls(toolCallId);
    if (!calls.length) return null;
    return (
        <div className="px-4 pt-2">
            <div className="mb-1 text-[11px] font-medium uppercase tracking-wide text-muted-foreground/60">
                {calls.length} tool call{calls.length > 1 ? 's' : ''}
            </div>
            <PtcInnerCallList calls={calls} />
        </div>
    );
};

// run_script (PTC) returns a structured result object.
interface ScriptResult {
    success?: boolean;
    stdout?: string;
    stderr?: string;
    exitCode?: number;
    error?: string;
    toolCalls?: PtcInnerCall[];
    savedTokens?: number;
}
const isScriptResultOutput = (toolName: string | undefined, output: unknown): output is ScriptResult =>
    toolName === 'run_script' && isPlainObject(output) && ('stdout' in output || 'exitCode' in output || 'toolCalls' in output);

// Fenced blocks inside a tool/subagent card take the card's own radius: the
// chat-level rounded-xl next to a rounded-md card reads as two different
// component families (user report).
export const CARD_CODE_BLOCK_CLASS = '[&_[data-streamdown=code-block]]:rounded-md';
// Markdown results render flat under their heading; any fenced block inside
// matches the surrounding tool-output boxes (rounded-md, no outer margin).
export const RESULT_MARKDOWN_CLASS = `text-sm [&_[data-streamdown=code-block]]:my-0 ${CARD_CODE_BLOCK_CLASS}`;

// Markdown result (Skill) — rendered via the shared Response renderer.
const SkillResultView = ({ className, markdown, ...props }: ComponentProps<'div'> & { markdown: string }) => (
    <div className={cn('space-y-2 p-4', className)} {...props}>
        <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.result')}</h4>
        <div className="max-h-[60vh] overflow-auto">
            <Response className={RESULT_MARKDOWN_CLASS}>{markdown}</Response>
        </div>
    </div>
);

// Structured result (run_script / PTC) — stdout as code, plus a status summary.
const ScriptResultView = ({ className, result, ...props }: ComponentProps<'div'> & { result: ScriptResult }) => {
    const stdout = typeof result.stdout === 'string' ? result.stdout.trimEnd() : '';
    const stderr = typeof result.stderr === 'string' ? result.stderr.trimEnd() : '';
    const error = typeof result.error === 'string' ? result.error.trim() : '';
    const isJson = stdout ? isJsonOutput(stdout) : false;
    const ok = result.success !== false && (result.exitCode === undefined || result.exitCode === 0) && !error;
    const calls = Array.isArray(result.toolCalls) ? result.toolCalls : [];
    // Inner tool calls run inside the sandbox (their results stay out of the model's
    // context). Surface them so the run isn't an opaque box — expandable list of
    // each tool invoked, with its args + result preview.
    const [showCalls, setShowCalls] = useState(false);

    return (
        <div className={cn('space-y-2 p-4', className)} {...props}>
            <div className="flex flex-wrap items-center gap-2">
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.result')}</h4>
                <span
                    className={cn(
                        'inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium',
                        ok ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400' : 'bg-red-500/10 text-red-600 dark:text-red-400'
                    )}
                >
                    {ok ? <CheckCircleIcon className="size-3" /> : <XCircleIcon className="size-3" />}
                    {ok ? 'Success' : `Exit ${result.exitCode ?? 1}`}
                </span>
                {calls.length > 0 && (
                    <button
                        type="button"
                        onClick={() => setShowCalls(v => !v)}
                        className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground transition-colors"
                        aria-expanded={showCalls}
                    >
                        <ChevronDownIcon className={cn('size-3 transition-transform', !showCalls && '-rotate-90')} />
                        {calls.length} tool call{calls.length > 1 ? 's' : ''}
                    </button>
                )}
                {typeof result.savedTokens === 'number' && result.savedTokens > 0 && (
                    <span className="text-[11px] text-muted-foreground/70">~{result.savedTokens.toLocaleString()} tokens saved</span>
                )}
            </div>
            {showCalls && calls.length > 0 && <PtcInnerCallList calls={calls} />}
            {stdout ? (
                <div className="rounded-md border border-muted bg-muted/40 text-sm overflow-hidden">
                    <div className="max-h-[60vh] overflow-auto">
                        <CodeBlock code={stdout} language={isJson ? 'json' : 'plaintext'} className="border-none bg-transparent" />
                    </div>
                </div>
            ) : (
                !error && !stderr && <p className="text-xs text-muted-foreground italic">{i18n.t('toolBlock.noOutput')}</p>
            )}
            {(stderr || error) && (
                <div className="rounded-md border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm text-destructive">
                    <pre className="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed">{error || stderr}</pre>
                </div>
            )}
        </div>
    );
};

// Thresholds for output size handling
const LARGE_OUTPUT_CHAR_THRESHOLD = 8_000; // Use simple pre instead of CodeBlock
const VERY_LARGE_OUTPUT_THRESHOLD = 50_000; // Show minimal preview, require explicit expand
const PREVIEW_LENGTH = 2_000;

const formatBytes = (size: number) => {
    if (!Number.isFinite(size)) return '0 B';
    if (size < 1024) return `${size} B`;
    const kb = size / 1024;
    if (kb < 1024) return `${kb.toFixed(kb >= 100 ? 0 : 1)} KB`;
    const mb = kb / 1024;
    return `${mb.toFixed(mb >= 100 ? 0 : 1)} MB`;
};

export const ToolOutput = ({
    className,
    output: rawOutput,
    errorText,
    defaultCollapsed = false,
    streamingOutput,
    isStreaming = false,
    toolName,
    suppressImages = false,
    ...props
}: ToolOutputProps) => {
    // The `[alma compacted …]` / `[TRUNCATED for storage …]` markers are for the model, not the reader.
    const output = useMemo(() => stripToolOutputMarkers(rawOutput), [rawOutput]);
    const isToolOpen = useContext(ToolOpenContext);
    const hasOutput = output !== undefined && output !== null;
    const hasStreamingOutput = !!(streamingOutput?.stdout || streamingOutput?.stderr);
    const [showFullOutput, setShowFullOutput] = useState(false);
    const [hasBeenOpened, setHasBeenOpened] = useState(isToolOpen);
    const [isCollapsed, setIsCollapsed] = useState(defaultCollapsed);

    // Track if the tool has been opened at least once (for lazy rendering)
    useEffect(() => {
        if (isToolOpen && !hasBeenOpened) {
            setHasBeenOpened(true);
        }
    }, [isToolOpen, hasBeenOpened]);

    // Check for ACP diff content in output
    const diffContents = useMemo(() => extractDiffContents(output), [output]);
    const hasDiffContent = diffContents.length > 0;

    // Web search results have a compact purpose-built renderer. Avoid
    // serializing the full result payload and sending it through syntax
    // highlighting just because the user expanded the tool card.
    const webSearchResult = useMemo(() => (isWebSearchToolName(toolName) ? parseWebSearchOutput(output) : null), [output, toolName]);

    // Detect image output so we can render thumbnails instead of dumping the
    // base64 string as JSON (see extractToolImagePayload for the shapes).
    const imagePayload = useMemo(() => extractToolImagePayload(output), [output]);

    // Only compute formatted output when tool has been opened (lazy)
    const formattedOutput = useMemo(() => {
        if (!hasOutput || !hasBeenOpened || webSearchResult) return '';
        // For very large outputs, delay full formatting until explicitly requested
        if (typeof output === 'string') {
            return output;
        }
        try {
            return JSON.stringify(output, null, 2);
        } catch {
            return String(output);
        }
    }, [hasBeenOpened, hasOutput, output, webSearchResult]);

    const outputLength = formattedOutput.length;
    const isLargeOutput = outputLength > LARGE_OUTPUT_CHAR_THRESHOLD;
    const isVeryLargeOutput = outputLength > VERY_LARGE_OUTPUT_THRESHOLD;

    // Reset showFullOutput when output changes
    useEffect(() => {
        setShowFullOutput(false);
    }, [formattedOutput]);

    const outputSizeBytes = useMemo(() => {
        try {
            return new Blob([formattedOutput]).size;
        } catch {
            return outputLength;
        }
    }, [formattedOutput, outputLength]);

    if (!(hasOutput || errorText || hasStreamingOutput)) {
        return null;
    }

    // Show streaming output while command is running
    if (isStreaming && hasStreamingOutput && !hasOutput) {
        return <StreamingOutputDisplay className={className} streamingOutput={streamingOutput} {...props} />;
    }

    if (webSearchResult && !errorText) {
        return (
            <div className={cn('space-y-2 p-4', className)} {...props}>
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.result')}</h4>
                <div className="space-y-2 rounded-md border border-muted bg-muted/40 px-4 py-3 text-sm">
                    <p className="break-words text-sm text-foreground">{webSearchResult.query}</p>
                    <WebSearchSources results={webSearchResult.results} />
                </div>
            </div>
        );
    }

    // Lazy rendering: don't render content until tool has been opened at least once
    if (!hasBeenOpened && !errorText) {
        return (
            <div className={cn('space-y-2 p-4', className)} {...props}>
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.result')}</h4>
                <div className="rounded-md border border-muted bg-muted/40 px-4 py-3 text-sm text-muted-foreground">
                    <span className="italic">Expand to view output ({formatBytes(outputSizeBytes)})</span>
                </div>
            </div>
        );
    }

    // Render ACP diff content if present
    if (hasDiffContent && hasBeenOpened) {
        return (
            <div className={cn('space-y-2 overflow-hidden p-4', className)} {...props}>
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.fileChanges')}</h4>
                {diffContents.map((diff, index) => (
                    <div key={`${diff.path}-${index}`} className="space-y-1">
                        <div className="truncate font-mono text-xs text-muted-foreground">{diff.path}</div>
                        <EditToolDiff oldString={diff.oldText || ''} newString={diff.newText} filePath={diff.path} />
                    </div>
                ))}
            </div>
        );
    }

    // Image output whose image is already rendered by the caller (inline under
    // the card): keep the Result section to the text caption only.
    if (imagePayload && suppressImages && !errorText) {
        if (!imagePayload.caption) return null;
        return (
            <div className={cn('space-y-2 p-4', className)} {...props}>
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.result')}</h4>
                <p className="whitespace-pre-wrap rounded-md border border-muted bg-muted/40 px-4 py-3 text-xs text-muted-foreground">{imagePayload.caption}</p>
            </div>
        );
    }

    // Image output (Read on an image file, Screenshot, MCP image content, etc.)
    // — render the image(s) inline instead of showing the raw JSON + base64.
    if (imagePayload && hasBeenOpened && !errorText) {
        return (
            <div className={cn('space-y-2 p-4', className)} {...props}>
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.result')}</h4>
                <div className="space-y-2 rounded-md border border-muted bg-muted/40 p-3">
                    {imagePayload.images.map((img, idx) => (
                        <ToolResultImage
                            key={idx}
                            base64={img.base64}
                            url={img.url}
                            mime={img.mime}
                            alt={imagePayload.caption || 'Image result'}
                            className="max-h-[60vh] w-full rounded border border-border/60 object-contain"
                        />
                    ))}
                    {imagePayload.caption && <p className="whitespace-pre-wrap text-xs text-muted-foreground">{imagePayload.caption}</p>}
                </div>
            </div>
        );
    }

    // Skill tool: render its markdown instructions/result as formatted markdown.
    if (isSkillMarkdownOutput(toolName, output) && hasBeenOpened && !errorText) {
        return <SkillResultView className={className} markdown={output} {...props} />;
    }

    // run_script (PTC): render stdout as code with a status summary instead of raw JSON.
    if (isScriptResultOutput(toolName, output) && hasBeenOpened && !errorText) {
        return <ScriptResultView className={className} result={output} {...props} />;
    }

    // Collapsed state - show a compact clickable header
    if (isCollapsed && !errorText) {
        return (
            <div className={cn('space-y-2 p-4', className)} {...props}>
                <button
                    type="button"
                    className="flex items-center gap-2 text-xs text-muted-foreground hover:text-foreground transition-colors"
                    onClick={() => setIsCollapsed(false)}
                >
                    <ChevronDownIcon className="size-3.5 -rotate-90" />
                    <span className="font-medium uppercase tracking-wide">{i18n.t('toolBlock.result')}</span>
                    <span className="text-muted-foreground/60">({formatBytes(outputSizeBytes)})</span>
                </button>
            </div>
        );
    }

    // For very large outputs, show minimal info until explicitly expanded
    if (isVeryLargeOutput && !showFullOutput) {
        const preview = formattedOutput.slice(0, PREVIEW_LENGTH);
        return (
            <div className={cn('space-y-2 p-4', className)} {...props}>
                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{i18n.t('toolBlock.result')}</h4>
                <div className="rounded-md border border-muted bg-muted/40 px-4 py-3 text-sm">
                    <div className="space-y-2">
                        <div className="relative rounded border border-border/60 bg-background/60 p-3 max-h-32 overflow-hidden">
                            <pre className="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-foreground">{preview}</pre>
                            <div className="pointer-events-none absolute inset-x-0 bottom-0 h-8 bg-gradient-to-t from-background to-transparent" />
                        </div>
                        <div className="flex items-center justify-between text-xs text-muted-foreground">
                            <span className="text-amber-600 dark:text-amber-400">⚠ Large output: {formatBytes(outputSizeBytes)}</span>
                            <button className="font-medium text-primary hover:underline" type="button" onClick={() => setShowFullOutput(true)}>
                                Show full output (may be slow)
                            </button>
                        </div>
                    </div>
                </div>
            </div>
        );
    }

    // Determine what to display
    const previewText = isLargeOutput && !showFullOutput ? formattedOutput.slice(0, PREVIEW_LENGTH) : formattedOutput;
    const displayText = showFullOutput ? formattedOutput : previewText;
    const isTruncated = isLargeOutput && !showFullOutput;

    return (
        <div className={cn('space-y-2 p-4', className)} {...props}>
            <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{errorText ? 'Error' : 'Result'}</h4>
            <div
                className={cn(
                    'rounded-md border px-4 py-3 text-sm [&_table]:w-full',
                    errorText ? 'border-destructive/40 bg-destructive/10 text-destructive' : 'border-muted bg-muted/40 text-foreground'
                )}
            >
                {errorText ? (
                    <p className="break-all">{errorText}</p>
                ) : isLargeOutput ? (
                    <div className="space-y-2">
                        <div
                            className={cn(
                                'relative rounded border border-border/60 bg-background/60 p-3',
                                showFullOutput ? 'max-h-[60vh] overflow-auto' : 'max-h-48 overflow-hidden'
                            )}
                        >
                            <pre className="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed">{displayText}</pre>
                            {isTruncated && (
                                <div className="pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-gradient-to-t from-background to-transparent" />
                            )}
                        </div>
                        <div className="flex items-center justify-between text-xs text-muted-foreground">
                            <span>{formatBytes(outputSizeBytes)} total</span>
                            <button className="font-medium text-primary hover:underline" type="button" onClick={() => setShowFullOutput(prev => !prev)}>
                                {showFullOutput ? 'Collapse output' : 'Show full output'}
                            </button>
                        </div>
                    </div>
                ) : (
                    // For small outputs, use CodeBlock with syntax highlighting
                    <CodeBlock code={formattedOutput} language="json" className="border-none bg-transparent p-0" />
                )}
            </div>
        </div>
    );
};
