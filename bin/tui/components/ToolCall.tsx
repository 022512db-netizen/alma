/**
 * ToolCall — Premium tool invocation display
 *
 * Design philosophy:
 * - Compact mode: a single elegant line with status icon, tool name in accent,
 *   args in subdued text, and a right-aligned result summary
 * - Card mode: open-ended card with no right border — modern, airy feel
 *   with integrated tool name in top border, spinner/status at far right
 * - Color-coded status: ✓ green success, ✗ red error, ◌ dim pending, spinner running
 * - Smart output: file paths highlighted, truncation with "…", dimmed output lines
 *
 * Compact (done, short output):
 *   ✓ Bash  npm install                                  added 2 packages
 *
 * Card (running / multi-line output):
 *   ┌ Bash ─────────────────────────────────────── ⠋
 *   │ npm install --save-dev typescript
 *   ├ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─
 *   │ added 1 package in 2.3s
 *   │ 157 packages are up to date
 *   └──────────────────────────────────────────────
 */
import React, { useState, useEffect, useRef } from 'react';
import { Box, Text } from 'ink';
import chalk from 'chalk';
import { highlight } from 'cli-highlight';
import { diffLines } from 'diff';
import { Pulse } from './Pulse.js';
import type { Theme } from '../themes/index.js';
import { visibleWidth } from '../themes/index.js';

// ── Activity verbs — shown beside spinner during tool execution ──
// Gives the user a sense of liveliness: "the agent is *doing* something"
const ACTIVITY_VERBS: Record<string, string[]> = {
    Bash: ['Executing', 'Running', 'Processing', 'Computing', 'Invoking', 'Spawning', 'Crunching', 'Compiling', 'Building', 'Installing'],
    Read: ['Reading', 'Scanning', 'Loading', 'Parsing', 'Inspecting', 'Peeking', 'Examining', 'Browsing', 'Decoding'],
    Write: ['Writing', 'Saving', 'Creating', 'Composing', 'Flushing', 'Persisting', 'Encoding', 'Drafting'],
    Edit: ['Editing', 'Patching', 'Rewriting', 'Refining', 'Tweaking', 'Updating', 'Transforming', 'Polishing'],
    Grep: ['Searching', 'Scanning', 'Matching', 'Filtering', 'Hunting', 'Sifting', 'Querying', 'Indexing'],
    Glob: ['Globbing', 'Scanning', 'Discovering', 'Listing', 'Traversing', 'Enumerating', 'Mapping'],
    WebSearch: ['Searching', 'Querying', 'Fetching', 'Exploring', 'Discovering', 'Crawling', 'Surfing'],
    WebFetch: ['Fetching', 'Downloading', 'Requesting', 'Loading', 'Pulling', 'Retrieving', 'Streaming'],
    Task: ['Delegating', 'Dispatching', 'Orchestrating', 'Coordinating', 'Launching', 'Spawning', 'Routing'],
    _default: ['Working', 'Processing', 'Thinking', 'Analyzing', 'Computing', 'Handling', 'Resolving', 'Evaluating', 'Figuring out'],
};

/** Pick a random verb for a tool, cycling every few seconds */
const useActivityVerb = (toolName: string, active: boolean): string => {
    const verbs = ACTIVITY_VERBS[toolName] || ACTIVITY_VERBS._default;
    const [idx, setIdx] = useState(() => Math.floor(Math.random() * verbs.length));
    const timerRef = useRef<ReturnType<typeof setInterval>>();

    useEffect(() => {
        if (!active) {
            if (timerRef.current) clearInterval(timerRef.current);
            return;
        }
        // Cycle to a new random verb every 2–4 seconds
        const cycle = () => {
            const delay = 2000 + Math.random() * 2000;
            timerRef.current = setTimeout(() => {
                setIdx(prev => {
                    let next = Math.floor(Math.random() * verbs.length);
                    // Avoid repeating the same verb
                    if (verbs.length > 1) while (next === prev) next = Math.floor(Math.random() * verbs.length);
                    return next;
                });
                cycle();
            }, delay) as unknown as ReturnType<typeof setInterval>;
        };
        cycle();
        return () => {
            if (timerRef.current) clearInterval(timerRef.current);
        };
    }, [active, verbs]);

    return verbs[idx % verbs.length];
};

