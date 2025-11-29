import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { enterPlanMode as enterState } from './planState';

const emptySchema = z.object({});

const planModeOutputSchema = z.object({
    active: z.boolean(),
    since: z.string(),
    message: z.string(),
});

export const enterPlanModeTool = tool<z.infer<typeof emptySchema>, z.infer<typeof planModeOutputSchema>>({
    description: 'Switch into plan mode before outlining multi-step solutions.',
    inputSchema: zodSchema(emptySchema),
    outputSchema: zodSchema(planModeOutputSchema),
    execute: async () => {
        const state = enterState();
        return {
            active: state.active,
            since: state.since,
            message: 'Plan mode activated.',
        };
    },
});
