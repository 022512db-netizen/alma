/**
 * RTK-style semantic compression for Bash tool outputs.
 *
 * Instead of blind head/tail truncation, this module understands the output
 * of common CLI tools and applies domain-specific compression:
 * deduplication, noise filtering, grouping, and smart truncation.
 *
 * Inspired by github.com/rtk-ai/rtk.
 */

// ---------------------------------------------------------------------------
// Shared utilities
// ---------------------------------------------------------------------------

/** Collapse runs of ≥ `threshold` identical consecutive lines into `line (×N)`. */
export function deduplicateLines(text: string, threshold = 3): string {
    const lines = text.split('\n');
    const out: string[] = [];
    let prev = '';
    let count = 0;

    for (const line of lines) {
        if (line === prev) {
            count++;
        } else {
            if (count >= threshold) {
                out.push(`${prev} (×${count})`);
            } else {
                for (let i = 0; i < count; i++) out.push(prev);
            }
            prev = line;
            count = 1;
        }
    }

    // flush
    if (count >= threshold) {
        out.push(`${prev} (×${count})`);
    } else {
        for (let i = 0; i < count; i++) out.push(prev);
    }

    return out.join('\n');
}

/** Remove lines matching any of the given patterns. */
export function filterLines(text: string, patterns: RegExp[]): string {
    return text
        .split('\n')
        .filter(line => !patterns.some(p => p.test(line)))
        .join('\n');
}

interface GroupOpts {
    maxPerGroup?: number;
    maxGroups?: number;
}

/** Group lines by a key function, then format with counts. */
export function groupByKey(lines: string[], keyFn: (line: string) => string, opts: GroupOpts = {}): string {
    const { maxPerGroup = 10, maxGroups = 50 } = opts;
    const groups = new Map<string, string[]>();
    const order: string[] = [];

    for (const line of lines) {
        const key = keyFn(line);
        if (!groups.has(key)) {
            groups.set(key, []);
            order.push(key);
        }
        groups.get(key)!.push(line);
    }

    const out: string[] = [];
    let groupCount = 0;

    for (const key of order) {
        if (groupCount >= maxGroups) {
            out.push(`... and ${order.length - groupCount} more groups`);
            break;
        }
        const items = groups.get(key)!;
        out.push(`[${key}] (${items.length} items)`);
        const shown = items.slice(0, maxPerGroup);
        out.push(...shown);
        if (items.length > maxPerGroup) {
            out.push(`  ... and ${items.length - maxPerGroup} more`);
        }
        groupCount++;
    }

    return out.join('\n');
}

/** Truncate a single line to `maxLen` characters. */
export function truncateLine(line: string, maxLen = 200): string {
    if (line.length <= maxLen) return line;
    return `${line.slice(0, maxLen - 3)}...`;
}

// ---------------------------------------------------------------------------
// Command parsing
// ---------------------------------------------------------------------------

interface ParsedCommand {
    binary: string;
    subcommand: string;
    full: string;
}

