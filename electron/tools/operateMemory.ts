import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { memoryService } from '../memory-service';
import { type MemoryMetadata } from '../database-schema';
import { getEmbeddingProvider } from './recall';

// Input schema for operateMemory tool
const operateMemoryInputSchema = z.object({
    operation: z.enum(['add', 'delete']).describe('The operation to perform: "add" to create a new memory, "delete" to remove existing memories'),
    content: z
        .string()
        .describe('For "add": the memory content to store. For "delete": natural language description of memories to remove (will use semantic search)'),
    durability: z
        .enum(['permanent', 'temporary'])
        .optional()
        .default('permanent')
        .describe('Memory durability (only for "add"): "permanent" for stable long-term facts, "temporary" for time-sensitive information'),
    tags: z.array(z.string()).optional().describe('Optional tags to categorize the memory (only for "add")'),
    source: z
        .enum(['chat', 'manual', 'auto'])
        .optional()
        .default('manual')
        .describe('Source of the memory (only for "add"): "chat" for conversation extraction, "manual" for user-specified, "auto" for automatic detection'),
    importance: z.number().min(0).max(1).optional().default(0.5).describe('Importance score from 0 to 1 (only for "add")'),
    threshold: z
        .number()
        .min(0)
        .max(1)
        .optional()
        .default(0.7)
        .describe('Minimum similarity threshold for delete operation (0-1). Higher values require closer matches. Default 0.7'),
    limit: z.number().int().positive().max(10).optional().default(5).describe('Maximum number of memories to delete (only for "delete"). Default 5'),
});

// Deleted memory info
const deletedMemorySchema = z.object({
    id: z.string(),
    content: z.string(),
    score: z.number(),
});

// Output schema for operateMemory tool
const operateMemoryOutputSchema = z.object({
    success: z.boolean(),
    operation: z.enum(['add', 'delete']),
    memoryId: z.string().optional(),
    deletedMemories: z.array(deletedMemorySchema).optional(),
    message: z.string(),
    error: z.string().optional(),
});

export const operateMemoryTool = tool<z.infer<typeof operateMemoryInputSchema>, z.infer<typeof operateMemoryOutputSchema>>({
    description: `Manage memories by adding new memories or deleting existing ones.

IMPORTANT: Only use this tool when the user EXPLICITLY asks you to:
- Remember something (e.g., "remember that I...", "save this preference", "keep this in mind")
- Forget something (e.g., "forget that...", "delete the memory about...", "remove what you know about...")
- Update stored information (e.g., "that's no longer true", "update my...", "I changed my...")

Do NOT use this tool proactively to store information from conversations. The system has a separate auto-summarization feature for that. Only respond to explicit user requests.

When adding memories (only if user explicitly requests):
- Use "permanent" durability for stable facts (user preferences, identity, skills)
- Use "temporary" durability for time-sensitive info (ongoing projects, deadlines)

When deleting memories:
- Provide a natural language description of what to forget
- The tool will semantically search and delete matching memories
- Use higher threshold (0.8-0.9) for precise deletion, lower (0.5-0.7) for broader deletion

Examples:
- Add: { operation: "add", content: "User prefers dark mode and minimal UI", durability: "permanent" }
- Add temporary: { operation: "add", content: "User is working on a React migration project", durability: "temporary" }
- Delete: { operation: "delete", content: "user's job or occupation", threshold: 0.7 }
- Precise delete: { operation: "delete", content: "user lives in Tokyo", threshold: 0.9, limit: 1 }`,
    inputSchema: zodSchema(operateMemoryInputSchema),
    outputSchema: zodSchema(operateMemoryOutputSchema),
    execute: async ({ operation, content, durability = 'permanent', tags, source = 'manual', importance = 0.5, threshold = 0.7, limit = 5 }) => {
        // Check if memory service is ready
        if (!memoryService.isReady()) {
            const status = memoryService.getStatus();
            return {
                success: false,
                operation,
                error: status.error || 'Memory service not available',
                message: 'Memory service is not ready',
            };
        }

        // Validate content is provided
        if (!content || content.trim().length === 0) {
            return {
                success: false,
                operation,
                error: 'Content is required',
                message: `Failed to ${operation} memory: content is required`,
            };
        }

        // Get embedding provider (needed for both operations)
        const embeddingProvider = getEmbeddingProvider();
        if (!embeddingProvider) {
            return {
                success: false,
                operation,
                error: 'No embedding provider available. Please configure an OpenAI, Google, or custom provider with API key.',
                message: `Failed to ${operation} memory: no embedding provider`,
            };
        }

        if (operation === 'add') {
            try {
                // Generate embedding for the content
                const embedding = await memoryService.generateEmbedding(content, embeddingProvider);

                // Prepare metadata
                const metadata: Partial<MemoryMetadata> = {
                    source,
                    tags: tags || [],
                    importance,
                    durability,
                };

                // Add memory
                const memory = await memoryService.addMemory(content, embedding, { metadata });

                return {
                    success: true,
                    operation,
                    memoryId: memory.id,
                    message: `Successfully added ${durability} memory`,
                };
            } catch (error) {
                const errorMessage = error instanceof Error ? error.message : 'Unknown error occurred';
                console.error('[OperateMemory] Error adding memory:', error);
                return {
                    success: false,
                    operation,
                    error: errorMessage,
                    message: 'Failed to add memory',
                };
            }
        } else if (operation === 'delete') {
            try {
                // Generate embedding for semantic search
                const queryEmbedding = await memoryService.generateEmbedding(content, embeddingProvider);

                // Search for matching memories
                const results = await memoryService.searchMemories(queryEmbedding, {
                    limit,
                    threshold,
                });

                if (results.length === 0) {
                    return {
                        success: true,
                        operation,
                        deletedMemories: [],
                        message: `No memories found matching "${content}" with threshold ${threshold}`,
                    };
                }

                // Delete all matching memories
                const deletedMemories: Array<{ id: string; content: string; score: number }> = [];
                for (const memory of results) {
                    const deleted = memoryService.deleteMemory(memory.id);
                    if (deleted) {
                        deletedMemories.push({
                            id: memory.id,
                            content: memory.content,
                            score: memory.score,
                        });
                    }
                }

                return {
                    success: true,
                    operation,
                    deletedMemories,
                    message: `Successfully deleted ${deletedMemories.length} memor${deletedMemories.length === 1 ? 'y' : 'ies'}`,
                };
            } catch (error) {
                const errorMessage = error instanceof Error ? error.message : 'Unknown error occurred';
                console.error('[OperateMemory] Error deleting memory:', error);
                return {
                    success: false,
                    operation,
                    error: errorMessage,
                    message: 'Failed to delete memory',
                };
            }
        }

        return {
            success: false,
            operation,
            error: 'Invalid operation',
            message: 'Operation must be "add" or "delete"',
        };
    },
});
