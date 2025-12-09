import { generateText } from 'ai';
import { createOpenAI } from '@ai-sdk/openai';
import { createAnthropic } from '@ai-sdk/anthropic';
import { createGoogleGenerativeAI } from '@ai-sdk/google';
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';
import { createOpenRouter } from '@openrouter/ai-sdk-provider';
import { createDeepSeek } from '@ai-sdk/deepseek';
import { databaseService, type Provider } from './database-sqlite';
import { getEffectiveToolModel } from './tool-model';
import { parseModelString } from './model-utils';
import { networkFetch } from './network';

// Check if running on macOS
const isMacOS = process.platform === 'darwin';

// Tool definitions for analysis prompt
const BASE_TOOL_DESCRIPTIONS = {
    // Web & Research Tools
    WebFetch: 'Fetch the raw contents of a URL - useful when user mentions URLs or asks to read web pages',
    WebSearch: 'Search the web for information - useful when user asks questions that require up-to-date information or research',

    // Workspace & Files Tools
    Glob: 'Find files matching glob patterns - useful when user mentions file patterns or asks to find files',
    Grep: 'Search file contents with ripgrep - useful when user asks to search for text in files',
    Read: 'Read file contents - useful when user mentions specific files or asks about file content',
    Edit: 'Modify files using structured patches - useful when user asks to modify or edit code/files',
    Write: 'Create or overwrite files - useful when user asks to create new files',
    NotebookEdit: 'Edit Jupyter notebook cells - useful when working with .ipynb files',

    // Shell & Processes Tools
    Bash: 'Run shell commands - useful when user asks to run commands, scripts, or system operations',
    BashOutput: 'Get output from running shell commands - useful for checking command results',
    KillShell: 'Terminate running shell commands - useful when user wants to stop a process',

    // Planning & Delegation Tools
    Task: 'Launch sub-agents for complex multi-step tasks - useful for complex operations requiring multiple steps',
    TodoWrite: 'Manage TODO lists - useful when user asks to track tasks or create lists',
    EnterPlanMode: 'Switch to structured planning mode - useful for complex projects requiring planning',
    ExitPlanMode: 'Return from planning mode - used after planning is complete',
    Skill: 'Invoke saved skills or workflows - useful when user references predefined skills',
    SlashCommand: 'Execute custom slash commands - useful when user types slash commands',
} as const;

// macOS-specific tools
const MACOS_TOOL_DESCRIPTIONS = {
    AppleScript:
        'Execute AppleScript on macOS to interact with system features and apps - useful for calendar events, reminders, emails, notifications, controlling apps, and system automation',
} as const;

// All possible tool keys (union of base and macOS tools)
type BaseToolKey = keyof typeof BASE_TOOL_DESCRIPTIONS;
type MacOSToolKey = keyof typeof MACOS_TOOL_DESCRIPTIONS;
export type AnalyzableToolKey = BaseToolKey | MacOSToolKey;

// Combine tools based on platform
const TOOL_DESCRIPTIONS: Record<string, string> = isMacOS ? { ...BASE_TOOL_DESCRIPTIONS, ...MACOS_TOOL_DESCRIPTIONS } : { ...BASE_TOOL_DESCRIPTIONS };

export const ALL_ANALYZABLE_TOOL_KEYS = Object.keys(TOOL_DESCRIPTIONS) as AnalyzableToolKey[];

export interface ToolAnalysisResult {
    tools: AnalyzableToolKey[];
    reasoning?: string;
}

export interface ToolAnalysisProgress {
    stage: 'analyzing' | 'selecting' | 'ready';
    message: string;
    selectedTools?: AnalyzableToolKey[];
}

// AppleScript-specific guidelines and examples (only included on macOS)
const APPLESCRIPT_GUIDELINES = isMacOS
    ? `
8. For macOS system interactions (calendar, reminders, emails, notifications, controlling apps, system settings), include AppleScript`
    : '';

const APPLESCRIPT_EXAMPLES = isMacOS
    ? `
- User asks "Create a reminder for tomorrow at 9am": {"tools": ["AppleScript"], "reasoning": "Creating reminders requires AppleScript on macOS"}
- User asks "Check my unread emails": {"tools": ["AppleScript"], "reasoning": "Accessing Mail.app requires AppleScript"}
- User asks "Send an email to John": {"tools": ["AppleScript"], "reasoning": "Sending emails via Mail.app requires AppleScript"}
- User asks "Add a meeting to my calendar next Monday": {"tools": ["AppleScript"], "reasoning": "Creating calendar events requires AppleScript"}
- User asks "Show me a notification": {"tools": ["AppleScript"], "reasoning": "System notifications require AppleScript"}
- User asks "Open Finder and go to Downloads": {"tools": ["AppleScript"], "reasoning": "Controlling Finder requires AppleScript"}
- User asks "What's my battery level?": {"tools": ["AppleScript"], "reasoning": "Getting system info requires AppleScript"}
- User asks "Set the volume to 50%": {"tools": ["AppleScript"], "reasoning": "Controlling system volume requires AppleScript"}
- User asks "Pause my music": {"tools": ["AppleScript"], "reasoning": "Controlling Music.app requires AppleScript"}`
    : '';

