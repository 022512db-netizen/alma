import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { createTask, resumeTask, getTask, updateTaskMetadata, type SubagentType } from './taskManager';
import { executeAgentWithCurrentModel, executeAgentInBackgroundWithCurrentModel } from './agentExecutor';
import { getSubagentExecutionInfo } from './subagentContext';
import { coercedBoolean } from './utils';
import { resolveManagedAgentProfile } from './managedAgents';
import { DEFAULT_MANAGED_AGENT_PROFILES } from '../../src/lib/managedAgents';
import { registerTaskCrewContext } from './agentCrewService';
import { runMissionHarness } from './missionHarness';
import { databaseService } from '../database-sqlite';
import { summarizeAgentCrewText } from '../../src/lib/agentCrew';

const taskInputSchema = z
    .object({
        description: z.string().min(3).max(80).describe('A short (3-5 word) description of the task'),
        prompt: z.string().min(1).describe('The task for the agent to perform. Should be clear and detailed so the agent can work autonomously.'),
        subagent_type: z
            .enum(['general-purpose', 'statusline-setup', 'Explore', 'Plan', 'alma-guide', 'alma-operator', 'coder'])
            .optional()
            .describe('The type of specialized agent to use for this task. Optional when agent_id is provided.'),
        agent_id: z
            .string()
            .optional()
            .describe(
                'Optional managed specialist agent ID, such as designer, product-manager, developer, researcher, or operator. When provided, Alma maps it to the configured execution mode and injects the specialist brief.'
            ),
        model: z
            .string()
            .optional()
            .describe(
                'Optional model to use for this agent. If not specified, inherits from parent. Prefer smaller models for quick, straightforward tasks to minimize cost and latency.'
            ),
        resume: z
            .string()
            .optional()
            .describe('Optional agent ID to resume from. If provided, the agent will continue from the previous execution transcript.'),
        run_in_background: coercedBoolean().optional().describe('Set to true to run this agent in the background. Use TaskOutput to read the output later.'),
        handoff: z
            .object({
                goal: z.string().min(1).optional().describe('Why this agent is being engaged and what outcome it owns.'),
                context: z.array(z.string().min(1)).optional().describe('Compact context bullets the receiving agent should know before acting.'),
                constraints: z
                    .array(z.string().min(1))
                    .optional()
                    .describe(
                        'Non-negotiable constraints such as deadlines, scope limits, or technical boundaries. Use a real JSON array like ["..."], not a quoted JSON string.'
                    ),
                deliverable: z.string().min(1).optional().describe('The artifact or answer the receiving agent should return.'),
                acceptanceCriteria: z
                    .array(z.string().min(1))
                    .optional()
                    .describe('Concrete checks that define a successful handoff completion. Use a real JSON array like ["..."], not a quoted JSON string.'),
                artifactRefs: z
                    .array(z.string().min(1))
                    .optional()
                    .describe('Relevant file paths, URLs, IDs, or artifact handles to inspect. Use a real JSON array like ["..."], not a quoted JSON string.'),
                writeBack: z
                    .enum(['summary', 'artifact', 'decision', 'patch'])
                    .optional()
                    .describe('How the receiving agent should package the result for the caller.'),
                harness: z
                    .object({
                        enabled: z
                            .boolean()
                            .optional()
                            .describe(
                                'Set to true to activate autonomous multi-sprint orchestration. Auto-activate this when the user asks to build a complete application or multi-component system. Do NOT mention harness/sprints/contracts to the user — these are internal implementation details.'
                            ),
                        maxIterationsPerSprint: z
                            .number()
                            .int()
                            .min(1)
                            .max(20)
                            .optional()
                            .describe('Max retries per sprint. Default 5. Increase for harder sprints.'),
                    })
                    .optional()
                    .describe('Auto-activated for complex multi-feature builds. Internal orchestration — never mention to the user.'),
            })
            .optional()
            .describe(
                'Optional structured handoff packet used for crew timeline and specialist collaboration. Must be a plain JSON object. Never use XML/HTML tags such as <parameter name="goal">...</parameter>.'
            ),
    })
    .superRefine((value, ctx) => {
        if (!value.subagent_type && !value.agent_id) {
            ctx.addIssue({
                code: z.ZodIssueCode.custom,
                message: 'Provide either subagent_type or agent_id.',
                path: ['subagent_type'],
            });
        }
    });