export interface SubagentToolPart {
    toolName: string;
    toolCallId: string;
    state: ToolCallData['state'];
    args?: string;
}

export interface ToolCallData {
    toolName: string;
    toolCallId: string;
    state: 'pending' | 'running' | 'done' | 'error';
    args?: string;
    output?: string;
    expanded?: boolean;
    // Subagent content (Task tool only)
    subagentText?: string;
    subagentTools?: SubagentToolPart[];
    subagentStreaming?: boolean;
}

interface ToolCallProps {
    tool: ToolCallData;
    theme: Theme;
    width?: number;
    /** Pre-rendered gutter bar (e.g. the accent "▎" from MessageBubble).
     *  When provided, it is prepended to every visual line so the bar stays
     *  continuous alongside multi-line Card layouts. */
    bar?: string;
}

// ── Tool accent colors ──────────────────────────────────────────
type ThemeColorKey = 'green' | 'blue' | 'peach' | 'teal' | 'mauve' | 'yellow' | 'lavender' | 'red';
const TOOL_COLORS: Record<string, ThemeColorKey> = {
    Bash: 'green',
    Read: 'blue',
    Write: 'peach',
    Edit: 'yellow',
    Glob: 'lavender',
    Grep: 'teal',
    WebSearch: 'mauve',
    WebFetch: 'mauve',
    Task: 'lavender',
    ToolSearch: 'teal',
};

// ── Status icons ────────────────────────────────────────────────
const STATUS_ICONS = {
    done: '✓',
    error: '✗',
    pending: '◌',
} as const;

// ── Output formatting ───────────────────────────────────────────

function parseToolOutput(output: unknown): { text: string; exitCode?: number; meta?: Record<string, unknown> } {
    if (output === null || output === undefined) return { text: '' };
    if (typeof output === 'string') {
        try {
            const parsed = JSON.parse(output);
            if (typeof parsed === 'object' && parsed !== null) {
                return parseToolOutput(parsed);
            }
        } catch {
            /* not JSON */
        }
        return { text: output };
    }
    if (typeof output === 'object') {
        const obj = output as Record<string, unknown>;
        // Bash result
        if ('exitCode' in obj) {
            const stdout = (obj.stdout as string) || '';
            const stderr = (obj.stderr as string) || '';
            const code = obj.exitCode as number;
            let result = '';
            if (stdout) result += stdout;
            if (stderr) result += (result ? '\n' : '') + stderr;
            return { text: result.trim(), exitCode: code, meta: obj };
        }
        // Write result
        if ('bytes_written' in obj) {
            const bw = obj.bytes_written;
            return { text: bw ? `${bw} bytes written` : 'written', meta: obj };
        }
        // Edit result
        if ('replacements' in obj) {
            const n = obj.replacements as number;
            const text = obj.changed ? `${n} replacement${n !== 1 ? 's' : ''}` : 'no changes';
            return { text, meta: obj };
        }
        // Read result
        if ('content' in obj && typeof obj.content === 'string') {
            return { text: obj.content, meta: obj };
        }
        // Grep result
        if ('matches' in obj) {
            const m = obj.matches;
            if (Array.isArray(m)) return { text: `${m.length} match${m.length !== 1 ? 'es' : ''}`, meta: obj };
        }
        return { text: JSON.stringify(obj, null, 2), meta: obj };
    }
    return { text: String(output) };
}

