import { generateText } from 'ai';
import path from 'node:path';
import { databaseService } from '../database-sqlite';
import { getEffectiveToolModel } from '../tool-model';
import { parseModelString } from '../model-utils';
import { getAIModelByProviderId } from '../ai-model';

export interface BashAnalysisResult {
    needsPermission: boolean;
    description: string;
    riskLevel: 'safe' | 'low' | 'medium' | 'high';
    /** Whether the command might modify files in the workspace */
    mightModifyFiles: boolean;
    /** The tool model rated it (not a local rule or the ask-anyway fallback). */
    byModel?: boolean;
}

/**
 * security.askOnlyForHighRiskCommands: a command the tool model rated low or
 * medium runs without a card. A local danger rule, a model rated "high", and
 * every fallback (no tool model, a timeout, an unreadable reply) still ask.
 */
export function askOnlyForHighRisk(): boolean {
    try {
        const settings = databaseService.getSettings();
        if (!settings?.settingsData) return false;
        return JSON.parse(settings.settingsData)?.security?.askOnlyForHighRiskCommands === true;
    } catch {
        return false;
    }
}

export function skipsCardForRisk(analysis: BashAnalysisResult, highRiskOnly: boolean): boolean {
    return highRiskOnly && analysis.byModel === true && analysis.riskLevel !== 'high';
}

// Get user's language preference from settings
function getUserLanguage(): string {
    try {
        const settings = databaseService.getSettings();
        if (settings?.settingsData) {
            const parsed = JSON.parse(settings.settingsData);
            return parsed?.general?.language || 'en';
        }
    } catch {
        // Ignore parse errors
    }
    return 'en';
}

// Language names for the prompt
const LANGUAGE_NAMES: Record<string, string> = {
    en: 'English',
    zh: 'Chinese (Simplified)',
    ja: 'Japanese',
};

// Quick local check for obviously safe commands to avoid AI calls
const SAFE_COMMAND_PATTERNS = [
    /^ls(\s|$)/,
    /^pwd(\s|$)/,
    /^cat\s/,
    /^head\s/,
    /^tail\s/,
    /^wc(\s|$)/,
    /^du(\s|$)/,
    /^df(\s|$)/,
    /^file\s/,
    /^stat\s/,
    /^date(\s|$)/,
    /^cal(\s|$)/,
    /^uptime(\s|$)/,
    /^whoami(\s|$)/,
    /^id(\s|$)/,
    /^groups(\s|$)/,
    /^hostname(\s|$)/,
    /^uname(\s|$)/,
    /^env(\s|$)/,
    /^printenv(\s|$)/,
    /^which\s/,
    /^whereis\s/,
    /^type\s/,
    /^echo\s/,
    /^printf\s/,
    /^grep\s/,
    /^egrep\s/,
    /^fgrep\s/,
    /^sort(\s|$)/,
    /^uniq(\s|$)/,
    /^cut\s/,
    /^tr\s/,
    /^diff\s/,
    /^comm\s/,
    /^git\s+status(\s|$)/,
    /^git\s+log(\s|$)/,
    /^git\s+diff(\s|$)/,
    /^git\s+branch(\s|$)/,
    /^git\s+show(\s|$)/,
    /^git\s+remote\s+-v(\s|$)/,
    /^npm\s+list(\s|$)/,
    /^npm\s+ls(\s|$)/,
    /^pnpm\s+list(\s|$)/,
    /^pnpm\s+ls(\s|$)/,
    /^node\s+--version(\s|$)/,
    /^node\s+-v(\s|$)/,
    /^python\s+--version(\s|$)/,
    /^python3?\s+-V(\s|$)/,
    /^cargo\s+--version(\s|$)/,
    /^rustc\s+--version(\s|$)/,
    /^ps(\s|$)/,
    /^pgrep\s/,
    /^jobs(\s|$)/,
];

