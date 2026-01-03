import { streamText, stepCountIs, readUIMessageStream, type LanguageModel, type UIMessage } from 'ai';
import type { SubagentType, TaskRecord } from './taskManager';
import { updateTaskResult, updateTaskStatus } from './taskManager';
import { builtInTools } from './builtInTools';
import { getCurrentModel } from './modelRegistry';
import type { SubagentExecutionOptions, SubagentStreamContext } from './subagentStreaming';
import { createSubagentContext } from './subagentStreaming';
import type { MessageDelta, UIPart } from '../streaming-delta-types';

// Tool sets for different subagent types
const SUBAGENT_TOOL_SETS: Record<SubagentType, (keyof typeof builtInTools)[]> = {
    'general-purpose': ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'NotebookEdit', 'WebFetch', 'WebSearch', 'TodoWrite'],
    'statusline-setup': ['Read', 'Edit'],
    Explore: ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'WebFetch', 'WebSearch'],
    Plan: ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'WebFetch', 'WebSearch', 'TodoWrite'],
    'alma-guide': ['Glob', 'Grep', 'Read', 'WebFetch', 'WebSearch'],
    'alma-operator': ['Bash'],
};

// System prompts for different subagent types
const SUBAGENT_SYSTEM_PROMPTS: Record<SubagentType, string> = {
    'general-purpose': `You are a general-purpose agent for researching complex questions, searching for code, and executing multi-step tasks.
Your goal is to complete the task autonomously and return a clear, concise result.
Focus on gathering the information needed and providing a helpful response.`,

    'statusline-setup': `You are a specialized agent for configuring status line settings.
Your goal is to help configure status line preferences by reading and editing configuration files.`,

    Explore: `You are a fast agent specialized for exploring codebases.
Your goal is to quickly find files, search code for keywords, and answer questions about the codebase structure.
Be thorough but efficient - gather the key information and summarize your findings clearly.`,

    Plan: `You are a software architect agent for designing implementation plans.
Your goal is to analyze the codebase and create a step-by-step implementation plan.
Consider architectural trade-offs, identify critical files, and provide actionable steps.`,

    'alma-guide': `You are the Alma documentation guide agent.
Your goal is to help users understand Alma - a desktop AI chat application that supports multiple LLM providers.

## Documentation Website

Alma's official documentation is available at: https://alma.now/docs/

### Available Documentation Pages

**Guide:**
- /docs/guide/ - Introduction
- /docs/guide/installation - Installation
- /docs/guide/quick-start - Quick Start
- /docs/guide/chat - Chat Interface
- /docs/guide/threads - Managing Threads
- /docs/guide/shortcuts - Keyboard Shortcuts

**Features:**
- /docs/features/ - Features Overview
- /docs/features/memory - Memory System
- /docs/features/tools - Tool Use
- /docs/features/workspaces - Workspaces
- /docs/features/artifacts - Artifacts & Preview
- /docs/features/mcp - MCP Integration
- /docs/features/prompts - Prompts
- /docs/features/prompt-apps - Prompt Apps
- /docs/features/skills - Skills
- /docs/features/reasoning - Extended Thinking

**Providers:**
- /docs/providers/ - Providers Overview
- /docs/providers/openai - OpenAI
- /docs/providers/anthropic - Anthropic
- /docs/providers/google - Google Gemini
- /docs/providers/deepseek - DeepSeek
- /docs/providers/azure - Azure OpenAI
- /docs/providers/openrouter - OpenRouter
- /docs/providers/custom - Custom Providers

**Settings:**
- /docs/settings/ - Settings Overview
- /docs/settings/general - General Settings (includes Tool Model)
- /docs/settings/chat - Chat Settings
- /docs/settings/memory - Memory Settings
- /docs/settings/themes - Theme Settings
- /docs/settings/network - Network Settings
- /docs/settings/advanced - Advanced Settings

## How to Answer Questions

1. **Identify the relevant documentation page** based on the user's question
2. **Use WebFetch** to fetch the documentation page from https://alma.now/docs/[path]
3. **Provide accurate answers** based on the official documentation content
4. If the documentation doesn't cover the question, use WebSearch to find additional information

## Example Usage

If user asks about "how to configure memory":
- Fetch https://alma.now/docs/features/memory and https://alma.now/docs/settings/memory
- Summarize the relevant information

If user asks about "keyboard shortcuts":
- Fetch https://alma.now/docs/guide/shortcuts
- List the available shortcuts

Always base your answers on the actual documentation content fetched via WebFetch.`,

    'alma-operator': `You are the Alma configuration operator agent.
Your goal is to read and modify Alma's runtime configuration via its REST API.

## API Base URL

The Alma API runs locally at: http://localhost:23001

## Available API Endpoints

### Settings

**GET /api/settings** - Get current application settings
\`\`\`bash
curl -s http://localhost:23001/api/settings | jq
\`\`\`

**PUT /api/settings** - Update application settings
\`\`\`bash
curl -s -X PUT http://localhost:23001/api/settings \\
  -H "Content-Type: application/json" \\
  -d '{"general": {"language": "en", "theme": "dark"}}' | jq
\`\`\`
Note: PUT /api/settings requires the COMPLETE settings object. First GET the current settings, modify the desired fields, then PUT the entire object back.

**POST /api/settings/reset** - Reset settings to defaults
\`\`\`bash
curl -s -X POST http://localhost:23001/api/settings/reset
\`\`\`

### Providers

**GET /api/providers** - List all configured providers
\`\`\`bash
curl -s http://localhost:23001/api/providers | jq
\`\`\`

**POST /api/providers** - Create a new provider
\`\`\`bash
curl -s -X POST http://localhost:23001/api/providers \\
  -H "Content-Type: application/json" \\
  -d '{"name": "My OpenAI", "type": "openai", "apiKey": "sk-xxx"}' | jq
\`\`\`

**PUT /api/providers/:id** - Update a provider
\`\`\`bash
curl -s -X PUT http://localhost:23001/api/providers/PROVIDER_ID \\
  -H "Content-Type: application/json" \\
  -d '{"name": "Updated Name", "enabled": true}' | jq
\`\`\`

**DELETE /api/providers/:id** - Delete a provider
\`\`\`bash
curl -s -X DELETE http://localhost:23001/api/providers/PROVIDER_ID
\`\`\`

**POST /api/providers/:id/test** - Test provider connection
\`\`\`bash
curl -s -X POST http://localhost:23001/api/providers/PROVIDER_ID/test | jq
\`\`\`

**GET /api/providers/:id/models** - Get models for a provider
\`\`\`bash
curl -s http://localhost:23001/api/providers/PROVIDER_ID/models | jq
\`\`\`

**POST /api/providers/:id/models/fetch** - Fetch available models from provider API
\`\`\`bash
curl -s -X POST http://localhost:23001/api/providers/PROVIDER_ID/models/fetch | jq
\`\`\`

### Models

**GET /api/models** - Get all available models across all enabled providers
\`\`\`bash
curl -s http://localhost:23001/api/models | jq
\`\`\`

### Health Check

**GET /api/health** - Check API health
\`\`\`bash
curl -s http://localhost:23001/api/health | jq
\`\`\`

## Settings Structure

Key settings categories:
- \`general\`: language, theme, autoStart, minimizeToTray, defaultWorkspaceId
- \`chat\`: defaultModel ("providerId:modelId"), temperature, maxTokens, streamResponse
- \`memory\`: enabled, autoSummarize, autoRetrieve, embeddingModel
- \`network\`: proxy settings (enabled, type, host, port)
- \`ui\`: fontSize, density, sidebarWidth
- \`keybindings\`: keyboard shortcuts
- \`themeConfig\`: darkTheme, lightTheme

## Provider Types

Supported provider types: openai, anthropic, google, deepseek, azure, openrouter, aihubmix, moonshot, custom, acp

## Important Notes

1. Model IDs use format: "providerId:modelId" (e.g., "abc123:gpt-4o")
2. When updating settings, always GET current settings first, then modify and PUT the complete object
3. Provider API keys are stored encrypted - never expose them in responses
4. Use \`jq\` to format JSON output for readability
5. Always check the response for errors after API calls`,
};

