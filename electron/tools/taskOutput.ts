import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { getTask } from './taskManager';
import { waitForAgent, isAgentRunning } from './agentExecutor';
import { notifyBackgroundTaskConsumed } from '../services/backgroundTaskResume';
import { coercedBoolean } from './utils';
import { tagNativeTool } from './nativeTool';

const taskOutputInputSchema = z.object({
    task_id: z.string().describe('The task ID to get output from'),
    block: coercedBoolean().default(true).describe('Whether to wait for completion'),
    timeout: z.number().min(0).max(600000).default(30000).describe('Max wait time in ms'),
});

const taskOutputResultSchema = z.object({
    task_id: z.string(),
    status: z.enum(['created', 'resumed', 'running', 'completed', 'failed', 'not_found']),
    output: z.string().nullable(),
    error: z.string().nullable(),
    createdAt: z.string().nullable(),
    updatedAt: z.string().nullable(),
});

const taskOutputDescription = `- Retrieves output from a running or completed task (background shell, agent, or remote session)
- Takes a task_id parameter identifying the task
- Returns the task output along with status information
- Use block=true (default) to wait for task completion
- Use block=false for non-blocking check of current status
- Task IDs can be found using the /tasks command
- Works with all task types: background shells, async agents, and remote sessions`;

export const taskOutputTool = tool({
    description: taskOutputDescription,
    inputSchema: zodSchema(taskOutputInputSchema),
    outputSchema: zodSchema(taskOutputResultSchema),
    execute: async ({ task_id, block, timeout }) => {
        let task = getTask(task_id);
        if (!task) {
            return {
                task_id,
                status: 'not_found' as const,
                output: null,
                error: null,
                createdAt: null,
                updatedAt: null,
            };
        }

        // If blocking and task is still running, wait for it
        if (block && (task.status === 'running' || isAgentRunning(task_id))) {
            await waitForAgent(task_id, timeout);
            // Refresh task after waiting
            task = getTask(task_id) || task;
        }

        // The model has now seen this task's final state in-turn; if it was a
        // background task, tell the resume bridge so it doesn't wake the thread
        // again for something already surfaced (avoids a redundant, empty resume).
        if (task.status === 'completed' || task.status === 'failed') {
            notifyBackgroundTaskConsumed(task_id);
        }

        // Return the task result
        if (task.result) {
            return {
                task_id,
                status: task.status,
                output: task.result.result || null,
                error: task.result.error || null,
                createdAt: task.createdAt,
                updatedAt: task.updatedAt,
            };
        }

        // Task exists but no result yet
        return {
            task_id,
            status: task.status,
            output: task.status === 'running' ? 'Task is still running...' : null,
            error: null,
            createdAt: task.createdAt,
            updatedAt: task.updatedAt,
        };
    },
});

tagNativeTool(taskOutputTool, 'TaskOutput'); // go-bridge(turns): native_taskoutput.go (Go's copy of the records)