function parseCommand(command: string): ParsedCommand {
    // Take the last segment of a pipe chain
    const segments = command.split(/\s*\|\s*/);
    const last = segments[segments.length - 1].trim();

    // Tokenize
    const tokens = last.split(/\s+/).filter(Boolean);

    // Strip lightweight wrappers (npx, bunx) to reach the underlying tool.
    // npm/pnpm/yarn/bun are kept as binary (they are meaningful for install, ci, etc.)
    let idx = 0;
    while (idx < tokens.length) {
        const t = tokens[idx];
        if (t === 'npx' || t === 'bunx') {
            idx++;
            // Skip flags like --yes, -p
            while (idx < tokens.length && tokens[idx].startsWith('-')) {
                idx++;
            }
            continue;
        }
        if (t.includes('node_modules/.bin/')) {
            tokens[idx] = t.split('/').pop()!;
        }
        break;
    }

    const binary = (tokens[idx] ?? '').replace(/^.*\//, ''); // strip path
    const subcommand = tokens[idx + 1] ?? '';

    return { binary, subcommand, full: last };
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

type Handler = (stdout: string, stderr: string, cmd: ParsedCommand) => { stdout: string; stderr: string };

// ---- git status ----
function gitStatusHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const lines = stdout.split('\n');
    const groups: Record<string, string[]> = { staged: [], modified: [], untracked: [], other: [] };

    for (const line of lines) {
        const trimmed = line.trim();
        if (!trimmed) continue;

        if (/^(new file|modified|deleted|renamed|copied):/i.test(trimmed) || /^[MADRC]\s/i.test(trimmed)) {
            if (/^(Changes to be committed|Staged)/.test(trimmed)) {
                groups.staged.push(trimmed);
            } else {
                groups.modified.push(trimmed);
            }
        } else if (/^\?\?/.test(trimmed) || /untracked/i.test(trimmed)) {
            groups.untracked.push(trimmed);
        } else if (/^##/.test(trimmed) || /^On branch/.test(trimmed) || /^Your branch/.test(trimmed)) {
            groups.other.push(trimmed);
        } else {
            // Parse porcelain & human-readable mixed
            if (/^[MADRCU?!]{1,2}\s/.test(trimmed)) {
                const code = trimmed.slice(0, 2);
                if (code[0] !== ' ' && code[0] !== '?') groups.staged.push(trimmed);
                else if (code[1] !== ' ') groups.modified.push(trimmed);
                else groups.untracked.push(trimmed);
            } else {
                groups.other.push(trimmed);
            }
        }
    }

    const MAX_PER_GROUP = 5;
    const out: string[] = [...groups.other];

    for (const [label, items] of Object.entries(groups)) {
        if (label === 'other' || items.length === 0) continue;
        out.push(`[${label}] (${items.length} files)`);
        out.push(...items.slice(0, MAX_PER_GROUP));
        if (items.length > MAX_PER_GROUP) {
            out.push(`  ... and ${items.length - MAX_PER_GROUP} more`);
        }
    }

    return { stdout: out.join('\n'), stderr };
}

// ---- git diff ----
function gitDiffHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const lines = stdout.split('\n');

    // Try to find and preserve diffstat at the end
    const diffstatIdx = lines.findIndex(l => /^\s*\d+ files? changed/.test(l));
    const diffstat = diffstatIdx >= 0 ? lines.slice(diffstatIdx).join('\n') : '';

    // Process hunks: keep each hunk ≤ 30 lines
    const MAX_HUNK_LINES = 30;
    const MAX_TOTAL_LINES = 500;
    const out: string[] = [];
    let inHunk = false;
    let hunkLines = 0;
    let hunkTruncated = false;

    for (const line of lines) {
        if (out.length >= MAX_TOTAL_LINES) {
            out.push(`... truncated (total exceeded ${MAX_TOTAL_LINES} lines)`);
            break;
        }

        if (/^@@/.test(line)) {
            inHunk = true;
            hunkLines = 0;
            hunkTruncated = false;
            out.push(line);
            continue;
        }

        if (/^diff --/.test(line) || /^index /.test(line) || /^---/.test(line) || /^\+\+\+/.test(line)) {
            inHunk = false;
            hunkLines = 0;
            hunkTruncated = false;
            out.push(line);
            continue;
        }

        if (inHunk) {
            hunkLines++;
            if (hunkLines <= MAX_HUNK_LINES) {
                out.push(line);
            } else if (!hunkTruncated) {
                out.push(`  ... hunk truncated (>${MAX_HUNK_LINES} lines)`);
                hunkTruncated = true;
            }
        } else {
            out.push(line);
        }
    }

    // Append diffstat if found and not already included
    if (diffstat && !out.some(l => /^\s*\d+ files? changed/.test(l))) {
        out.push(diffstat);
    }

    return { stdout: out.join('\n'), stderr };
}