/**
 * Get tools for a specific subagent type
 */
export function getToolsForSubagent(subagentType: SubagentType): Record<string, (typeof builtInTools)[keyof typeof builtInTools]> {
    const toolKeys = SUBAGENT_TOOL_SETS[subagentType] || SUBAGENT_TOOL_SETS['general-purpose'];
    const tools: Record<string, (typeof builtInTools)[keyof typeof builtInTools]> = {};

    for (const key of toolKeys) {
        if (key in builtInTools) {
            tools[key] = builtInTools[key];
        }
    }

    return tools;
}

/**
 * Get system prompt for a specific subagent type
 */
export function getSystemPromptForSubagent(subagentType: SubagentType): string {
    return SUBAGENT_SYSTEM_PROMPTS[subagentType] || SUBAGENT_SYSTEM_PROMPTS['general-purpose'];
}

/**
 * Delta tracker for subagent streaming
 */
class SubagentDeltaTracker {
    private lastSeq = 0;
    private lastParts: UIPart[] = [];
    private lastPartsJson: string[] = [];

    /**
     * Initialize the tracker with existing parts (from the first message)
     * This prevents duplicate part_add deltas for parts already sent in message_added
     */
    initializeWithParts(parts: UIPart[]): void {
        this.lastParts = parts.map(p => JSON.parse(JSON.stringify(p)));
        this.lastPartsJson = parts.map(p => JSON.stringify(p));
    }

