import { generateText, type LanguageModel } from 'ai';
import { createOpenAI } from '@ai-sdk/openai';
import { createAnthropic } from '@ai-sdk/anthropic';
import { createGoogleGenerativeAI } from '@ai-sdk/google';
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';
import { createAihubmix } from '@aihubmix/ai-sdk-provider';
import { createOpenRouter } from '@openrouter/ai-sdk-provider';
import { createDeepSeek } from '@ai-sdk/deepseek';
import { createAzure } from '@ai-sdk/azure';
import { databaseService, type Provider } from './database-sqlite';
import { getEffectiveToolModel } from './tool-model';
import { parseModelString } from './model-utils';
import { networkFetch } from './network';
import { copilotService, COPILOT_REQUEST_HEADERS } from './copilot-service';

// Check if running on macOS
const isMacOS = process.platform === 'darwin';

// Tool definitions for analysis prompt
const TOOL_DESCRIPTIONS = {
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
    Bash: isMacOS
        ? 'Run shell commands - useful when user asks to run commands, scripts, or system operations. On macOS, can also use osascript to interact with system features like calendar, reminders, emails, notifications, and controlling apps'
        : 'Run shell commands - useful when user asks to run commands, scripts, or system operations',
    BashOutput: 'Get output from running shell commands - useful for checking command results',
    KillShell: 'Terminate running shell commands - useful when user wants to stop a process',

    // Planning & Delegation Tools
    Task: 'Launch sub-agents for complex multi-step tasks - useful for complex operations requiring multiple steps',
    TodoWrite: 'Manage TODO lists - useful when user asks to track tasks or create lists',
    EnterPlanMode: 'Switch to structured planning mode - useful for complex projects requiring planning',
    ExitPlanMode: 'Return from planning mode - used after planning is complete',
    Skill: 'Invoke saved skills or workflows - useful when user references predefined skills',
    SlashCommand: 'Execute custom slash commands - useful when user types slash commands',

    // Memory Tools
    Recall: 'Search and retrieve memories from past conversations - useful when user asks about previous discussions, wants to recall stored information, or when automatically retrieved memories are insufficient',
} as const;

export type AnalyzableToolKey = keyof typeof TOOL_DESCRIPTIONS;

export const ALL_ANALYZABLE_TOOL_KEYS = Object.keys(TOOL_DESCRIPTIONS) as AnalyzableToolKey[];

export interface ToolAnalysisResult {
    tools: AnalyzableToolKey[];
    mcpTools: string[]; // MCP tool IDs in format serverName__toolName
    reasoning?: string;
}

export interface MCPToolInfo {
    id: string; // serverName__toolName
    name: string;
    description: string;
    serverName: string;
}

export interface ContextMessage {
    role: 'user' | 'assistant';
    text: string;
}

export interface ToolAnalysisProgress {
    stage: 'analyzing' | 'selecting' | 'ready';
    message: string;
    selectedTools?: string[]; // Built-in tool keys + MCP tool IDs (serverName__toolName)
}

// macOS-specific guidelines and examples for osascript via Bash
const MACOS_OSASCRIPT_GUIDELINES = isMacOS
    ? `
8. For macOS system interactions (calendar, reminders, emails, notifications, controlling apps, system settings), include Bash to run osascript commands`
    : '';

const MACOS_OSASCRIPT_EXAMPLES = isMacOS
    ? `
- User asks "Create a reminder for tomorrow at 9am": {"tools": ["Bash"], "reasoning": "Creating reminders on macOS requires osascript via Bash"}
- User asks "Check my unread emails": {"tools": ["Bash"], "reasoning": "Accessing Mail.app on macOS requires osascript via Bash"}
- User asks "Send an email to John": {"tools": ["Bash"], "reasoning": "Sending emails via Mail.app on macOS requires osascript via Bash"}
- User asks "Add a meeting to my calendar next Monday": {"tools": ["Bash"], "reasoning": "Creating calendar events on macOS requires osascript via Bash"}
- User asks "Show me a notification": {"tools": ["Bash"], "reasoning": "System notifications on macOS require osascript via Bash"}
- User asks "Open Finder and go to Downloads": {"tools": ["Bash"], "reasoning": "Controlling Finder on macOS requires osascript via Bash"}
- User asks "What's my battery level?": {"tools": ["Bash"], "reasoning": "Getting system info on macOS requires osascript via Bash"}
- User asks "Set the volume to 50%": {"tools": ["Bash"], "reasoning": "Controlling system volume on macOS requires osascript via Bash"}
- User asks "Pause my music": {"tools": ["Bash"], "reasoning": "Controlling Music.app on macOS requires osascript via Bash"}
- User asks "What should I do today?" or "What's on my schedule?": {"tools": ["Bash"], "reasoning": "Checking calendar events and reminders on macOS requires osascript via Bash to query Calendar.app and Reminders.app"}
- User asks "Do I have any tasks?" or "What do I need to do?": {"tools": ["Bash"], "reasoning": "Querying to-do items and reminders on macOS requires osascript via Bash"}
- User asks "What meetings do I have this week?": {"tools": ["Bash"], "reasoning": "Querying calendar events on macOS requires osascript via Bash"}
- User asks "Am I free tomorrow afternoon?": {"tools": ["Bash"], "reasoning": "Checking calendar availability on macOS requires osascript via Bash"}`
    : '';