// ---- git log ----
function gitLogHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const lines = stdout.split('\n');
    const MAX_ENTRIES = 50;
    const MAX_MSG_LEN = 80;
    const out: string[] = [];
    let count = 0;

    for (const line of lines) {
        if (count >= MAX_ENTRIES) {
            out.push(`... and more commits (showing first ${MAX_ENTRIES})`);
            break;
        }
        out.push(truncateLine(line, MAX_MSG_LEN + 20)); // +20 for hash/date prefix
        if (/^commit [0-9a-f]/.test(line) || /^[0-9a-f]{7,}/.test(line)) {
            count++;
        }
    }

    return { stdout: out.join('\n'), stderr };
}

// ---- npm / pnpm / yarn / bun ----
const NPM_NOISE_PATTERNS = [/^npm warn/i, /^npm notice/i, /^npm http/i, /^\s*$/, /^(⸩|⠋|⠙|⠹|⠸|⠼|⠴|⠦|⠧|⠇|⠏)/, /progress/i, /^\s*│\s*$/, /^Packages:/];

const NPM_SUMMARY_RE = /^(added \d+ packages?|up to date|removed \d+ packages?).*$/m;

function npmHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    // Extract summary line before filtering (it may look like noise but is valuable)
    const summaryMatch = stdout.match(NPM_SUMMARY_RE);

    const cleanedStdout = filterLines(stdout, NPM_NOISE_PATTERNS);
    const cleanedStderr = filterLines(stderr, NPM_NOISE_PATTERNS);

    if (summaryMatch) {
        const summaryLine = summaryMatch[0];
        const otherLines = cleanedStdout
            .split('\n')
            .filter(l => l.trim() && l !== summaryLine)
            .slice(0, 20);
        return {
            stdout: [...otherLines, summaryLine].join('\n'),
            stderr: cleanedStderr,
        };
    }

    return { stdout: cleanedStdout, stderr: cleanedStderr };
}

// ---- tsc ----
function tscHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const combined = (stdout + '\n' + stderr).trim();
    const lines = combined.split('\n');
    const MAX_ERRORS = 30;

    const errors: Map<string, string[]> = new Map();
    let errorCount = 0;

    for (const line of lines) {
        const match = line.match(/^(.+?)\((\d+),\d+\):\s*error\s+(TS\d+):\s*(.+)/);
        if (match) {
            const [, file, lineNum, code, msg] = match;
            const key = file;
            if (!errors.has(key)) errors.set(key, []);
            errors.get(key)!.push(`  L${lineNum}: ${code} ${msg}`);
            errorCount++;
        }
    }

    if (errorCount === 0) {
        return { stdout: deduplicateLines(stdout), stderr: deduplicateLines(stderr) };
    }

    const out: string[] = [`TypeScript: ${errorCount} error(s)`];
    let shown = 0;
    for (const [file, msgs] of errors) {
        if (shown >= MAX_ERRORS) {
            out.push(`... and ${errorCount - shown} more errors`);
            break;
        }
        out.push(file);
        for (const m of msgs) {
            if (shown >= MAX_ERRORS) break;
            out.push(truncateLine(m));
            shown++;
        }
    }

    // Check for summary line
    const summaryMatch = combined.match(/Found \d+ errors?/);
    if (summaryMatch) out.push(summaryMatch[0]);

    return { stdout: out.join('\n'), stderr: '' };
}

// ---- test runners ----
function testHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const combined = (stdout + '\n' + stderr).trim();
    const lines = combined.split('\n');

    const passed: string[] = [];
    const failed: string[] = [];
    const other: string[] = [];
    let inFailBlock = false;

    for (const line of lines) {
        if (/^\s*(PASS|✓|√|ok\s)\s/i.test(line)) {
            passed.push(line);
            inFailBlock = false;
        } else if (/^\s*(FAIL|✗|✕|×|not ok\s)\s/i.test(line)) {
            failed.push(line);
            inFailBlock = true;
        } else if (inFailBlock) {
            failed.push(line); // Keep failure context
        } else {
            other.push(line);
        }
    }

    const out: string[] = [];

    // Collapse passed tests
    if (passed.length > 0) {
        out.push(`✓ ${passed.length} test(s) passed`);
    }

    // Keep failed tests in full
    if (failed.length > 0) {
        out.push(`✗ Failed tests:`);
        out.push(...failed);
    }

    // Keep summary lines from other
    const summaryLines = other.filter(
        l => /tests?\s+\d/i.test(l) || /suites?\s+\d/i.test(l) || /duration/i.test(l) || /^\s*Test (Suites|Files):/i.test(l) || /^(Tests|Time):/i.test(l)
    );
    if (summaryLines.length > 0) {
        out.push(...summaryLines);
    }

    return { stdout: out.join('\n') || combined, stderr: '' };
}