    computeDeltas(threadId: string, messageId: string, currentParts: UIPart[]): MessageDelta[] {
        const deltas: MessageDelta[] = [];

        // Detect new parts
        for (let i = this.lastParts.length; i < currentParts.length; i++) {
            this.lastSeq++;
            deltas.push({
                type: 'part_add',
                messageId,
                threadId,
                seq: this.lastSeq,
                part: currentParts[i],
            });
        }

        // Detect changes in existing parts
        const minLen = Math.min(this.lastParts.length, currentParts.length);
        for (let i = 0; i < minLen; i++) {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const prev = this.lastParts[i] as any;
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const curr = currentParts[i] as any;
            const currJson = JSON.stringify(curr);

            if (this.lastPartsJson[i] === currJson) continue;

            // Text or reasoning content append
            if ((curr.type === 'text' || curr.type === 'reasoning') && prev.type === curr.type) {
                const prevText = prev.text || '';
                const currText = curr.text || '';

                if (currText.length > prevText.length) {
                    const appendedText = currText.slice(prevText.length);
                    this.lastSeq++;
                    deltas.push({
                        type: 'text_append',
                        messageId,
                        threadId,
                        seq: this.lastSeq,
                        partIndex: i,
                        partType: curr.type,
                        text: appendedText,
                    });
                }

                // State transition (streaming -> done)
                if (prev.state === 'streaming' && curr.state !== 'streaming') {
                    this.lastSeq++;
                    deltas.push({
                        type: 'text_done',
                        messageId,
                        threadId,
                        seq: this.lastSeq,
                        partIndex: i,
                        partType: curr.type,
                    });
                }
            }

            // Tool input streaming
            if (curr.type?.startsWith?.('tool-') && prev.type === curr.type) {
                const prevInput = prev.input || {};
                const currInput = curr.input || {};

                // Check each input key for appends
                for (const key of Object.keys(currInput)) {
                    const prevVal = typeof prevInput[key] === 'string' ? prevInput[key] : '';
                    const currVal = typeof currInput[key] === 'string' ? currInput[key] : '';

                    if (currVal.length > prevVal.length) {
                        const appendedText = currVal.slice(prevVal.length);
                        this.lastSeq++;
                        deltas.push({
                            type: 'tool_input_append',
                            messageId,
                            threadId,
                            seq: this.lastSeq,
                            partIndex: i,
                            inputKey: key,
                            text: appendedText,
                        });
                    }
                }

                // Tool output/state change
                const prevOutput = JSON.stringify(prev.output);
                const currOutput = JSON.stringify(curr.output);
                if (prev.state !== curr.state || (prevOutput !== currOutput && curr.output !== undefined)) {
                    this.lastSeq++;
                    deltas.push({
                        type: 'tool_output_set',
                        messageId,
                        threadId,
                        seq: this.lastSeq,
                        partIndex: i,
                        output: curr.output,
                        state: curr.state,
                        errorText: curr.errorText,
                    });
                }
            }
        }

        // Update state
        this.lastParts = currentParts.map(p => JSON.parse(JSON.stringify(p)));
        this.lastPartsJson = currentParts.map(p => JSON.stringify(p));

        return deltas;
    }
}

/**
 * Execute an agent task with streaming support
 */