// Commands that definitely need permission
const DANGEROUS_COMMAND_PATTERNS = [
    /^rm\s/,
    /^sudo\s/,
    /^su(\s|$)/,
    /\s*>\s*/, // output redirection
    /\s*>>\s*/, // append redirection
    /^chmod\s/,
    /^chown\s/,
    /^kill\s/,
    /^killall\s/,
    /^pkill\s/,
    /^git\s+push(\s|$)/,
    /^git\s+commit(\s|$)/,
    /^git\s+add(\s|$)/,
    /^git\s+checkout(\s|$)/,
    /^git\s+merge(\s|$)/,
    /^git\s+rebase(\s|$)/,
    /^git\s+reset(\s|$)/,
    /^npm\s+install(\s|$)/,
    /^npm\s+i(\s|$)/,
    /^pnpm\s+install(\s|$)/,
    /^pnpm\s+i(\s|$)/,
    /^pnpm\s+add\s/,
    /^yarn\s+install(\s|$)/,
    /^yarn\s+add\s/,
    /^pip\s+install\s/,
    /^brew\s+install\s/,
    /^apt\s+install\s/,
    /^apt-get\s+install\s/,
];

// Patterns that indicate file modification (for snapshot decision)
const FILE_MODIFYING_PATTERNS = [
    /^rm\s/,
    /^mv\s/,
    /^cp\s/,
    /^mkdir\s/,
    /^rmdir\s/,
    /^touch\s/,
    /^chmod\s/,
    /^chown\s/,
    /^ln\s/,
    /\bsed\b.*-i/,
    /\bperl\b.*-i/,
    /\s*>\s*/,
    /\s*>>\s*/, // redirection
    /^git\s+(add|commit|checkout|merge|rebase|reset|clean|stash|cherry-pick|revert|restore)\b/,
    /^(npm|pnpm|yarn|bun)\s+(install|add|remove|uninstall|update|ci)\b/,
    /^pip\s+(install|uninstall)\b/,
    /^cargo\s+(install|build)\b/,
    /^go\s+(install|build)\b/,
    /^(make|cmake|gcc|g\+\+|clang|rustc)\b/,
    /^(tar|unzip|gunzip|bunzip2)\b/,
    /^patch\b/,
];

// Redirections that write no file: one descriptor onto another (2>&1, >&2,
// 2>&-) and anything sent to /dev/null, /dev/stdout or /dev/stderr. The
// redirection rules below took `ls -la 2>&1` for a write and asked every time,
// which taught people to "always allow" (Discord: flydreamu2). Each is
// dropped, with the delimiter after it kept, before those rules look.
const HARMLESS_REDIRECT = /(?:\d+|&)?>>?(?:&(?:\d+|-)|\s*\/dev\/(?:null|stdout|stderr))(\s|$|[;|&)])/g;

export function withoutHarmlessRedirects(command: string): string {
    return command.replace(HARMLESS_REDIRECT, ' $1');
}

function mightModifyFilesLocal(command: string): boolean {
    const trimmed = withoutHarmlessRedirects(command.trim().toLowerCase());
    return FILE_MODIFYING_PATTERNS.some(pattern => pattern.test(trimmed));
}

// Patterns that represent file write operations that could be allowed in workspace
const WRITE_OPERATION_PATTERNS = [
    /\s*>\s*/, // output redirection
    /\s*>>\s*/, // append redirection
];

/**
 * Extract write target paths from a command
 * Handles: > file, >> file, sed -i file
 */
function extractWriteTargets(command: string): string[] {
    const targets: string[] = [];

    // Match > or >> followed by file path
    // Supports: > file, > "file with space", > 'file'
    const redirectMatches = command.matchAll(/(?:>>?)\s*["']?([^"'\s|&;><]+)["']?/g);
    for (const match of redirectMatches) {
        if (match[1] && !match[1].startsWith('&')) {
            // Exclude &1, &2 etc (file descriptors)
            targets.push(match[1]);
        }
    }

    // Match sed -i file (last argument after patterns)
    // sed -i 's/foo/bar/' file.txt
    // sed -i.bak 's/foo/bar/' file.txt
    const sedMatch = command.match(/\bsed\s+(?:-[^i\s]*\s+)*-i(?:\.[^\s]*)?\s+(?:["'][^"']*["']\s+)*["']?([^"'\s|&;><]+)["']?\s*$/);
    if (sedMatch?.[1]) {
        targets.push(sedMatch[1]);
    }

    return targets;
}