/** Extract a clean arg summary from tool args */
function summariseArgs(toolName: string, args: string | undefined, maxLen: number): string {
    if (!args) return '';
    let s = args.trim();
    try {
        const parsed = JSON.parse(s);
        if (typeof parsed === 'object' && parsed !== null) {
            if (parsed.command) s = parsed.command;
            else if (parsed.file_path) s = parsed.file_path;
            else if (parsed.pattern) s = `/${parsed.pattern}/` + (parsed.path ? ` ${parsed.path}` : '');
            else if (parsed.query) s = parsed.query;
            else if (parsed.description) s = parsed.description;
            else if (parsed.path) s = parsed.path;
            else if (parsed.url) s = parsed.url;
            else s = JSON.stringify(parsed);
        }
    } catch {
        /* raw string */
    }
    s = s.replace(/\s+/g, ' ');
    if (s.length > maxLen) {
        s = s.slice(0, maxLen - 1) + '…';
    }
    return s;
}

/** Smart result summary for compact mode — tool-type-aware */
function resultSummary(toolName: string, output: unknown, maxLen: number): string {
    const { text, exitCode, meta } = parseToolOutput(output);
    let summary = '';

    switch (toolName) {
        case 'Bash': {
            if (exitCode !== undefined && exitCode !== 0) {
                summary = `exit ${exitCode}`;
            } else if (text) {
                // Show first meaningful line
                const first = text.split('\n').find(l => l.trim()) || '';
                summary = first.trim();
            }
            break;
        }
        case 'Read': {
            if (text) {
                const lines = text.split('\n').length;
                summary = `${lines} line${lines !== 1 ? 's' : ''} loaded`;
            }
            break;
        }
        case 'Write': {
            if (meta && 'bytes_written' in meta) {
                summary = `${meta.bytes_written} bytes`;
            } else {
                summary = text || 'written';
            }
            break;
        }
        case 'Edit': {
            summary = text || 'applied';
            break;
        }
        case 'Grep': {
            summary = text || 'searched';
            break;
        }
        case 'Glob': {
            if (text) {
                // Try to count results
                const lines = text.split('\n').filter(l => l.trim());
                summary = `${lines.length} file${lines.length !== 1 ? 's' : ''}`;
            }
            break;
        }
        default: {
            if (text) {
                const first = text.split('\n').find(l => l.trim()) || '';
                summary = first.trim();
            }
        }
    }

    if (!summary) return '';
    if (summary.length > maxLen) {
        summary = summary.slice(0, maxLen - 1) + '…';
    }
    return summary;
}

/** Extract result text from AttemptCompletion args */
function extractAttemptCompletionResult(args: string | undefined): string | null {
    if (!args) return null;
    try {
        const parsed = JSON.parse(args);
        if (parsed && typeof parsed.result === 'string') return parsed.result;
    } catch {
        /* not JSON */
    }
    return null;
}

/** Detect if a string fragment looks like a file path */
function looksLikePath(s: string): boolean {
    return /^[.~/]/.test(s) || /\.[a-z]{1,5}$/i.test(s) || s.includes('/');
}

/** Format an output line with subtle highlighting */
function highlightOutputLine(line: string, theme: Theme): string {
    const dim = chalk.hex(theme.overlay);
    // Very light touch: just dim the whole line, but highlight file paths
    return dim(line);
}

// ── Edit tool diff rendering ─────────────────────────────────────

/** Detect file language from extension for syntax highlighting */
function langFromPath(filePath: string): string | undefined {
    const ext = filePath.split('.').pop()?.toLowerCase();
    const map: Record<string, string> = {
        ts: 'typescript',
        tsx: 'typescript',
        js: 'javascript',
        jsx: 'javascript',
        py: 'python',
        rb: 'ruby',
        rs: 'rust',
        go: 'go',
        java: 'java',
        c: 'c',
        cpp: 'cpp',
        h: 'c',
        hpp: 'cpp',
        cs: 'csharp',
        swift: 'swift',
        kt: 'kotlin',
        scala: 'scala',
        sh: 'bash',
        zsh: 'bash',
        html: 'xml',
        xml: 'xml',
        css: 'css',
        scss: 'scss',
        less: 'less',
        json: 'json',
        yaml: 'yaml',
        yml: 'yaml',
        toml: 'ini',
        md: 'markdown',
        sql: 'sql',
        lua: 'lua',
        php: 'php',
        r: 'r',
        dart: 'dart',
        vue: 'xml',
        svelte: 'xml',
        zig: 'zig',
        ex: 'elixir',
        exs: 'elixir',
    };
    return ext ? map[ext] : undefined;
}

