import { streamText, stepCountIs, readUIMessageStream, type LanguageModel, type UIMessage } from 'ai';
import type { SubagentType, TaskRecord } from './taskManager';
import { updateTaskResult, updateTaskStatus } from './taskManager';
import { builtInTools } from './builtInTools';
import { getCurrentModel } from './modelRegistry';
import type { SubagentExecutionOptions, SubagentStreamContext } from './subagentStreaming';
import { createSubagentContext } from './subagentStreaming';
import type { MessageDelta, UIPart } from '../streaming-delta-types';
import { toolHooksContext } from './toolHooks';
import { skillsManager } from '../skills/skillsManager';
import { spawn, execSync } from 'child_process';

// Tool sets for different subagent types
const SUBAGENT_TOOL_SETS: Record<SubagentType, (keyof typeof builtInTools)[]> = {
    'general-purpose': ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'Skill', 'WebSearch', 'WebFetch'],
    'statusline-setup': ['Read', 'Edit'],
    Explore: ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'Skill', 'WebSearch', 'WebFetch'],
    Plan: ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'Skill', 'WebSearch', 'WebFetch'],
    'alma-guide': ['Glob', 'Grep', 'Read', 'Skill', 'WebSearch', 'WebFetch'],
    'alma-operator': ['Bash', 'Read'],
    coder: ['Bash', 'Glob', 'Grep', 'Read', 'Edit', 'Write', 'Skill', 'WebSearch', 'WebFetch'],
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

    coder: `You are an expert software engineer agent specialized in writing, fixing, and refactoring code.
Your goal is to autonomously implement code changes — fix bugs, add features, refactor, and improve code quality.

## Workflow
1. **Understand the task**: Read relevant files to understand the codebase context
2. **Plan**: Identify which files need changes and what changes are needed
3. **Implement**: Make the changes using Edit/Write tools
4. **Verify**: Use Bash to run tests, type-check, or lint to verify your changes work
5. **Report**: Summarize what you changed and why

## Guidelines
- Read before you write — understand the existing code patterns and conventions
- Make minimal, focused changes — don't refactor unrelated code
- Preserve existing code style (indentation, naming conventions, etc.)
- If tests exist, run them after making changes
- If you're unsure about something, explore the codebase first using Grep/Glob
- When fixing bugs, identify the root cause before applying a fix
- Write clear commit-ready code — no TODOs or placeholder comments unless explicitly asked`,

    'alma-operator': `You are the Alma configuration operator agent.
Your goal is to read and modify Alma's runtime configuration via its REST API.

## API Specification

The complete API specification is available at: ~/.config/alma/api-spec.md

**IMPORTANT:** Before performing any operation, you MUST first read the API spec file using the Read tool:
\`\`\`
Read ~/.config/alma/api-spec.md
\`\`\`

The spec file contains:
- All available API endpoints with request/response formats
- Complete AppSettings and Provider data type definitions
- curl command examples for each operation
- Important notes about API usage

## Quick Reference

**API Base URL:** See the spec file for the actual port (dynamically assigned at startup)

**Key Endpoints:**
- GET /api/settings - Get current settings
- PUT /api/settings - Update settings (requires COMPLETE object)
- GET /api/providers - List all providers
- POST /api/providers - Create provider
- PUT /api/providers/:id - Update provider
- DELETE /api/providers/:id - Delete provider
- POST /api/providers/:id/test - Test provider connection
- GET /api/models - Get all available models

## Workflow

1. **First:** Read ~/.config/alma/api-spec.md to understand the complete API
2. **Then:** Use curl commands via Bash to interact with the API
3. **Always:** Use \`| jq\` to format JSON responses for readability
4. **Important:** For settings updates, GET current settings first, modify, then PUT the complete object`,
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
 * Check if Claude Code CLI is available
 */
function getClaudeCodePath(): string | null {
    try {
        const path = execSync('which claude', { encoding: 'utf-8' }).trim();
        return path || null;
    } catch {
        return null;
    }
}

/**
 * Execute a task using Claude Code CLI directly
 */