const TOOL_ANALYSIS_PROMPT = `You are a tool selection assistant. Your task is to analyze the user's message and determine which tools would be helpful for the AI assistant to complete the user's request.

Available tools:
${Object.entries(TOOL_DESCRIPTIONS)
    .map(([name, desc]) => `- ${name}: ${desc}`)
    .join('\n')}

Based on the user's message, select the tools that are most likely to be needed. Return your response as a JSON object with:
- "tools": an array of tool names that should be enabled
- "reasoning": a brief explanation of why these tools were selected (optional)

Guidelines:
1. Only select tools that are clearly relevant to the user's request
2. For simple chat/questions that don't require external actions, return an empty array
3. For code-related tasks, include Read, Edit, Write, Grep, Glob as appropriate
4. IMPORTANT: For ANY web/internet-related tasks (research, current information, URLs, etc.), you MUST include BOTH WebSearch AND WebFetch together - never just one of them
5. For command execution, include Bash
6. For complex multi-step tasks, consider Task and TodoWrite
7. Be conservative - only include tools that are likely needed${APPLESCRIPT_GUIDELINES}

Example responses:
- User asks "What is the weather today?": {"tools": ["WebSearch", "WebFetch"], "reasoning": "Web tools needed for current information - both WebSearch and WebFetch are required for web tasks"}
- User asks "Read my package.json": {"tools": ["Read"], "reasoning": "File reading required"}
- User asks "Hello, how are you?": {"tools": [], "reasoning": "Simple conversation, no tools needed"}
- User asks "Fix the bug in src/app.ts": {"tools": ["Read", "Edit", "Grep"], "reasoning": "Code reading and editing required"}
- User asks "Summarize this article: https://example.com": {"tools": ["WebSearch", "WebFetch"], "reasoning": "URL provided - both WebSearch and WebFetch are required for web tasks"}${APPLESCRIPT_EXAMPLES}`;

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

export async function analyzeToolsForMessage(userMessage: string, onProgress?: (progress: ToolAnalysisProgress) => void): Promise<ToolAnalysisResult> {
    // Get the tool model
    const toolModelResult = getEffectiveToolModel();
    if (!toolModelResult.model) {
        console.warn('No tool model configured, returning empty tools');
        return { tools: [], reasoning: 'No tool model configured' };
    }

    const parsedModel = parseModelString(toolModelResult.model);
    if (!parsedModel) {
        console.warn('Invalid tool model format:', toolModelResult.model);
        return { tools: [], reasoning: 'Invalid tool model format' };
    }

    const { providerId, modelId } = parsedModel;
    const provider = databaseService.getProviderById(providerId);
    if (!provider || !provider.enabled) {
        console.warn('Tool model provider not found or disabled');
        return { tools: [], reasoning: 'Tool model provider not available' };
    }

    // Report analyzing stage
    onProgress?.({
        stage: 'analyzing',
        message: 'Analyzing your request...',
    });

    try {
        const aiModel = getAIModel(provider, modelId);

        const result = await generateText({
            model: aiModel,
            system: TOOL_ANALYSIS_PROMPT,
            prompt: `User message: "${userMessage}"

Analyze this message and return the appropriate tools as JSON.`,
        });

        // Report selecting stage
        onProgress?.({
            stage: 'selecting',
            message: 'Selecting tools...',
        });

        // Parse the response
        const responseText = result.text.trim();
        let parsed: { tools?: string[]; reasoning?: string };

        try {
            // Try to extract JSON from the response
            const jsonMatch = responseText.match(/\{[\s\S]*\}/);
            if (jsonMatch) {
                parsed = JSON.parse(jsonMatch[0]);
            } else {
                parsed = JSON.parse(responseText);
            }
        } catch {
            console.warn('Failed to parse tool analysis response:', responseText);
            return { tools: [], reasoning: 'Failed to parse response' };
        }

        // Validate and filter tools
        const validTools = (parsed.tools || []).filter((tool): tool is AnalyzableToolKey => tool in TOOL_DESCRIPTIONS);

        // Ensure WebSearch and WebFetch are always paired together
        const hasWebSearch = validTools.includes('WebSearch');
        const hasWebFetch = validTools.includes('WebFetch');
        if (hasWebSearch && !hasWebFetch) {
            validTools.push('WebFetch');
        } else if (hasWebFetch && !hasWebSearch) {
            validTools.push('WebSearch');
        }

        // Report ready stage with selected tools
        onProgress?.({
            stage: 'ready',
            message: validTools.length > 0 ? `Selected ${validTools.length} tool${validTools.length > 1 ? 's' : ''}` : 'No tools needed',
            selectedTools: validTools,
        });

        return {
            tools: validTools,
            reasoning: parsed.reasoning,
        };
    } catch (error) {
        console.error('Tool analysis failed:', error);
        return { tools: [], reasoning: 'Analysis failed' };
    }
}