/** Syntax-highlight a single line, swallowing errors */
function highlightLine(line: string, lang?: string): string {
    if (!lang || !line.trim()) return line;
    try {
        // highlight() adds a trailing newline; strip it
        return highlight(line, { language: lang, ignoreIllegals: true }).replace(/\n$/, '');
    } catch {
        return line;
    }
}

/** Parse Edit tool args from JSON string */
function parseEditArgs(args: string | undefined): {
    filePath: string;
    oldString: string;
    newString: string;
} | null {
    if (!args) return null;
    try {
        const p = JSON.parse(args);
        if (p && typeof p.file_path === 'string' && typeof p.old_string === 'string' && typeof p.new_string === 'string') {
            return { filePath: p.file_path, oldString: p.old_string, newString: p.new_string };
        }
    } catch {
        /* not valid JSON */
    }
    return null;
}

/** Render a real line-level diff for the Edit tool.
 *  Uses the `diff` package to compute actual changes, showing
 *  unchanged context lines, removed lines (-), and added lines (+). */
function renderEditDiff(oldStr: string, newStr: string, filePath: string, theme: Theme, maxWidth: number, startLine?: number): string[] {
    const lang = langFromPath(filePath);

    // Compute real diff
    const changes = diffLines(oldStr, newStr);

    const removedBg = chalk.bgHex('#3d1f1f');
    const addedBg = chalk.bgHex('#1f3d1f');
    const removedFg = chalk.hex(theme.red);
    const addedFg = chalk.hex(theme.green);
    const ctxFg = chalk.hex(theme.overlay);
    const dimGutter = chalk.hex(theme.overlay);

    // Pre-calculate total line count for gutter width
    const totalLines = (startLine || 1) + oldStr.split('\n').length + newStr.split('\n').length;
    const lineNumW = Math.max(String(totalLines).length, 3);
    const maxContentW = maxWidth - lineNumW - 4;

    const result: string[] = [];
    let oldLineNum = startLine || 1;
    let newLineNum = startLine || 1;

    const fmtLine = (prefix: string, line: string, num: string, pfxColor: chalk.Chalk, bg: chalk.Chalk): string => {
        let display = line;
        if (display.length > maxContentW) display = display.slice(0, maxContentW - 1) + '…';
        const highlighted = highlightLine(display, lang);
        return dimGutter(num.padStart(lineNumW)) + ' ' + pfxColor(prefix) + ' ' + bg(highlighted);
    };

    for (const change of changes) {
        const lines = change.value.replace(/\n$/, '').split('\n');

        if (change.removed) {
            for (const line of lines) {
                result.push(fmtLine('-', line, String(oldLineNum), removedFg, removedBg));
                oldLineNum++;
            }
        } else if (change.added) {
            for (const line of lines) {
                result.push(fmtLine('+', line, String(newLineNum), addedFg, addedBg));
                newLineNum++;
            }
        } else {
            // Context (unchanged) — show up to 2 lines for context, collapse the rest
            if (lines.length <= 4) {
                for (const line of lines) {
                    result.push(fmtLine(' ', line, String(oldLineNum), ctxFg, ctxFg));
                    oldLineNum++;
                    newLineNum++;
                }
            } else {
                // Show first 2 and last 2 context lines, collapse middle
                for (let j = 0; j < 2; j++) {
                    result.push(fmtLine(' ', lines[j], String(oldLineNum), ctxFg, ctxFg));
                    oldLineNum++;
                    newLineNum++;
                }
                const skipped = lines.length - 4;
                result.push(dimGutter(' '.repeat(lineNumW) + '   ⋮ ' + `${skipped} unchanged lines`));
                oldLineNum += skipped;
                newLineNum += skipped;
                for (let j = lines.length - 2; j < lines.length; j++) {
                    result.push(fmtLine(' ', lines[j], String(oldLineNum), ctxFg, ctxFg));
                    oldLineNum++;
                    newLineNum++;
                }
            }
        }
    }

    return result;
}