/**
 * Check if a path is within the workspace
 */
function isPathInWorkspace(targetPath: string, workspaceRoot: string): boolean {
    // Skip paths with variables or special chars that we can't resolve
    if (targetPath.includes('$') || targetPath.includes('~')) {
        return false;
    }

    // Resolve relative paths against workspace root
    const absolutePath = path.isAbsolute(targetPath) ? targetPath : path.resolve(workspaceRoot, targetPath);

    // Normalize paths for comparison
    const normalizedTarget = path.normalize(absolutePath);
    const normalizedWorkspace = path.normalize(workspaceRoot);

    // Check if target is within workspace
    return normalizedTarget.startsWith(normalizedWorkspace + path.sep) || normalizedTarget === normalizedWorkspace;
}

/**
 * Check if all write targets in a command are within the workspace
 */
function areAllWriteTargetsInWorkspace(command: string, workspaceRoot: string, extraRoots: string[] = []): boolean {
    const targets = extractWriteTargets(command);

    // If no targets detected, be conservative
    if (targets.length === 0) {
        return false;
    }

    // A project's additional folders count as its own (projectFolders.ts);
    // relative targets still resolve against the working directory.
    return targets.every(
        target => isPathInWorkspace(target, workspaceRoot) || (path.isAbsolute(target) && extraRoots.some(root => isPathInWorkspace(target, root)))
    );
}

/**
 * Check if a dangerous pattern is a write operation that could be allowed in workspace
 */
function isWriteOperationPattern(pattern: RegExp): boolean {
    return WRITE_OPERATION_PATTERNS.some(wp => wp.source === pattern.source);
}

export function quickLocalAnalysis(command: string, workspaceRoot?: string, extraRoots: string[] = []): BashAnalysisResult | null {
    const trimmedCommand = command.trim();
    // The rules read the command without its harmless redirections; the
    // description keeps the command as written.
    const ruled = withoutHarmlessRedirects(trimmedCommand).trim();

    // Check for safe commands first
    for (const pattern of SAFE_COMMAND_PATTERNS) {
        if (pattern.test(ruled)) {
            // But make sure it doesn't have dangerous patterns
            let hasDangerousPattern = false;
            for (const dangerousPattern of DANGEROUS_COMMAND_PATTERNS) {
                if (dangerousPattern.test(ruled)) {
                    // If workspace is provided and this is a write operation,
                    // check if the target is within workspace
                    if (workspaceRoot && isWriteOperationPattern(dangerousPattern) && areAllWriteTargetsInWorkspace(ruled, workspaceRoot, extraRoots)) {
                        // Write target is in workspace, allow it
                        continue;
                    }
                    hasDangerousPattern = true;
                    break;
                }
            }
            if (!hasDangerousPattern) {
                return {
                    needsPermission: false,
                    description: `Execute: ${trimmedCommand}`,
                    riskLevel: 'safe',
                    mightModifyFiles: false,
                };
            }
        }
    }

    // Check for definitely dangerous commands
    for (const pattern of DANGEROUS_COMMAND_PATTERNS) {
        if (pattern.test(ruled)) {
            // If workspace is provided and this is a write operation,
            // check if the target is within workspace
            if (workspaceRoot && isWriteOperationPattern(pattern) && areAllWriteTargetsInWorkspace(ruled, workspaceRoot, extraRoots)) {
                return {
                    needsPermission: false,
                    description: `Execute: ${trimmedCommand}`,
                    riskLevel: 'low', // Workspace write is low risk
                    mightModifyFiles: true,
                };
            }
            return {
                needsPermission: true,
                description: `Execute: ${trimmedCommand}`,
                riskLevel: 'medium',
                mightModifyFiles: mightModifyFilesLocal(trimmedCommand),
            };
        }
    }

    // Can't determine locally, need AI analysis
    return null;
}

