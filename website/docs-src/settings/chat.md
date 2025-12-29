# Chat Settings

Configure chat behavior and defaults.

## Default Model

Select the model used for new chat threads.

Format: `ProviderName:ModelId`

Example: `OpenAI:gpt-4o`

## Response Settings

### Streaming
- **Enabled**: Show responses as they generate
- **Disabled**: Show complete response when done

Streaming is recommended for better perceived performance.

### Temperature
Controls response randomness (0-2):
- **0**: Deterministic, focused
- **1**: Balanced (default)
- **2**: Creative, varied

### Max Tokens
Maximum length of AI responses (1-8192).

Higher values allow longer responses but may increase cost and latency.

## History

### Auto-Save
Automatically save chat history.

### Retention Days
Number of days to keep chat history.
- Set to 0 for unlimited retention
- Older threads are automatically deleted

## Display

### Show Token Usage
Display token count for each message:
- Input tokens
- Output tokens
- Cached tokens (if applicable)

### Markdown Rendering
Render markdown formatting in messages:
- Headers
- Lists
- Code blocks
- Links

### LaTeX Rendering
Render mathematical equations:
- Inline: `$equation$`
- Block: `$$equation$$`

## Tool Model

Use a faster model for background operations:

### Operations
- Title generation
- Memory operations
- Query rewriting

### Model Selection
Choose a model or leave empty to use the default model.

Smaller, faster models like GPT-3.5 are recommended.

## Web Search

### Search Engine
Choose the search provider:
- **Google**: General web search
- **Xiaohongshu**: Chinese social platform

## Default Tool Selection

How tools are enabled by default:
- **Auto**: AI chooses appropriate tools
- **Manual**: You select specific tools
- **All**: All tools enabled
- **None**: No tools enabled

## Context Compaction

Automatically summarize long conversations to stay within context limits.

### Enable Compaction
Toggle automatic context compaction.

### Usage Threshold
Compact when context usage exceeds this percentage (60-95%).

### Recent Messages
Number of recent messages to keep unchanged (2-20).

### Summary Model
Model used for generating summaries.