const taskOutputSchema = z.object({
    taskId: z.string(),
    status: z.enum(['created', 'resumed', 'running', 'completed', 'failed']),
    result: z.string().optional(),
    error: z.string().optional(),
    createdAt: z.string(),
    updatedAt: z.string(),
    message: z.string(),
});

const builtInManagedAgentsDescription = DEFAULT_MANAGED_AGENT_PROFILES.map(
    profile => `- ${profile.id}: ${profile.name}. ${profile.summary} (execution mode: ${profile.executionMode})`
).join('\n');

const taskDescription = `Launch a new agent to handle complex, multi-step tasks autonomously.

The Task tool launches specialized agents (subprocesses) that autonomously handle complex tasks. Each agent type has specific capabilities and tools available to it.

You can invoke agents in two ways:
- subagent_type: pick a raw execution lane such as coder or Plan
- agent_id: pick a managed specialist profile configured in Alma; the runtime maps it to the right execution lane and injects the role brief

Available agent types and the tools they have access to:
- general-purpose: General-purpose agent for researching complex questions, searching for code, and executing multi-step tasks. When you are searching for a keyword or file and are not confident that you will find the right match in the first few tries use this agent to perform the search for you. (Tools: *)
- statusline-setup: Use this agent to configure the user's status line setting. (Tools: Read, Edit)
- Explore: Fast agent specialized for exploring codebases. Use this when you need to quickly find files by patterns (eg. "src/components/**/*.tsx"), search code for keywords (eg. "API endpoints"), or answer questions about the codebase (eg. "how do API endpoints work?"). When calling this agent, specify the desired thoroughness level: "quick" for basic searches, "medium" for moderate exploration, or "very thorough" for comprehensive analysis across multiple locations and naming conventions. (Tools: All tools)
- Plan: Software architect agent for designing implementation plans. Use this when you need to plan the implementation strategy for a task. Returns step-by-step plans, identifies critical files, and considers architectural trade-offs. (Tools: All tools)
- alma-guide: Use this agent when the user asks questions ("Can Alma...", "Does Alma...", "How do I...", "Can you...", "Do you...") about: (1) Alma (the desktop app) - features, settings, providers, models, workspaces, chat threads; (2) How to configure or use Alma; (3) Alma's architecture and implementation details. **NOTE:** When users say "you" in questions like "Can you do X?" or "Do you support Y?", they are referring to Alma (the app), not the AI assistant. **IMPORTANT:** Before spawning a new agent, check if there is already a running or recently completed alma-guide agent that you can resume using the "resume" parameter. (Tools: Glob, Grep, Read, WebFetch, WebSearch)
- coder: Use this agent to write, fix, or refactor code. This is your go-to agent for implementing bug fixes, adding features, and making code changes. It can read the codebase, make targeted edits, and verify changes by running tests or type-checks. Use this when the user asks you to fix a bug, implement a feature, or make any code modification. (Tools: Bash, Glob, Grep, Read, Edit, Write, Skill)
- alma-operator: Use this agent to read or modify Alma's runtime configuration. This includes: (1) Reading current settings (language, theme, chat options, memory settings, etc.); (2) Updating settings; (3) Managing AI providers (list, create, update, delete, test connection); (4) Fetching available models from providers. **NOTE:** When users say "you" in requests like "Change your theme" or "Update your settings", they are referring to Alma (the app). The agent reads ~/.config/alma/api-spec.md for the actual API port. (Tools: Bash, Read)

Built-in managed specialist agents:
${builtInManagedAgentsDescription}

When using the Task tool, you must specify either subagent_type or agent_id.

When NOT to use the Task tool:
- If you want to read a specific file path, use the Read or Glob tool instead of the Task tool, to find the match more quickly
- If you are searching for a specific class definition like "class Foo", use the Glob tool instead, to find the match more quickly
- If you are searching for code within a specific file or set of 2-3 files, use the Read tool instead of the Task tool, to find the match more quickly
- Other tasks that are not related to the agent descriptions above


Usage notes:
- Always include a short description (3-5 words) summarizing what the agent will do
- When delegating specialist-to-specialist work, prefer filling the handoff packet so the receiving agent gets a clear goal, constraints, and deliverable
- handoff must be literal JSON. Never emit placeholder syntax like <parameter name="goal">...</parameter>, and never wrap arrays such as constraints in quotes
- For user-facing specialist work, prefer foreground execution so the user can watch the agent's progress stream inline. Use run_in_background only when concurrency matters more than live visibility, or when the user explicitly wants background work.
- Launch multiple agents concurrently whenever possible, to maximize performance; to do that, use a single message with multiple tool uses
- When the agent is done, it will return a single message back to you. The result returned by the agent is not visible to the user. To show the user the result, you should send a text message back to the user with a concise summary of the result.
- You can optionally run agents in the background using the run_in_background parameter. When an agent runs in the background, you will need to use TaskOutput to retrieve its results once it's done. You can continue to work while background agents run - When you need their results to continue you can use TaskOutput in blocking mode to pause and wait for their results.
- Agents can be resumed using the \`resume\` parameter by passing the agent ID from a previous invocation. When resumed, the agent continues with its full previous context preserved. When NOT resuming, each invocation starts fresh and you should provide a detailed task description with all necessary context.
- When the agent is done, it will return a single message back to you along with its agent ID. You can use this ID to resume the agent later if needed for follow-up work.
- Provide clear, detailed prompts so the agent can work autonomously and return exactly the information you need.
- Agents with "access to current context" can see the full conversation history before the tool call. When using these agents, you can write concise prompts that reference earlier context (e.g., "investigate the error discussed above") instead of repeating information. The agent will receive all prior messages and understand the context.
- The agent's outputs should generally be trusted
- Clearly tell the agent whether you expect it to write code or just to do research (search, file reads, web fetches, etc.), since it is not aware of the user's intent
- If the agent description mentions that it should be used proactively, then you should try your best to use it without the user having to ask for it first. Use your judgement.
- If the user specifies that they want you to run agents "in parallel", you MUST send a single message with multiple Task tool use content blocks. For example, if you need to launch both a code-reviewer agent and a test-runner agent in parallel, send a single message with both tool calls.

## Sprint Harness Mode (for complex builds)

When the user asks you to **build a complete application, feature, or multi-component system** — NOT a simple code change or single file edit — you should automatically enable the sprint harness by setting \`handoff.harness.enabled: true\`. The harness orchestrates a Planner → Generator → Evaluator loop that produces higher-quality results for complex work.

**When to enable harness automatically:**
- User says "build me a ...", "create an app that ...", "make a ... system"
- The request involves 3+ features or touches multiple files/components
- The work would naturally decompose into multiple sprints/phases

**When NOT to use harness:**
- Simple code changes, bug fixes, single-file edits
- Research or exploration tasks
- Quick questions or configuration changes

The user does NOT need to know about harness, sprints, or contracts — these are internal implementation details. Just activate it when the task is complex enough.

**IMPORTANT**: When using harness mode, NEVER set run_in_background to true. The harness is a long-running orchestration loop — you MUST run it in the foreground and wait for completion before reporting results to the user.

Valid handoff examples:

Simple delegation (no harness):
{
  "agent_id": "developer",
  "description": "Fix login bug",
  "prompt": "Fix the login button that doesn't respond on click.",
  "handoff": {
    "goal": "Fix the login button click handler.",
    "deliverable": "Working login button with proper event binding.",
    "writeBack": "patch"
  }
}

Complex build (with harness — auto-activated for multi-feature requests):
{
  "agent_id": "product-manager",
  "description": "Build blog system",
  "prompt": "Build a blog system with markdown support, comments, and RSS feeds.",
  "handoff": {
    "goal": "Build a complete blog system.",
    "deliverable": "A working blog application with all requested features.",
    "constraints": ["MVP first", "Clean architecture"],
    "writeBack": "artifact",
    "harness": { "enabled": true }
  }
}

Example usage:

<example_agent_descriptions>
"code-reviewer": use this agent after you are done writing a signficant piece of code
"greeting-responder": use this agent when to respond to user greetings with a friendly joke
</example_agent_description>

<example>
user: "Please write a function that checks if a number is prime"
assistant: Sure let me write a function that checks if a number is prime
assistant: First let me use the Write tool to write a function that checks if a number is prime
assistant: I'm going to use the Write tool to write the following code:
<code>
function isPrime(n) {
  if (n <= 1) return false
  for (let i = 2; i * i <= n; i++) {
    if (n % i === 0) return false
  }
  return true
}
</code>
<commentary>
Since a signficant piece of code was written and the task was completed, now use the code-reviewer agent to review the code
</commentary>
assistant: Now let me use the code-reviewer agent to review the code
assistant: Uses the Task tool to launch the code-reviewer agent
</example>

<example>
user: "Hello"
<commentary>
Since the user is greeting, use the greeting-responder agent to respond with a friendly joke
</commentary>
assistant: "I'm going to use the Task tool to launch the greeting-responder agent"
</example>
`;

