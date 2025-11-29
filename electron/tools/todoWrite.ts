import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { writeTodos, getTodos } from './todoState';

const todoSchema = z.object({
    content: z.string().min(1),
    activeForm: z.string().optional(),
    status: z.enum(['pending', 'in_progress', 'completed']),
});

const todoWriteInputSchema = z.object({
    todos: z.array(todoSchema).max(50),
});

const todoWriteOutputSchema = z.object({
    count: z.number(),
    todos: z.array(todoSchema.extend({ updatedAt: z.string() })),
    savedAt: z.string(),
});

export const todoWriteTool = tool<z.infer<typeof todoWriteInputSchema>, z.infer<typeof todoWriteOutputSchema>>({
    description: 'Persist and share a structured TODO list for the current coding session.',
    inputSchema: zodSchema(todoWriteInputSchema),
    outputSchema: zodSchema(todoWriteOutputSchema),
    execute: async ({ todos }) => {
        const stored = writeTodos(todos);
        const savedAt = stored[0]?.updatedAt ?? new Date().toISOString();
        return {
            count: stored.length,
            todos: stored,
            savedAt,
        };
    },
});

export const getTodosSnapshot = () => getTodos();