// ---- eslint ----
function eslintHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const combined = (stdout + '\n' + stderr).trim();
    const lines = combined.split('\n');

    const byRule = new Map<string, number>();
    const byFile = new Map<string, number>();
    let totalProblems = 0;

    for (const line of lines) {
        // ESLint format: "  1:5  error  msg  rule-name"
        const ruleMatch = line.match(/\b(error|warning)\s+.+?\s{2,}(\S+)\s*$/);
        if (ruleMatch) {
            const rule = ruleMatch[2];
            byRule.set(rule, (byRule.get(rule) ?? 0) + 1);
            totalProblems++;
        }

        // File header
        if (/^\//.test(line) || /^[A-Z]:\\/.test(line) || /^\.\//i.test(line)) {
            const file = line.trim();
            byFile.set(file, (byFile.get(file) ?? 0) + 1);
        }
    }

    // Summary line
    const summaryMatch = combined.match(/✖?\s*(\d+)\s+problems?\s*\((\d+)\s+errors?,\s*(\d+)\s+warnings?\)/);

    const out: string[] = [];
    if (summaryMatch) {
        out.push(summaryMatch[0]);
    } else if (totalProblems > 0) {
        out.push(`${totalProblems} problem(s)`);
    }

    // Top 10 rules
    if (byRule.size > 0) {
        out.push('Top rules:');
        const sorted = [...byRule.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10);
        for (const [rule, count] of sorted) {
            out.push(`  ${rule}: ${count}`);
        }
    }

    // Top 10 files
    if (byFile.size > 0) {
        out.push('Top files:');
        const sorted = [...byFile.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10);
        for (const [file, count] of sorted) {
            out.push(`  ${file}: ${count}`);
        }
    }

    // If we couldn't parse anything meaningful, fall back
    if (out.length === 0) {
        return { stdout, stderr };
    }

    return { stdout: out.join('\n'), stderr: '' };
}

// ---- grep / rg ----
function grepHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const lines = stdout.split('\n');
    const MAX_PER_FILE = 10;
    const MAX_FILES = 50;

    const byFile = new Map<string, string[]>();
    const order: string[] = [];

    for (const line of lines) {
        if (!line.trim()) continue;
        // "file:line:content" or "file-line-content" or just "file:content"
        const colonIdx = line.indexOf(':');
        const file = colonIdx > 0 ? line.slice(0, colonIdx) : '(unknown)';
        if (!byFile.has(file)) {
            byFile.set(file, []);
            order.push(file);
        }
        byFile.get(file)!.push(truncateLine(line, 200));
    }

    const out: string[] = [];
    let fileCount = 0;

    for (const file of order) {
        if (fileCount >= MAX_FILES) {
            out.push(`... and ${order.length - fileCount} more files`);
            break;
        }
        const matches = byFile.get(file)!;
        out.push(...matches.slice(0, MAX_PER_FILE));
        if (matches.length > MAX_PER_FILE) {
            out.push(`  ... and ${matches.length - MAX_PER_FILE} more matches in ${file}`);
        }
        fileCount++;
    }

    return { stdout: out.join('\n'), stderr };
}

// ---- find / fd ----
const NOISE_DIRS = /\/(node_modules|\.git|\.next|\.nuxt|__pycache__|\.mypy_cache|target\/debug|target\/release|dist|\.cache|\.turbo|\.vercel|\.svelte-kit)\//;

function findHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const lines = stdout.split('\n').filter(l => l.trim());
    const filtered = lines.filter(l => !NOISE_DIRS.test(l));

    // Group by parent directory
    const byDir = new Map<string, string[]>();
    const dirOrder: string[] = [];

    for (const line of filtered) {
        const parts = line.split('/');
        const dir = parts.length > 1 ? parts.slice(0, -1).join('/') : '.';
        if (!byDir.has(dir)) {
            byDir.set(dir, []);
            dirOrder.push(dir);
        }
        byDir.get(dir)!.push(line);
    }

    // Extension stats
    const extCounts = new Map<string, number>();
    for (const line of filtered) {
        const ext = line.match(/\.([a-zA-Z0-9]+)$/)?.[1] ?? '(no ext)';
        extCounts.set(ext, (extCounts.get(ext) ?? 0) + 1);
    }

    const out: string[] = [`${filtered.length} files (${lines.length - filtered.length} noise entries filtered)`];

    // Extension summary
    if (extCounts.size > 0) {
        const topExts = [...extCounts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10);
        out.push('Extensions: ' + topExts.map(([ext, count]) => `.${ext}(${count})`).join(' '));
    }

    // Directory groups
    const grouped = groupByKey(
        filtered,
        line => {
            const parts = line.split('/');
            return parts.length > 1 ? parts.slice(0, -1).join('/') : '.';
        },
        { maxPerGroup: 10, maxGroups: 30 }
    );
    out.push(grouped);

    return { stdout: out.join('\n'), stderr };
}

// ---- ls ----
const LS_NOISE_DIRS = new Set([
    'node_modules',
    '.git',
    '.next',
    '.nuxt',
    '__pycache__',
    '.mypy_cache',
    'target',
    'dist',
    '.cache',
    '.turbo',
    '.vercel',
    '.svelte-kit',
    '.DS_Store',
]);

function lsHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const lines = stdout.split('\n').filter(l => l.trim());
    const filtered = lines.filter(l => {
        const name = l.trim().split(/\s+/).pop() ?? '';
        return !LS_NOISE_DIRS.has(name);
    });

    return { stdout: filtered.join('\n'), stderr };
}

// ---- cargo ----
function cargoHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const COMPILING_RE = /^\s*(Compiling|Downloading|Fresh|Checking)\s/;
    const combined = (stdout + '\n' + stderr).trim();
    const lines = combined.split('\n');

    const out: string[] = [];
    let compilingCount = 0;

    for (const line of lines) {
        if (COMPILING_RE.test(line)) {
            compilingCount++;
        } else {
            out.push(line);
        }
    }

    if (compilingCount > 0) {
        out.unshift(`(${compilingCount} compile/download lines hidden)`);
    }

    return { stdout: out.join('\n'), stderr: '' };
}

// ---- fallback ----
const GENERIC_NOISE = [/^\s*$/, /^Debugger attached/i, /^Waiting for the debugger/i, /^For help, see/i, /^\s*at\s.*node_modules/];

function fallbackHandler(stdout: string, stderr: string): { stdout: string; stderr: string } {
    const cleanedStdout = deduplicateLines(filterLines(stdout, GENERIC_NOISE));
    const cleanedStderr = deduplicateLines(filterLines(stderr, GENERIC_NOISE));
    return { stdout: cleanedStdout, stderr: cleanedStderr };
}

// ---------------------------------------------------------------------------
// Content detection for npm run / pnpm run wrappers
// ---------------------------------------------------------------------------