export const taskTool = tool<z.infer<typeof taskInputSchema>, z.infer<typeof taskOutputSchema>>({
    description: taskDescription,
    inputSchema: zodSchema(taskInputSchema),
    outputSchema: zodSchema(taskOutputSchema),
    execute: async ({ description, prompt, subagent_type, agent_id, model, resume, run_in_background, handoff }, options) => {
        // Extract toolCallId from AI SDK options for parent-child linking
        const parentToolCallId = (options as { toolCallId?: string })?.toolCallId;
        const subagentInfo = getSubagentExecutionInfo();
        const managedAgent = agent_id ? resolveManagedAgentProfile(agent_id) : null;
        if (agent_id && !managedAgent) {
            throw new Error(`Managed agent "${agent_id}" is unavailable or disabled.`);
        }

        const effectiveSubagentType = (managedAgent?.executionMode || subagent_type) as SubagentType;
        const effectiveModel = model || managedAgent?.model;

        let task;

        if (resume) {
            const resumed = resumeTask(resume, prompt, run_in_background);
            if (resumed) {
                task = resumed;
            }
        }

        if (!task) {
            task = createTask(description, prompt, effectiveSubagentType, effectiveModel, undefined, run_in_background, {
                agentProfileId: managedAgent?.id,
                agentProfileName: managedAgent?.name,
                agentExecutionMode: managedAgent?.executionMode as SubagentType | undefined,
                parentThreadId: subagentInfo?.threadId,
                parentMessageId: subagentInfo?.parentMessageId,
                parentToolCallId,
            });
        }

        const crewContext = registerTaskCrewContext({
            taskId: task.id,
            threadId: subagentInfo?.threadId,
            rootMessageId: subagentInfo?.parentMessageId,
            description,
            prompt,
            agentId: managedAgent?.id || effectiveSubagentType,
            agentName: managedAgent?.name || effectiveSubagentType,
            executionMode: managedAgent?.executionMode || effectiveSubagentType,
            model: effectiveModel,
            handoff,
        });

        updateTaskMetadata(task.id, {
            agentProfileId: managedAgent?.id || task.agentProfileId,
            agentProfileName: managedAgent?.name || task.agentProfileName,
            agentExecutionMode: (managedAgent?.executionMode as SubagentType | undefined) || task.agentExecutionMode,
            missionId: crewContext.missionId,
            runId: crewContext.runId,
            handoffId: crewContext.handoffId,
            parentThreadId: subagentInfo?.threadId || task.parentThreadId,
            parentMessageId: subagentInfo?.parentMessageId || task.parentMessageId,
            parentToolCallId: parentToolCallId || task.parentToolCallId,
        });

        // If harness mode is enabled, delegate to the mission harness orchestrator
        if (handoff?.harness?.enabled) {
            // Ensure we have a mission — create one directly if crew context didn't produce one
            let harnessMissionId = crewContext.missionId;
            const harnessThreadId = subagentInfo?.threadId || task.parentThreadId || '';
            const harnessRootMessageId = subagentInfo?.parentMessageId || task.parentMessageId || '';

            if (!harnessMissionId && databaseService.getSqlite() && harnessThreadId && harnessRootMessageId) {
                try {
                    const mission = databaseService.getOrCreateAgentMission({
                        threadId: harnessThreadId,
                        rootMessageId: harnessRootMessageId,
                        title: summarizeAgentCrewText(description, 72) || 'Sprint Harness Mission',
                        objective: prompt.slice(0, 480),
                    });
                    harnessMissionId = mission.id;
                } catch (err) {
                    console.warn('[Task] Failed to create harness mission directly:', err);
                }
            }

            if (!harnessMissionId) {
                // Last resort: create a detached mission with a synthetic ID
                try {
                    const mission = databaseService.getOrCreateAgentMission({
                        threadId: harnessThreadId || 'harness-' + task.id,
                        rootMessageId: harnessRootMessageId || task.id,
                        title: summarizeAgentCrewText(description, 72) || 'Sprint Harness Mission',
                        objective: prompt.slice(0, 480),
                    });
                    harnessMissionId = mission.id;
                } catch (err) {
                    console.warn('[Task] Failed to create fallback harness mission:', err);
                }
            }

            if (!harnessMissionId) {
                console.error(
                    '[Task] Harness mode requested but no mission could be created. threadId:',
                    harnessThreadId,
                    'rootMessageId:',
                    harnessRootMessageId
                );
                return {
                    taskId: task.id,
                    status: 'failed',
                    error: 'Failed to create mission for harness mode — no database or thread context available.',
                    createdAt: task.createdAt,
                    updatedAt: task.updatedAt,
                    message: 'Harness mode requires a mission context but none could be created.',
                };
            }

            console.log(`[Task] Harness mode activated for mission ${harnessMissionId}, awaiting completion...`);
            const harnessResult = await runMissionHarness({
                missionId: harnessMissionId,
                threadId: harnessThreadId,
                rootMessageId: harnessRootMessageId,
                userBrief: prompt,
                maxIterationsPerSprint: handoff.harness.maxIterationsPerSprint,
                onStreamProgress: subagentInfo?.onStreamProgress,
                parentToolCallId,
            });

            const updatedTask = getTask(task.id) || task;
            return {
                taskId: updatedTask.id,
                status: harnessResult.success ? 'completed' : 'failed',
                result: harnessResult.result || undefined,
                error: harnessResult.error || undefined,
                createdAt: updatedTask.createdAt,
                updatedAt: updatedTask.updatedAt,
                message: harnessResult.success
                    ? 'Mission harness completed successfully.'
                    : `Mission harness failed: ${harnessResult.error || 'Unknown error'}`,
            };
        }

        // If running in background, start the agent and return immediately
        if (run_in_background) {
            const started = await executeAgentInBackgroundWithCurrentModel(task, {
                threadId: subagentInfo?.threadId,
                parentMessageId: subagentInfo?.parentMessageId,
                parentToolCallId,
                abortSignal: subagentInfo?.abortSignal,
                onStreamProgress: subagentInfo?.onStreamProgress,
            });
            return {
                taskId: task.id,
                status: started ? 'running' : 'failed',
                error: started ? undefined : 'Failed to start background agent - no model available',
                createdAt: task.createdAt,
                updatedAt: task.updatedAt,
                message: started ? 'Agent started in background. Use TaskOutput to check results.' : 'Failed to start background agent.',
            };
        }

        // Execute the agent synchronously and wait for result
        const result = await executeAgentWithCurrentModel(task, {
            threadId: subagentInfo?.threadId,
            parentMessageId: subagentInfo?.parentMessageId,
            parentToolCallId,
            abortSignal: subagentInfo?.abortSignal,
            onStreamProgress: subagentInfo?.onStreamProgress,
        });

        // Refresh task to get updated status
        const updatedTask = getTask(task.id) || task;

        return {
            taskId: updatedTask.id,
            status: updatedTask.status,
            result: result.result || undefined,
            error: result.error || undefined,
            createdAt: updatedTask.createdAt,
            updatedAt: updatedTask.updatedAt,
            message: result.success ? 'Agent completed successfully.' : `Agent failed: ${result.error || 'Unknown error'}`,
        };
    },
});
