import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { createTask, resumeTask, type SubagentType } from './taskManager';

const taskInputSchema = z.object({
    description: z.string().min(3).max(80).describe('A short (3-5 word) description of the task'),
    prompt: z.string().min(1).describe('The task for the agent to perform. Should be clear and detailed so the agent can work autonomously.'),
    subagent_type: z.enum(['general-purpose', 'statusline-setup', 'Explore', 'Plan']).describe('The type of specialized agent to use for this task'),
    model: z
        .string()
        .optional()
        .describe(
            'Optional model to use for this agent. If not specified, inherits from parent. Prefer smaller models for quick, straightforward tasks to minimize cost and latency.'
        ),
    resume: z.string().optional().describe('Optional agent ID to resume from. If provided, the agent will continue from the previous execution transcript.'),
});

const taskOutputSchema = z.object({
    taskId: z.string(),
    status: z.enum(['created', 'resumed']),
    createdAt: z.string(),
    updatedAt: z.string(),
    message: z.string(),
});

const taskDescription = `Launch a new agent to handle complex, multi-step tasks autonomously.

The Task tool launches specialized agents (subprocesses) that autonomously handle complex tasks. Each agent type has specific capabilities and tools available to it.

Available agent types and the tools they have access to:
- general-purpose: General-purpose agent for researching complex questions, searching for code, and executing multi-step tasks. When you are searching for a keyword or file and are not confident that you will find the right match in the first few tries use this agent to perform the search for you. (Tools: *)
- statusline-setup: Use this agent to configure the user's status line setting. (Tools: Read, Edit)
- Explore: Fast agent specialized for exploring codebases. Use this when you need to quickly find files by patterns (eg. "src/components/**/*.tsx"), search code for keywords (eg. "API endpoints"), or answer questions about the codebase (eg. "how do API endpoints work?"). When calling this agent, specify the desired thoroughness level: "quick" for basic searches, "medium" for moderate exploration, or "very thorough" for comprehensive analysis across multiple locations and naming conventions. (Tools: All tools)
- Plan: Software architect agent for designing implementation plans. Use this when you need to plan the implementation strategy for a task. Returns step-by-step plans, identifies critical files, and considers architectural trade-offs. (Tools: All tools)

When using the Task tool, you must specify a subagent_type parameter to select which agent type to use.

When NOT to use the Task tool:
- If you want to read a specific file path, use the Read or Glob tool instead of the Task tool, to find the match more quickly
- If you are searching for a specific class definition like "class Foo", use the Glob tool instead, to find the match more quickly
- If you are searching for code within a specific file or set of 2-3 files, use the Read tool instead of the Task tool, to find the match more quickly
- Other tasks that are not related to the agent descriptions above

Usage notes:
- Always include a short description (3-5 words) summarizing what the agent will do
- Launch multiple agents concurrently whenever possible, to maximize performance; to do that, use a single message with multiple tool uses
- When the agent is done, it will return a single message back to you. The result returned by the agent is not visible to the user. To show the user the result, you should send a text message back to the user with a concise summary of the result.
- Agents can be resumed using the resume parameter by passing the agent ID from a previous invocation. When resumed, the agent continues with its full previous context preserved. When NOT resuming, each invocation starts fresh and you should provide a detailed task description with all necessary context.
- When the agent is done, it will return a single message back to you along with its agent ID. You can use this ID to resume the agent later if needed for follow-up work.
- Provide clear, detailed prompts so the agent can work autonomously and return exactly the information you need.
- The agent's outputs should generally be trusted
- Clearly tell the agent whether you expect it to write code or just to do research (search, file reads, web fetches, etc.), since it is not aware of the user's intent
- If the agent description mentions that it should be used proactively, then you should try your best to use it without the user having to ask for it first. Use your judgement.
- If the user specifies that they want you to run agents "in parallel", you MUST send a single message with multiple Task tool use content blocks.`;

export const taskTool = tool<z.infer<typeof taskInputSchema>, z.infer<typeof taskOutputSchema>>({
    description: taskDescription,
    inputSchema: zodSchema(taskInputSchema),
    outputSchema: zodSchema(taskOutputSchema),
    execute: async ({ description, prompt, subagent_type, model, resume }) => {
        if (resume) {
            const resumed = resumeTask(resume, prompt);
            if (resumed) {
                return {
                    taskId: resumed.id,
                    status: resumed.status,
                    createdAt: resumed.createdAt,
                    updatedAt: resumed.updatedAt,
                    message: 'Task resumed successfully.',
                };
            }
        }
        const record = createTask(description, prompt, subagent_type as SubagentType, model);
        return {
            taskId: record.id,
            status: record.status,
            createdAt: record.createdAt,
            updatedAt: record.updatedAt,
            message: 'Task registered. Downstream orchestration is responsible for execution.',
        };
    },
});