function getBashAnalysisPrompt(language: string): string {
    const languageName = LANGUAGE_NAMES[language] || 'English';
    return `You are a security analyzer for shell commands. Your task is to analyze a bash command and determine:
1. Whether it needs user permission before execution
2. A brief description of what the command does (IMPORTANT: write the description in ${languageName})
3. The risk level of the command
4. Whether the command might modify files in the workspace

Commands that are SAFE and do NOT need permission (return needsPermission: false):
- Read-only commands: ls, pwd, cat, head, tail, less, more, file, stat, wc, du, df, find (without -exec/-delete), locate, which, whereis, type, echo, printf
- Information commands: date, cal, uptime, whoami, id, groups, hostname, uname, env, printenv
- Text processing (read-only): grep, awk, sed (without -i), sort, uniq, cut, tr, diff, comm
- Git read commands: git status, git log, git diff, git branch, git show, git remote -v
- Package info: npm list, pip list, cargo --version, node --version, python --version
- Process info: ps, top (non-interactive), pgrep, jobs

Commands that NEED permission (return needsPermission: true):
- File modification: rm, mv, cp, mkdir, rmdir, touch, chmod, chown, ln
- File editing: sed -i, any editor commands
- Git write commands: git add, git commit, git push, git pull, git checkout, git merge, git rebase
- Package management: npm install, pip install, apt install, brew install, cargo install
- Process control: kill, killall, pkill, nohup, disown
- Network commands: curl (POST/PUT/DELETE), wget, ssh, scp, rsync
- System commands: sudo, su, systemctl, service, mount, umount
- Script execution: bash script.sh, ./script.sh, python script.py, node script.js
- Any command with pipes to write operations
- Any command with output redirection to a file (>, >>); 2>&1, >&2 and >/dev/null write no file and do not count
- Any unknown or complex commands

Commands that MIGHT MODIFY FILES (return mightModifyFiles: true):
- File operations: rm, mv, cp, mkdir, rmdir, touch, chmod, chown, ln
- In-place editing: sed -i, perl -i
- Output redirection to a file: >, >> (not 2>&1, >&2 or >/dev/null)
- Git operations that change working tree: checkout, reset, clean, merge, rebase, cherry-pick, restore, stash pop
- Package managers: npm install, yarn add, pnpm install, pip install, cargo install, go install
- Build tools: make, cmake, gcc, cargo build, go build
- Archive extraction: tar x, unzip, gunzip
- Patch: patch

Respond with JSON only:
{
  "needsPermission": boolean,
  "description": "Brief description of what this command does in ${languageName}",
  "riskLevel": "safe" | "low" | "medium" | "high",
  "mightModifyFiles": boolean
}

Risk levels:
- safe: Read-only, no side effects
- low: Minor changes, easily reversible
- medium: Significant changes, may affect files or system state
- high: Destructive operations, system modifications, network access`;
}

// Timeout for AI analysis (10 seconds)
const AI_ANALYSIS_TIMEOUT_MS = 10000;

/**
 * Analyze a bash command to determine if it needs permission
 * @param command - The bash command to analyze
 * @param workspaceRoot - Optional workspace root path. If provided, write operations
 *                        targeting files within the workspace will be allowed without permission.
 */
