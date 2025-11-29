import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { exitPlanMode as exitState } from './planState';

const emptySchema = z.object({});

const outputSchema = z.object({
    active: z.boolean(),
    since: z.string().nullable(),
    message: z.string(),
});

export const exitPlanModeTool = tool<z.infer<typeof emptySchema>, z.infer<typeof outputSchema>>({
    description: 'Exit plan mode after finalizing an execution strategy.',
    inputSchema: zodSchema(emptySchema),
    outputSchema: zodSchema(outputSchema),
    execute: async () => {
        const state = exitState();
        return {
            active: state.active,
            since: state.since,
            message: 'Plan mode exited.',
        };
    },
});
