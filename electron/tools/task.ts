import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { createTask, resumeTask, type SubagentType } from './taskManager';

const taskInputSchema = z.object({
    description: z.string().min(3).max(80),
    prompt: z.string().min(1),
    subagent_type: z.enum(['general-purpose', 'statusline-setup', 'Explore', 'Plan']),
    model: z.string().optional(),
    resume: z.string().optional(),
});

const taskOutputSchema = z.object({
    taskId: z.string(),
    status: z.enum(['created', 'resumed']),
    createdAt: z.string(),
    updatedAt: z.string(),
    message: z.string(),
});

export const taskTool = tool<z.infer<typeof taskInputSchema>, z.infer<typeof taskOutputSchema>>({
    description: 'Launch a delegated agent task. Tracks the request locally so orchestration layers can decide how to route it.',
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