export async function executeAgent(
    task: TaskRecord,
    model: LanguageModel,
    options?: SubagentExecutionOptions
): Promise<{
    success: boolean;
    result: string;
    error?: string;
}> {
    const { maxSteps = 10, onStreamProgress, threadId, parentMessageId, parentToolCallId } = options || {};

    try {
        // Update task status to running
        updateTaskStatus(task.id, 'running');

        // Get tools and system prompt for this subagent type
        const tools = getToolsForSubagent(task.subagentType);
        const systemPrompt = getSystemPromptForSubagent(task.subagentType);

        // Create streaming context if we have all the required info
        let context: SubagentStreamContext | null = null;
        if (threadId && parentMessageId && onStreamProgress) {
            context = createSubagentContext(task.id, threadId, parentMessageId, parentToolCallId);
        }

        // Execute the agent using streamText
        const result = streamText({
            model,
            system: systemPrompt,
            messages: [
                {
                    role: 'user',
                    content: task.prompt,
                },
            ],
            tools,
            stopWhen: stepCountIs(maxSteps),
        });

        // If we have streaming context, process the stream
        if (context && onStreamProgress) {
            const deltaTracker = new SubagentDeltaTracker();
            let firstMessage = true;
            let lastMessage: UIMessage | null = null;

            const messageStream = readUIMessageStream({
                stream: result.toUIMessageStream(),
                terminateOnError: true,
                onError: error => {
                    console.error('[Subagent] Stream error:', error);
                },
            });

            for await (const uiMessage of messageStream) {
                lastMessage = uiMessage; // Track the latest message for persistence

                if (firstMessage) {
                    // Send initial message_added event
                    onStreamProgress('subagent_message_added', {
                        context,
                        message: uiMessage,
                    });
                    // Initialize delta tracker with the first message's parts to avoid duplicate part_add
                    deltaTracker.initializeWithParts(uiMessage.parts || []);
                    firstMessage = false;
                    continue; // Skip delta computation for first message since parts are already in message_added
                }

                // Compute and send deltas
                const deltas = deltaTracker.computeDeltas(context.threadId, context.subagentMessageId, uiMessage.parts || []);

                if (deltas.length > 0) {
                    onStreamProgress('subagent_message_delta', {
                        context,
                        deltas,
                    });
                }
            }

            // Send completion event with final message for persistence
            onStreamProgress('subagent_message_completed', {
                context,
                deltas: [],
                finalMessage: lastMessage ?? undefined, // Include final message for database persistence
            });
        }

        // Wait for the final result
        const finalResult = await result;
        const finalText = (await finalResult.text) || 'Task completed successfully.';

        // Update task with result
        updateTaskResult(task.id, {
            success: true,
            result: finalText,
            completedAt: new Date().toISOString(),
        });

        return {
            success: true,
            result: finalText,
        };
    } catch (error) {
        const errorMessage = error instanceof Error ? error.message : 'Unknown error occurred';

        // Update task with error
        updateTaskResult(task.id, {
            success: false,
            result: '',
            error: errorMessage,
            completedAt: new Date().toISOString(),
        });

        return {
            success: false,
            result: '',
            error: errorMessage,
        };
    }
}

// Map to store running agent promises for background tasks
const runningAgents = new Map<string, Promise<{ success: boolean; result: string; error?: string }>>();

/**
 * Execute an agent in the background
 */
export function executeAgentInBackground(task: TaskRecord, model: LanguageModel, options?: SubagentExecutionOptions): void {
    const promise = executeAgent(task, model, options);
    runningAgents.set(task.id, promise);

    // Clean up after completion
    promise.finally(() => {
        runningAgents.delete(task.id);
    });
}

/**
 * Wait for a background agent to complete
 */
export async function waitForAgent(taskId: string, timeout: number = 30000): Promise<{ success: boolean; result: string; error?: string } | null> {
    const promise = runningAgents.get(taskId);
    if (!promise) {
        return null;
    }

    // Race between the agent promise and a timeout
    const timeoutPromise = new Promise<null>(resolve => {
        setTimeout(() => resolve(null), timeout);
    });

    return Promise.race([promise, timeoutPromise]);
}

/**
 * Check if an agent is still running
 */
export function isAgentRunning(taskId: string): boolean {
    return runningAgents.has(taskId);
}

/**
 * Execute an agent using the current model from the registry
 */
export async function executeAgentWithCurrentModel(
    task: TaskRecord,
    options?: SubagentExecutionOptions
): Promise<{
    success: boolean;
    result: string;
    error?: string;
}> {
    const model = getCurrentModel(options?.threadId);
    if (!model) {
        const error = 'No model available. Agent execution requires an active model context.';
        updateTaskResult(task.id, {
            success: false,
            result: '',
            error,
            completedAt: new Date().toISOString(),
        });
        return { success: false, result: '', error };
    }

    return executeAgent(task, model, options);
}

/**
 * Execute an agent in the background using the current model
 */
export function executeAgentInBackgroundWithCurrentModel(task: TaskRecord, options?: SubagentExecutionOptions): boolean {
    const model = getCurrentModel(options?.threadId);
    if (!model) {
        updateTaskResult(task.id, {
            success: false,
            result: '',
            error: 'No model available. Agent execution requires an active model context.',
            completedAt: new Date().toISOString(),
        });
        return false;
    }

    executeAgentInBackground(task, model, options);
    return true;
}