async function getAIModel(provider: Provider, modelId: string) {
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
            // GitHub Copilot uses OpenAI-compatible API with dynamic token
            const copilotToken = await copilotService.getToken();
            const copilot = createOpenAICompatible({
                name: 'github-copilot',
                apiKey: copilotToken.token,
                baseURL: 'https://api.githubcopilot.com',
                headers: COPILOT_REQUEST_HEADERS,
                fetch: networkFetch,
            });
            return copilot(modelId);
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

function buildToolAnalysisPrompt(mcpTools?: MCPToolInfo[]): string {
    const toolDescriptions = Object.entries(TOOL_DESCRIPTIONS)
        .map(([name, desc]) => `- ${name}: ${desc}`)
        .join('\n');

    // Add MCP tools section if available
    let mcpToolsSection = '';
    if (mcpTools && mcpTools.length > 0) {
        const mcpDescriptions = mcpTools.map(tool => `- ${tool.id}: [MCP:${tool.serverName}] ${tool.description || tool.name}`).join('\n');
        mcpToolsSection = `

MCP (Model Context Protocol) Tools - External tools from connected servers:
${mcpDescriptions}`;
    }

    return `You are a tool selection assistant. Your task is to analyze the user's message and determine which tools would be helpful for the AI assistant to complete the user's request.

Available built-in tools:
${toolDescriptions}${mcpToolsSection}

Based on the user's message, select the tools that are most likely to be needed. Return your response as a JSON object with:
- "tools": an array of tool names that should be enabled (can include both built-in tools and MCP tool IDs)
- "reasoning": a brief explanation of why these tools were selected (optional)

Guidelines:
1. Only select tools that are clearly relevant to the user's request
2. For simple chat/questions that don't require external actions, return an empty array
3. For code-related tasks, include Read, Edit, Write, Grep, Glob as appropriate
4. IMPORTANT: For ANY web/internet-related tasks (research, current information, URLs, etc.), you MUST include BOTH WebSearch AND WebFetch together - never just one of them
5. For command execution, include Bash
6. For complex multi-step tasks, consider Task and TodoWrite
7. Be conservative - only include tools that are likely needed
8. For questions about past conversations, user preferences, or stored knowledge, include Recall
9. For MCP tools, use the full tool ID (e.g., "serverName__toolName") when selecting them${MACOS_OSASCRIPT_GUIDELINES}

Example responses:
- User asks "What is the weather today?": {"tools": ["WebSearch", "WebFetch"], "reasoning": "Web tools needed for current information - both WebSearch and WebFetch are required for web tasks"}
- User asks "Read my package.json": {"tools": ["Read"], "reasoning": "File reading required"}
- User asks "Hello, how are you?": {"tools": [], "reasoning": "Simple conversation, no tools needed"}
- User asks "Fix the bug in src/app.ts": {"tools": ["Read", "Edit", "Grep"], "reasoning": "Code reading and editing required"}
- User asks "Summarize this article: https://example.com": {"tools": ["WebSearch", "WebFetch"], "reasoning": "URL provided - both WebSearch and WebFetch are required for web tasks"}
- User asks "What did we discuss about the API design?": {"tools": ["Recall"], "reasoning": "User asking about past conversations requires memory retrieval"}
- User asks "Do you remember my preferences for code style?": {"tools": ["Recall"], "reasoning": "User asking about stored preferences requires memory retrieval"}
- User asks "What was the solution we came up with last time?": {"tools": ["Recall"], "reasoning": "User referencing past discussions requires memory retrieval"}${MACOS_OSASCRIPT_EXAMPLES}`;
}

export async function analyzeToolsForMessage(
    userMessage: string,
    onProgress?: (progress: ToolAnalysisProgress) => void,
    contextMessages?: ContextMessage[],
    mcpTools?: MCPToolInfo[]
): Promise<ToolAnalysisResult> {
    // Get the tool model
    const toolModelResult = getEffectiveToolModel();
    if (!toolModelResult.model) {
        console.warn('No tool model configured, returning empty tools');
        return { tools: [], mcpTools: [], reasoning: 'No tool model configured' };
    }

    const parsedModel = parseModelString(toolModelResult.model);
    if (!parsedModel) {
        console.warn('Invalid tool model format:', toolModelResult.model);
        return { tools: [], mcpTools: [], reasoning: 'Invalid tool model format' };
    }

    const { providerId, modelId } = parsedModel;
    const provider = databaseService.getProviderById(providerId);
    if (!provider || !provider.enabled) {
        console.warn('Tool model provider not found or disabled');
        return { tools: [], mcpTools: [], reasoning: 'Tool model provider not available' };
    }

    // Report analyzing stage
    onProgress?.({
        stage: 'analyzing',
        message: 'Analyzing your request...',
    });

    // Build MCP tool ID set for validation
    const mcpToolIdSet = new Set(mcpTools?.map(t => t.id) || []);

    try {
        // Type assertion needed for providers that haven't upgraded to AI SDK v3 types yet
        const aiModel = (await getAIModel(provider, modelId)) as LanguageModel;

        // Build dynamic system prompt with MCP tools
        const systemPrompt = buildToolAnalysisPrompt(mcpTools);

        // Build prompt with context if available
        let prompt: string;
        if (contextMessages && contextMessages.length > 0) {
            const contextStr = contextMessages.map(m => `${m.role}: ${m.text}`).join('\n\n');
            prompt = `Previous conversation context:
${contextStr}

Current user message: "${userMessage}"

Analyze the current user message (considering the conversation context) and return the appropriate tools as JSON.`;
        } else {
            prompt = `User message: "${userMessage}"

Analyze this message and return the appropriate tools as JSON.`;
        }

        const result = await generateText({
            model: aiModel,
            system: systemPrompt,
            prompt,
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
            return { tools: [], mcpTools: [], reasoning: 'Failed to parse response' };
        }

        // Validate and filter tools - separate built-in from MCP tools
        const allTools = parsed.tools || [];
        const validBuiltInTools = allTools.filter((tool): tool is AnalyzableToolKey => tool in TOOL_DESCRIPTIONS);
        const validMcpTools = allTools.filter(tool => mcpToolIdSet.has(tool));

        // Ensure WebSearch and WebFetch are always paired together
        const hasWebSearch = validBuiltInTools.includes('WebSearch');
        const hasWebFetch = validBuiltInTools.includes('WebFetch');
        if (hasWebSearch && !hasWebFetch) {
            validBuiltInTools.push('WebFetch');
        } else if (hasWebFetch && !hasWebSearch) {
            validBuiltInTools.push('WebSearch');
        }

        // Ensure BashOutput always has Bash (BashOutput needs Bash to start background commands)
        const hasBashOutput = validBuiltInTools.includes('BashOutput');
        const hasBash = validBuiltInTools.includes('Bash');
        if (hasBashOutput && !hasBash) {
            validBuiltInTools.push('Bash');
        }

        const totalToolCount = validBuiltInTools.length + validMcpTools.length;

        // Report ready stage with selected tools (both built-in and MCP)
        onProgress?.({
            stage: 'ready',
            message: totalToolCount > 0 ? `Selected ${totalToolCount} tool${totalToolCount > 1 ? 's' : ''}` : 'No tools needed',
            selectedTools: [...validBuiltInTools, ...validMcpTools],
        });

        return {
            tools: validBuiltInTools,
            mcpTools: validMcpTools,
            reasoning: parsed.reasoning,
        };
    } catch (error) {
        console.error('Tool analysis failed:', error);
        return { tools: [], mcpTools: [], reasoning: 'Analysis failed' };
    }
}
