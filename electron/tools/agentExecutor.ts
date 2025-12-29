import { generateText, stepCountIs, type LanguageModel } from 'ai';
import type { SubagentType, TaskRecord } from './taskManager';
import { updateTaskResult, updateTaskStatus } from './taskManager';
import { builtInTools } from './builtInTools';
import { getCurrentModel } from './modelRegistry';

// Tool sets for different subagent types
const SUBAGENT_TOOL_SETS: Record<SubagentType, (keyof typeof builtInTools)[]> = {
    'general-purpose': ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'NotebookEdit', 'WebFetch', 'WebSearch', 'TodoWrite'],
    'statusline-setup': ['Read', 'Edit'],
    Explore: ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'WebFetch', 'WebSearch'],
    Plan: ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'WebFetch', 'WebSearch', 'TodoWrite'],
    'alma-guide': ['Glob', 'Grep', 'Read', 'WebFetch', 'WebSearch'],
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
 * Execute an agent task
 */
export async function executeAgent(
    task: TaskRecord,
    model: LanguageModel,
    options?: {
        maxSteps?: number;
        onProgress?: (text: string) => void;
    }
): Promise<{
    success: boolean;
    result: string;
    error?: string;
}> {
    const { maxSteps = 10, onProgress } = options || {};

    try {
        // Update task status to running
        updateTaskStatus(task.id, 'running');

        // Get tools and system prompt for this subagent type
        const tools = getToolsForSubagent(task.subagentType);
        const systemPrompt = getSystemPromptForSubagent(task.subagentType);

        // Execute the agent using generateText with tool loop
        const result = await generateText({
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
            onStepFinish: ({ text }) => {
                if (text && onProgress) {
                    onProgress(text);
                }
            },
        });

        // Extract the final text result
        const finalText = result.text || 'Task completed successfully.';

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
export function executeAgentInBackground(
    task: TaskRecord,
    model: LanguageModel,
    options?: {
        maxSteps?: number;
    }
): void {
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
    options?: {
        maxSteps?: number;
        threadId?: string;
    }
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
export function executeAgentInBackgroundWithCurrentModel(
    task: TaskRecord,
    options?: {
        maxSteps?: number;
        threadId?: string;
    }
): boolean {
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
