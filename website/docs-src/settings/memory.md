# Memory Settings

Configure the memory system for personalized AI interactions.

## Enable Memory

Master toggle for the entire memory system.

When disabled:
- No memories are retrieved
- No new memories are created
- Existing memories are preserved

## Auto-Summarization

Automatically extract memories from conversations.

After each conversation:
1. Important information is identified
2. Memories are created or updated
3. Stored with semantic embeddings

## Auto-Retrieval

Automatically retrieve relevant memories before responses.

How it works:
1. Your message is analyzed
2. Similar memories are found
3. Context is provided to the AI

## Retrieval Settings

### Max Retrieved Memories
Maximum number of memories to retrieve (1-20).

More memories provide more context but may slow responses.

### Similarity Threshold
Minimum relevance score for retrieval (0-1).

- **0.5**: More memories, less relevant
- **0.7**: Balanced (recommended)
- **0.9**: Fewer memories, highly relevant

### Query Rewriting
Optimize search queries for better retrieval.

The AI rewrites your query to match how memories are stored.

## Embedding Model

Model used for creating memory embeddings.

### Supported Models
- `text-embedding-3-small` (OpenAI) - Default
- `text-embedding-3-large` (OpenAI) - Higher quality
- Google Embedding API
- AiHubMix compatible
- OpenRouter compatible

### Changing Models
1. Select a new embedding model
2. Click **Rebuild Embeddings**
3. Wait for the process to complete

::: warning
Rebuilding embeddings can take time for large memory databases.
:::

## Memory Model

Dedicated model for memory operations:
- Extracting memories from conversations
- Determining memory relevance
- Updating existing memories

A fast model like GPT-3.5 is recommended.

## Memory Management

### View All Memories
Open the memory browser to:
- Browse all memories
- Search and filter
- Edit or delete memories

### Clear All Memories
Delete all memories permanently.

::: danger
This action cannot be undone. Consider exporting memories first.
:::

### Rebuild Embeddings
Re-process all memories with the current embedding model.

Progress is shown during the rebuild.

## Memory Statistics

View memory system statistics:
- Total memory count
- Storage size
- Embedding model
- Last rebuild time