// ── Subagent tool line formatter ─────────────────────────────────

/** Format a subagent tool as a compact one-liner for Task card */
function formatSubagentToolLine(st: SubagentToolPart, theme: Theme, maxWidth: number): string {
    const icon =
        st.state === 'done'
            ? chalk.hex(theme.green)(STATUS_ICONS.done)
            : st.state === 'error'
              ? chalk.hex(theme.red)(STATUS_ICONS.error)
              : chalk.hex(theme.overlay)(STATUS_ICONS.pending);

    const colorKey = TOOL_COLORS[st.toolName] || 'teal';
    const nameColor = chalk.hex(theme[colorKey] as string);
    const nameStr = nameColor.bold(st.toolName);

    const summary = summariseArgs(st.toolName, st.args, Math.floor(maxWidth * 0.5));
    const summaryStr = summary ? chalk.hex(theme.overlay)(summary) : '';

    return summaryStr ? ` ${icon}  ${nameStr}  ${summaryStr}` : ` ${icon}  ${nameStr}`;
}

// ── Main Component ──────────────────────────────────────────────

export const ToolCall: React.FC<ToolCallProps> = ({ tool, theme, width = 60, bar }) => {
    const colorKey = TOOL_COLORS[tool.toolName] || 'teal';
    const accent = theme[colorKey] as string;
    const accentChalk = chalk.hex(accent);
    const dimChalk = chalk.hex(theme.overlay);

    // AttemptCompletion: render just the result text, no card chrome
    if (tool.toolName === 'AttemptCompletion') {
        const resultText = extractAttemptCompletionResult(tool.args);
        if (!resultText) return null;
        return (
            <Text>
                {bar || ''}
                {chalk.hex(theme.text)(resultText)}
            </Text>
        );
    }

    const { text: outputText, exitCode } = parseToolOutput(tool.output);
    const outputLineCount = outputText ? outputText.split('\n').length : 0;
    const argsSummary = summariseArgs(tool.toolName, tool.args, Math.floor(width * 0.6));

    // ── Decide rendering mode ──
    // Compact: done/error with short output (<=1 line, <=50 chars)
    // Card: running, pending, has multi-line output, or is Edit tool (always show diff)
    const isCompact = tool.toolName !== 'Edit' && (tool.state === 'done' || tool.state === 'error') && outputLineCount <= 1 && outputText.length <= 50;

    if (isCompact) {
        return (
            <CompactTool
                tool={tool}
                theme={theme}
                width={width}
                accent={accent}
                accentChalk={accentChalk}
                dimChalk={dimChalk}
                argsSummary={argsSummary}
                outputText={outputText}
                exitCode={exitCode}
                bar={bar}
            />
        );
    }

    return (
        <CardTool
            tool={tool}
            theme={theme}
            width={width}
            accent={accent}
            accentChalk={accentChalk}
            dimChalk={dimChalk}
            argsSummary={argsSummary}
            outputText={outputText}
            exitCode={exitCode}
            bar={bar}
        />
    );
};

