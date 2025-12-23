import { generateText, type LanguageModel } from 'ai';
import { createOpenAI } from '@ai-sdk/openai';
import { createAnthropic } from '@ai-sdk/anthropic';
import { createGoogleGenerativeAI } from '@ai-sdk/google';
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';
import { createAihubmix } from '@aihubmix/ai-sdk-provider';
import { createOpenRouter } from '@openrouter/ai-sdk-provider';
import { createDeepSeek } from '@ai-sdk/deepseek';
import { createAzure } from '@ai-sdk/azure';
import { databaseService, type Provider } from '../database-sqlite';
import { getEffectiveToolModel } from '../tool-model';
import { parseModelString } from '../model-utils';
import { networkFetch } from '../network';

export interface BashAnalysisResult {
    needsPermission: boolean;
    description: string;
    riskLevel: 'safe' | 'low' | 'medium' | 'high';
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

function quickLocalAnalysis(command: string): BashAnalysisResult | null {
    const trimmedCommand = command.trim();

    // Check for safe commands first
    for (const pattern of SAFE_COMMAND_PATTERNS) {
        if (pattern.test(trimmedCommand)) {
            // But make sure it doesn't have dangerous patterns
            let hasDangerousPattern = false;
            for (const dangerousPattern of DANGEROUS_COMMAND_PATTERNS) {
                if (dangerousPattern.test(trimmedCommand)) {
                    hasDangerousPattern = true;
                    break;
                }
            }
            if (!hasDangerousPattern) {
                return {
                    needsPermission: false,
                    description: `Execute: ${trimmedCommand}`,
                    riskLevel: 'safe',
                };
            }
        }
    }

    // Check for definitely dangerous commands
    for (const pattern of DANGEROUS_COMMAND_PATTERNS) {
        if (pattern.test(trimmedCommand)) {
            return {
                needsPermission: true,
                description: `Execute: ${trimmedCommand}`,
                riskLevel: 'medium',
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
- Any command with output redirection (>, >>)
- Any unknown or complex commands

Respond with JSON only:
{
  "needsPermission": boolean,
  "description": "Brief description of what this command does in ${languageName}",
  "riskLevel": "safe" | "low" | "medium" | "high"
}

Risk levels:
- safe: Read-only, no side effects
- low: Minor changes, easily reversible
- medium: Significant changes, may affect files or system state
- high: Destructive operations, system modifications, network access`;
}

function getAIModel(provider: Provider, modelId: string) {
    switch (provider.type) {
        case 'openai': {
            const openai = createOpenAI({
                apiKey: provider.apiKey,
                baseURL: provider.baseURL || undefined,
                fetch: networkFetch,
            });
            return openai(modelId);
        }
        case 'anthropic': {
            const anthropic = createAnthropic({
                apiKey: provider.apiKey,
                baseURL: provider.baseURL || undefined,
                fetch: networkFetch,
            });
            return anthropic(modelId);
        }
        case 'google': {
            const google = createGoogleGenerativeAI({
                apiKey: provider.apiKey,
                baseURL: provider.baseURL || undefined,
                fetch: networkFetch,
            });
            return google(modelId);
        }
        case 'openrouter': {
            const openrouter = createOpenRouter({
                apiKey: provider.apiKey,
                baseURL: provider.baseURL || undefined,
                fetch: networkFetch,
            });
            return openrouter(modelId);
        }
        case 'deepseek': {
            const deepseek = createDeepSeek({
                apiKey: provider.apiKey,
                baseURL: provider.baseURL || undefined,
                fetch: networkFetch,
            });
            return deepseek(modelId);
        }
        case 'aihubmix': {
            // Custom fetch wrapper to add APP-Code header
            const aihubmixFetch: typeof fetch = (input, init) => {
                const headers = new Headers(init?.headers);
                headers.set('APP-Code', 'OJQA1051');
                return networkFetch(input, { ...init, headers });
            };
            const aihubmix = createAihubmix({
                apiKey: provider.apiKey,
                fetch: aihubmixFetch,
            });
            return aihubmix(modelId);
        }
        case 'azure': {
            if (!provider.baseURL) {
                throw new Error('Base URL (Azure resource endpoint) is required for Azure provider');
            }
            const azure = createAzure({
                resourceName: provider.baseURL.replace(/^https?:\/\//, '').replace(/\.openai\.azure\.com.*$/, ''),
                apiKey: provider.apiKey,
                apiVersion: provider.isResponseAPI ? undefined : provider.apiVersion || '2024-08-01-preview',
                useDeploymentBasedUrls: !provider.isResponseAPI,
                fetch: networkFetch,
            });
            return azure(modelId);
        }
        case 'copilot': {
            // GitHub Copilot is not supported for bash analysis
            throw new Error('Copilot provider is not supported for bash analysis. Please use a different provider.');
        }
        case 'custom': {
            const openai = createOpenAICompatible({
                name: provider.name,
                apiKey: provider.apiKey,
                baseURL: provider.baseURL!,
                fetch: networkFetch,
            });
            return openai(modelId);
        }
        default:
            throw new Error(`Unsupported provider type: ${provider.type}`);
    }
}

// Timeout for AI analysis (10 seconds)
const AI_ANALYSIS_TIMEOUT_MS = 10000;

/**
 * Analyze a bash command to determine if it needs permission
 */
export async function analyzeBashCommand(command: string): Promise<BashAnalysisResult> {
    console.log('[BashAnalyzer] Analyzing command:', command);

    // First try quick local analysis (no AI call needed)
    const localResult = quickLocalAnalysis(command);
    if (localResult) {
        console.log('[BashAnalyzer] Local analysis result:', localResult);
        return localResult;
    }

    console.log('[BashAnalyzer] Local analysis inconclusive, using AI analysis');

    // Get the tool model for AI analysis
    const toolModelResult = getEffectiveToolModel();
    console.log('[BashAnalyzer] Tool model result:', toolModelResult);

    if (!toolModelResult.model) {
        // No tool model configured, default to requiring permission for safety
        console.warn('[BashAnalyzer] No tool model configured, defaulting to require permission');
        return {
            needsPermission: true,
            description: `Execute command: ${command}`,
            riskLevel: 'medium',
        };
    }

    const parsedModel = parseModelString(toolModelResult.model);
    if (!parsedModel) {
        console.warn('[BashAnalyzer] Invalid tool model format:', toolModelResult.model);
        return {
            needsPermission: true,
            description: `Execute command: ${command}`,
            riskLevel: 'medium',
        };
    }

    const { providerId, modelId } = parsedModel;
    console.log('[BashAnalyzer] Using provider:', providerId, 'model:', modelId);

    const provider = databaseService.getProviderById(providerId);
    if (!provider || !provider.enabled) {
        console.warn('[BashAnalyzer] Tool model provider not found or disabled');
        return {
            needsPermission: true,
            description: `Execute command: ${command}`,
            riskLevel: 'medium',
        };
    }

    console.log('[BashAnalyzer] Provider found:', provider.name, 'type:', provider.type);

    try {
        // Type assertion needed for providers that haven't upgraded to AI SDK v3 types yet
        const aiModel = getAIModel(provider, modelId) as LanguageModel;
        const language = getUserLanguage();
        console.log('[BashAnalyzer] Calling AI model for analysis... (language:', language, ')');

        // Create abort controller for timeout
        const abortController = new AbortController();
        const timeoutId = setTimeout(() => abortController.abort(), AI_ANALYSIS_TIMEOUT_MS);

        try {
            const result = await generateText({
                model: aiModel,
                system: getBashAnalysisPrompt(language),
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

                console.log('[BashAnalyzer] Parsed AI result:', parsed);
                return parsed;
            } catch {
                console.warn('Failed to parse bash analysis response:', responseText);
                return {
                    needsPermission: true,
                    description: `Execute command: ${command}`,
                    riskLevel: 'medium',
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
        };
    }
}