export async function analyzeBashCommand(command: string, workspaceRoot?: string, extraRoots: string[] = []): Promise<BashAnalysisResult> {
    console.log('[BashAnalyzer] Analyzing command:', command, 'workspace:', workspaceRoot);

    // First try quick local analysis (no AI call needed)
    const localResult = quickLocalAnalysis(command, workspaceRoot, extraRoots);
    if (localResult) {
        console.log('[BashAnalyzer] Local analysis result:', localResult);
        return localResult;
    }

    console.log('[BashAnalyzer] Local analysis inconclusive, using AI analysis');

    // Get the tool model for AI analysis
    const toolModelResult = await getEffectiveToolModel();
    console.log('[BashAnalyzer] Tool model result:', toolModelResult);

    if (!toolModelResult.model) {
        // No tool model configured, default to requiring permission for safety
        console.warn('[BashAnalyzer] No tool model configured, defaulting to require permission');
        return {
            needsPermission: true,
            description: `Execute command: ${command}`,
            riskLevel: 'medium',
            mightModifyFiles: mightModifyFilesLocal(command),
        };
    }

    const parsedModel = parseModelString(toolModelResult.model);
    if (!parsedModel) {
        console.warn('[BashAnalyzer] Invalid tool model format:', toolModelResult.model);
        return {
            needsPermission: true,
            description: `Execute command: ${command}`,
            riskLevel: 'medium',
            mightModifyFiles: mightModifyFilesLocal(command),
        };
    }

    const { providerId, modelId } = parsedModel;
    console.log('[BashAnalyzer] Using provider:', providerId, 'model:', modelId);

    // Get AI model (handles both database and plugin providers)
    const aiModel = await getAIModelByProviderId(providerId, modelId, { minimalReasoning: true });
    if (!aiModel) {
        console.warn('[BashAnalyzer] Tool model provider not found, disabled, or not authenticated');
        return {
            needsPermission: true,
            description: `Execute command: ${command}`,
            riskLevel: 'medium',
            mightModifyFiles: mightModifyFilesLocal(command),
        };
    }

    try {
        const language = getUserLanguage();
        console.log('[BashAnalyzer] Calling AI model for analysis... (language:', language, ')');

        // Create abort controller for timeout
        const abortController = new AbortController();
        const timeoutId = setTimeout(() => abortController.abort(), AI_ANALYSIS_TIMEOUT_MS);

        try {
            const result = await generateText({
                model: aiModel,
                instructions: getBashAnalysisPrompt(language),
                prompt: `Analyze this bash command: ${command}`,
                abortSignal: abortController.signal,
            });

            clearTimeout(timeoutId);

            // Parse the response
            const responseText = result.text.trim();
            console.log('[BashAnalyzer] AI response:', responseText);
            let parsed: BashAnalysisResult;

            try {
                // Try to extract JSON from the response
                const jsonMatch = responseText.match(/\{[\s\S]*\}/);
                if (jsonMatch) {
                    parsed = JSON.parse(jsonMatch[0]);
                } else {
                    parsed = JSON.parse(responseText);
                }

                // Validate the response
                if (typeof parsed.needsPermission !== 'boolean') {
                    throw new Error('Invalid needsPermission value');
                }
                if (typeof parsed.description !== 'string' || !parsed.description) {
                    parsed.description = `Execute command: ${command}`;
                }
                if (!['safe', 'low', 'medium', 'high'].includes(parsed.riskLevel)) {
                    parsed.riskLevel = 'medium';
                }
                // Default mightModifyFiles based on needsPermission if not provided
                if (typeof parsed.mightModifyFiles !== 'boolean') {
                    parsed.mightModifyFiles = parsed.needsPermission && parsed.riskLevel !== 'safe';
                }

                console.log('[BashAnalyzer] Parsed AI result:', parsed);
                return { ...parsed, byModel: true };
            } catch {
                console.warn('Failed to parse bash analysis response:', responseText);
                return {
                    needsPermission: true,
                    description: `Execute command: ${command}`,
                    riskLevel: 'medium',
                    mightModifyFiles: mightModifyFilesLocal(command),
                };
            }
        } finally {
            clearTimeout(timeoutId);
        }
    } catch (error) {
        console.error('Bash analysis failed:', error);
        // Default to requiring permission on error for safety
        return {
            needsPermission: true,
            description: `Execute command: ${command}`,
            riskLevel: 'medium',
            mightModifyFiles: mightModifyFilesLocal(command),
        };
    }
}