// ── Compact mode ────────────────────────────────────────────────
//
//   ✓ Bash  npm install                                added 2 packages
//   ✗ Bash  npm test                                   exit 1
//   ✓ Read  src/index.ts                               42 lines loaded
//
interface CompactProps {
    tool: ToolCallData;
    theme: Theme;
    width: number;
    accent: string;
    accentChalk: chalk.Chalk;
    dimChalk: chalk.Chalk;
    argsSummary: string;
    outputText: string;
    exitCode?: number;
    bar?: string;
}

const CompactTool: React.FC<CompactProps> = ({ tool, theme, width, accentChalk, dimChalk, argsSummary, exitCode, bar }) => {
    // Status icon
    const isError = tool.state === 'error' || (exitCode !== undefined && exitCode !== 0);
    const icon = isError ? chalk.hex(theme.red)(STATUS_ICONS.error) : chalk.hex(theme.green)(STATUS_ICONS.done);

    // Tool name in accent color
    const nameStr = accentChalk.bold(tool.toolName);

    // Args: file paths get accent color, everything else is dim
    let argsStr = '';
    if (argsSummary) {
        const isPath = looksLikePath(argsSummary);
        argsStr = isPath ? chalk.hex(theme.subtext)(argsSummary) : dimChalk(argsSummary);
    }

    // Right side: smart result summary
    const maxResultLen = Math.max(12, Math.floor(width * 0.35));
    let summary = resultSummary(tool.toolName, tool.output, maxResultLen);
    // Override for Task tools: show subagent tool count
    if (tool.toolName === 'Task' && tool.subagentTools && tool.subagentTools.length > 0) {
        const count = tool.subagentTools.length;
        summary = `${count} tool${count !== 1 ? 's' : ''}`;
    }
    const rightStr = summary ? (isError ? chalk.hex(theme.red)(summary) : dimChalk(summary)) : '';

    // Build the line — extra space between icon and name for breathing room
    const leftContent = argsStr ? `${icon}  ${nameStr}  ${argsStr}` : `${icon}  ${nameStr}`;
    const leftWidth = visibleWidth(leftContent);
    const rightWidth = visibleWidth(rightStr);
    const gap = Math.max(2, width - leftWidth - rightWidth);

    const prefix = bar || '';

    return (
        <Text>
            {prefix}
            {leftContent}
            {' '.repeat(gap)}
            {rightStr}
        </Text>
    );
};

// ── Card mode ───────────────────────────────────────────────────
//
//   ┌ Bash ─────────────────────────────────────── ⠋
//   │ npm install --save-dev typescript
//   ├ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─
//   │ added 1 package in 2.3s
//   │ 157 packages are up to date
//   └──────────────────────────────────────────────
//
// No right border (│) on content lines — open, modern feel
//
interface CardProps {
    tool: ToolCallData;
    theme: Theme;
    width: number;
    accent: string;
    accentChalk: chalk.Chalk;
    dimChalk: chalk.Chalk;
    argsSummary: string;
    outputText: string;
    exitCode?: number;
    bar?: string;
}