function detectContentType(stdout: string, stderr: string): Handler | null {
    const combined = stdout + '\n' + stderr;

    if (/TS\d{4,5}:/.test(combined)) return tscHandler;
    if (/(?:PASS|FAIL)\s+.+\.(?:test|spec)\./m.test(combined)) return testHandler;
    if (/\d+\s+problems?\s*\(\d+\s+errors?/.test(combined)) return eslintHandler;

    return null;
}

// ---------------------------------------------------------------------------
// Handler registry
// ---------------------------------------------------------------------------

interface HandlerEntry {
    match: (binary: string, subcommand: string) => boolean;
    handler: Handler;
}

const HANDLERS: HandlerEntry[] = [
    {
        match: (bin, sub) => bin === 'git' && sub === 'status',
        handler: gitStatusHandler,
    },
    {
        match: (bin, sub) => bin === 'git' && (sub === 'diff' || sub.startsWith('diff')),
        handler: gitDiffHandler,
    },
    {
        match: (bin, sub) => bin === 'git' && (sub === 'log' || sub.startsWith('log')),
        handler: gitLogHandler,
    },
    {
        match: (bin, sub) => ['npm', 'pnpm', 'yarn', 'bun'].includes(bin) && sub !== 'run' && sub !== 'exec',
        handler: npmHandler,
    },
    {
        match: bin => bin === 'tsc' || bin === 'typescript',
        handler: tscHandler,
    },
    {
        match: (bin, sub) => bin === 'vitest' || bin === 'jest' || bin === 'pytest' || (bin === 'cargo' && sub === 'test'),
        handler: testHandler,
    },
    {
        match: bin => bin === 'eslint',
        handler: eslintHandler,
    },
    {
        match: bin => bin === 'grep' || bin === 'rg',
        handler: grepHandler,
    },
    {
        match: bin => bin === 'find' || bin === 'fd',
        handler: findHandler,
    },
    {
        match: bin => bin === 'ls',
        handler: lsHandler,
    },
    {
        match: (bin, sub) => bin === 'cargo' && (sub === 'build' || sub === 'check' || sub === 'clippy'),
        handler: cargoHandler,
    },
];

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------

const SHORT_CIRCUIT_THRESHOLD = 800;

/**
 * Semantically compress Bash tool output.
 *
 * Parses the command string to select a domain-specific handler (git, npm,
 * tsc, test runners, etc.) and applies compression: deduplication, noise
 * filtering, grouping, and smart truncation.
 *
 * Short outputs (< 800 chars combined) are returned as-is.
 */
export function rtkCompress(command: string, stdout: string, stderr: string): { stdout: string; stderr: string } {
    // Short-circuit: small outputs don't need compression
    if (stdout.length + stderr.length < SHORT_CIRCUIT_THRESHOLD) {
        return { stdout, stderr };
    }

    const cmd = parseCommand(command);

    // Try exact handler match
    for (const entry of HANDLERS) {
        if (entry.match(cmd.binary, cmd.subcommand)) {
            return entry.handler(stdout, stderr, cmd);
        }
    }

    // For npm/pnpm run/exec wrappers: try to resolve the underlying tool,
    // fall back to content detection, then to generic npm noise filter
    if (['npm', 'pnpm', 'yarn', 'bun'].includes(cmd.binary) && (cmd.subcommand === 'run' || cmd.subcommand === 'exec' || cmd.subcommand === 'dlx')) {
        // For exec/dlx, try to find the actual tool in the command string
        if (cmd.subcommand === 'exec' || cmd.subcommand === 'dlx') {
            const execTokens = cmd.full.split(/\s+/);
            const execIdx = execTokens.findIndex(t => t === 'exec' || t === 'dlx');
            if (execIdx >= 0 && execIdx + 1 < execTokens.length) {
                const innerBin = execTokens[execIdx + 1];
                const innerSub = execTokens[execIdx + 2] ?? '';
                const innerCmd: ParsedCommand = { binary: innerBin, subcommand: innerSub, full: cmd.full };
                for (const entry of HANDLERS) {
                    if (entry.match(innerCmd.binary, innerCmd.subcommand)) {
                        return entry.handler(stdout, stderr, innerCmd);
                    }
                }
            }
        }

        const detected = detectContentType(stdout, stderr);
        if (detected) return detected(stdout, stderr, cmd);
        return npmHandler(stdout, stderr);
    }

    // Fallback
    return fallbackHandler(stdout, stderr);
}