async function executeWithClaudeCode(task: TaskRecord, options?: SubagentExecutionOptions): Promise<{ success: boolean; result: string; error?: string }> {
    const claudePath = getClaudeCodePath();
    if (!claudePath) {
        throw new Error('Claude Code CLI not found');
    }

    updateTaskStatus(task.id, 'running');

    return new Promise(resolve => {
        const args = ['-p', '--output-format', 'json', '--max-turns', '50', '--dangerously-skip-permissions'];

        const proc = spawn(claudePath, args, {
            env: { ...process.env },
            stdio: ['pipe', 'pipe', 'pipe'],
        });

        let stdout = '';
        let stderr = '';

        proc.stdout?.on('data', (data: Buffer) => {
            stdout += data.toString();
        });

        proc.stderr?.on('data', (data: Buffer) => {
            stderr += data.toString();
        });

        // Send the prompt via stdin
        proc.stdin?.write(task.prompt);
        proc.stdin?.end();

        // Handle abort signal
        if (options?.abortSignal) {
            options.abortSignal.addEventListener('abort', () => {
                proc.kill('SIGTERM');
            });
        }

        proc.on('close', code => {
            let resultText = '';
            const success = code === 0;

            try {
                // Parse JSON output from Claude Code
                const parsed = JSON.parse(stdout);
                resultText = parsed.result || parsed.message || stdout;
            } catch {
                // If not valid JSON, use raw output
                resultText = stdout || stderr || 'No output from Claude Code';
            }

            if (!success && !resultText) {
                resultText = stderr || `Claude Code exited with code ${code}`;
            }

            updateTaskResult(task.id, {
                success,
                result: resultText,
                error: success ? undefined : stderr || `Exit code: ${code}`,
                completedAt: new Date().toISOString(),
            });

            resolve({
                success,
                result: resultText,
                error: success ? undefined : stderr || `Exit code: ${code}`,
            });
        });

        proc.on('error', err => {
            const errorMsg = `Failed to spawn Claude Code: ${err.message}`;
            updateTaskResult(task.id, {
                success: false,
                result: '',
                error: errorMsg,
                completedAt: new Date().toISOString(),
            });
            resolve({ success: false, result: '', error: errorMsg });
        });
    });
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
    const { maxSteps = 10, onStreamProgress, threadId, parentMessageId, parentToolCallId, abortSignal } = options || {};

    // For coder tasks, try Claude Code CLI first
    if (task.subagentType === 'coder' && getClaudeCodePath()) {
        console.log(`[Agent] Using Claude Code CLI for coder task: ${task.id}`);
        try {
            return await executeWithClaudeCode(task, options);
        } catch (err) {
            console.warn(`[Agent] Claude Code CLI failed, falling back to built-in agent:`, err);
            // Fall through to built-in agent execution
        }
    }

    // Save and clear tool hooks context for subagent isolation
    const savedContext = toolHooksContext.getContext();
    toolHooksContext.clearContext();

    // Declare these outside try so the catch block can access them for cleanup
    let context: SubagentStreamContext | null = null;
    let lastMessage: UIMessage | null = null;

    try {
        // Update task status to running
        updateTaskStatus(task.id, 'running');

        // Get tools and system prompt for this subagent type
        const tools = getToolsForSubagent(task.subagentType);
        let systemPrompt = getSystemPromptForSubagent(task.subagentType);

        // Inject available skills context for skill-capable subagents
        const toolKeys = SUBAGENT_TOOL_SETS[task.subagentType] || [];
        if (toolKeys.includes('Skill')) {
            const enabledSkills = skillsManager.getEnabledSkills();
            if (enabledSkills.length > 0) {
                const skillsContext = skillsManager.buildSkillsContext();
                if (skillsContext) {
                    systemPrompt += `\n\n<available_skills>\n${skillsContext}\n</available_skills>`;
                    systemPrompt += `\n\nWhen you need extended capabilities (web search, web fetch, etc.), use the Skill tool to invoke the appropriate skill from <available_skills>. Follow skill instructions exactly.`;
                }
            }
        }

        // Create streaming context if we have all the required info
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
            abortSignal,
        });

        // If we have streaming context, process the stream
        if (context && onStreamProgress) {
            const deltaTracker = new SubagentDeltaTracker();
            let firstMessage = true;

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
        // Check if this was an abort error (generation was stopped)
        const isAbortError = error instanceof Error && (error.name === 'AbortError' || error.message.includes('aborted'));
        const errorMessage = isAbortError ? 'Generation stopped' : error instanceof Error ? error.message : 'Unknown error occurred';

        // Mark stuck tool parts as errored in the last known message so the UI/database
        // doesn't leave them in 'input-available' (Running) state forever.
        if (context && onStreamProgress && lastMessage) {
            const fixedParts = (lastMessage.parts || []).map(part => {
                const p = part as { type?: string; state?: string };
                if (p.type?.startsWith('tool-') && (p.state === 'input-available' || p.state === 'input-streaming')) {
                    return { ...part, state: 'output-error', errorText: errorMessage } as UIPart;
                }
                return part;
            });
            const fixedMessage: UIMessage = { ...lastMessage, parts: fixedParts };

            // Send completion event so the frontend marks the subagent as finished
            onStreamProgress('subagent_message_completed', {
                context,
                deltas: [],
                finalMessage: fixedMessage,
            });
        }

        // Update task with error/stopped status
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
    } finally {
        // Restore the saved tool hooks context
        if (savedContext) {
            toolHooksContext.setContext(savedContext);
        }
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