const CardTool: React.FC<CardProps> = ({ tool, theme, width, accent, accentChalk, dimChalk, argsSummary, outputText, exitCode, bar }) => {
    const cardWidth = Math.max(width, 20);

    const isError = tool.state === 'error' || (exitCode !== undefined && exitCode !== 0);
    const frameChalk = isError ? chalk.hex(theme.red) : dimChalk;
    const frameAccent = isError ? chalk.hex(theme.red) : accentChalk;

    // Activity verb for running state (hook must be called unconditionally)
    const activityVerb = useActivityVerb(tool.toolName, tool.state === 'running');

    // ── Status badge for top-right ──
    let statusStr = '';
    let statusW = 0;
    if (tool.state === 'done') {
        const ico = isError ? STATUS_ICONS.error : STATUS_ICONS.done;
        const col = isError ? chalk.hex(theme.red) : chalk.hex(theme.green);
        statusStr = ' ' + col(ico);
        statusW = 2;
    } else if (tool.state === 'error') {
        statusStr = ' ' + chalk.hex(theme.red)(STATUS_ICONS.error);
        statusW = 2;
    } else if (tool.state === 'pending') {
        statusStr = ' ' + dimChalk(STATUS_ICONS.pending);
        statusW = 2;
    } else if (tool.state === 'running') {
        // spinner + verb handled in JSX: " ◠ Executing… "
        statusW = 2 + activityVerb.length + 1; // " X verb… "
    }

    // innerW is the content width between │ and │ (excluding the border chars)
    const innerW = cardWidth;

    // ── Top border ──
    // ┌ ToolName ──────────────────────── ⠋ ┐
    const label = ` ${tool.toolName} `;
    const dashCount = Math.max(0, innerW - label.length - statusW);

    /** Build a row: │ <content padded to innerW> │ */
    const row = (content: string): string => {
        const vis = visibleWidth(content);
        const p = Math.max(0, innerW - vis);
        return frameChalk('│') + content + ' '.repeat(p) + frameChalk('│');
    };

    // ── Body lines ──
    const lines: string[] = [];

    // ── Edit tool: render diff ──
    const editArgs = tool.toolName === 'Edit' ? parseEditArgs(tool.args) : null;

    if (editArgs) {
        // File path header
        lines.push(row(' ' + chalk.hex(theme.subtext)(editArgs.filePath)));
        lines.push(frameChalk('├' + '╌'.repeat(innerW) + '┤'));

        // Parse start_line from output
        let startLine: number | undefined;
        try {
            const out = tool.output ? JSON.parse(tool.output) : null;
            if (out && typeof out.start_line === 'number') startLine = out.start_line;
        } catch {
            /* ignore */
        }

        // Render diff lines
        const diffLines = renderEditDiff(editArgs.oldString, editArgs.newString, editArgs.filePath, theme, innerW - 2, startLine);

        const MAX_DIFF_LINES = 20;
        const visible = diffLines.slice(0, MAX_DIFF_LINES);
        const hidden = diffLines.length - visible.length;

        for (const dl of visible) {
            lines.push(row(' ' + dl));
        }
        if (hidden > 0) {
            lines.push(row(' ' + dimChalk(`… ${hidden} more lines`)));
        }
    } else if (tool.toolName === 'Task' && (tool.subagentTools?.length || tool.subagentText)) {
        // ── Task tool with subagent content ──
        // Description
        if (argsSummary) {
            lines.push(row(' ' + chalk.hex(theme.text)(argsSummary)));
        }

        if (tool.subagentTools && tool.subagentTools.length > 0) {
            if (argsSummary) {
                lines.push(frameChalk('├' + '╌'.repeat(innerW) + '┤'));
            }

            const MAX_TOOL_LINES = 6;
            const tools = tool.subagentTools;
            const hiddenTools = Math.max(0, tools.length - MAX_TOOL_LINES);

            if (hiddenTools > 0) {
                lines.push(row(' ' + dimChalk(`… ${hiddenTools} earlier tool${hiddenTools !== 1 ? 's' : ''}`)));
            }

            const visibleTools = tools.slice(-MAX_TOOL_LINES);
            for (const st of visibleTools) {
                lines.push(row(formatSubagentToolLine(st, theme, innerW - 2)));
            }

            // Last line of streaming text as status hint
            if (tool.subagentText) {
                const lastLine = tool.subagentText
                    .trim()
                    .split('\n')
                    .filter(l => l.trim())
                    .pop();
                if (lastLine) {
                    const maxTW = innerW - 4;
                    const truncated = lastLine.length > maxTW ? lastLine.slice(0, maxTW - 1) + '…' : lastLine;
                    lines.push(row(' ' + dimChalk(truncated)));
                }
            }
        } else if (tool.subagentText) {
            // Only text, no tools yet
            if (argsSummary) {
                lines.push(frameChalk('├' + '╌'.repeat(innerW) + '┤'));
            }
            const textLines = tool.subagentText
                .trim()
                .split('\n')
                .filter(l => l.trim());
            const lastLines = textLines.slice(-3);
            const maxTW = innerW - 4;
            for (const tl of lastLines) {
                const truncated = tl.length > maxTW ? tl.slice(0, maxTW - 1) + '…' : tl;
                lines.push(row(' ' + dimChalk(truncated)));
            }
        }

        // Output (if completed)
        if (outputText && (tool.state === 'done' || tool.state === 'error')) {
            lines.push(frameChalk('├' + '╌'.repeat(innerW) + '┤'));
            const allOLines = outputText.split('\n');
            while (allOLines.length > 0 && allOLines[allOLines.length - 1].trim() === '') allOLines.pop();
            const maxLineWidth = innerW - 2;
            const oVisible = allOLines.slice(0, 4);
            for (const ln of oVisible) {
                let displayLine = ln;
                if (displayLine.length > maxLineWidth) {
                    displayLine = displayLine.slice(0, maxLineWidth - 1) + '…';
                }
                lines.push(row(' ' + highlightOutputLine(displayLine, theme)));
            }
            if (allOLines.length > oVisible.length) {
                lines.push(row(' ' + dimChalk(`… ${allOLines.length - oVisible.length} more lines`)));
            }
        }
    } else {
        // ── Default rendering for non-Edit tools ──
        // Args line
        if (argsSummary) {
            const isPath = looksLikePath(argsSummary);
            const argsDisplay = isPath ? chalk.hex(theme.subtext)(argsSummary) : chalk.hex(theme.text)(argsSummary);
            lines.push(row(' ' + argsDisplay));
        }

        // Output
        if (outputText) {
            const MAX_LINES = 8;
            const allLines = outputText.split('\n');
            while (allLines.length > 0 && allLines[allLines.length - 1].trim() === '') allLines.pop();
            const visible = allLines.slice(0, MAX_LINES);
            const hidden = allLines.length - visible.length;

            // Separator between args and output
            if (argsSummary) {
                lines.push(frameChalk('├' + '╌'.repeat(innerW) + '┤'));
            }

            const maxLineWidth = innerW - 2;
            for (const ln of visible) {
                let displayLine = ln;
                if (displayLine.length > maxLineWidth) {
                    displayLine = displayLine.slice(0, maxLineWidth - 1) + '…';
                }
                lines.push(row(' ' + highlightOutputLine(displayLine, theme)));
            }

            if (hidden > 0) {
                lines.push(row(' ' + dimChalk(`… ${hidden} more lines`)));
            }
        }
    }

    // ── Bottom border ──
    const bottomBorder = frameChalk('└' + '─'.repeat(innerW) + '┘');
    const prefix = bar || '';

    const verbStr = `${activityVerb}…`;
    // Running top: ┌ label ───── ⠋ verb…┐  (total = innerW + 2)
    // Components between ┌ and ┐: label + dashes + space(1) + spinner(1) + space(1) + verbStr
    // So: dashes = innerW - label.length - verbStr.length - 3
    const runningDashCount = Math.max(0, innerW - label.length - verbStr.length - 3);
    const staticDashCount = dashCount;

    const topPrefix = prefix + frameChalk('┌') + frameAccent(label);

    return (
        <Box flexDirection="column">
            {tool.state === 'running' ? (
                <Text>
                    {topPrefix + frameChalk('─'.repeat(runningDashCount))} <Pulse color={accent} style="orbit" /> {dimChalk(verbStr) + frameChalk('┐')}
                </Text>
            ) : (
                <Text>{topPrefix + frameChalk('─'.repeat(staticDashCount)) + statusStr + frameChalk('┐')}</Text>
            )}
            {lines.map((line, i) => (
                <Text key={i}>
                    {prefix}
                    {line}
                </Text>
            ))}
            <Text>
                {prefix}
                {bottomBorder}
            </Text>
        </Box>
    );
};
