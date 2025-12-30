# General Settings

Basic application settings and behavior.

## Tool Model

The Tool Model is a dedicated model used for background AI operations, separate from your main chat model. This allows you to use a fast, cost-effective model for auxiliary tasks while using more capable (and expensive) models for conversation.

### What Tool Model Does

Tool Model is used for:
- **Thread Title Generation**: Automatically generating titles for new chat threads
- **Tool Selection**: Analyzing which tools to use for a given task
- **Parameter Extraction**: Parsing user requests into tool parameters
- **Memory Operations**: Processing memory storage and retrieval (unless overridden in [Memory Settings](/settings/memory))
- **Background Tasks**: Handling auxiliary AI operations

### Why Use a Separate Tool Model

| Benefit | Description |
|---------|-------------|
| **Cost Savings** | Tool operations are frequent but simple - using a cheaper model reduces costs significantly |
| **Speed** | Smaller models respond faster, making tool operations feel instant |
| **Efficiency** | Your main model focuses on conversation while the tool model handles mechanics |

### Choosing a Tool Model

The most important characteristic of a good Tool Model is **speed**, while maintaining sufficient quality for tool operations.

**Recommended models:**

| Provider | Recommended | Why |
|----------|-------------|-----|
| OpenAI | `gpt-4o`, `gpt-4o-mini` | Fast, excellent tool support |
| Anthropic | `claude-3-5-haiku`, `claude-3-haiku` | Very fast, good quality |
| Google | `gemini-2.0-flash`, `gemini-1.5-flash` | Extremely fast |
| DeepSeek | `deepseek-chat` | Fast and cost-effective |

::: danger Avoid Reasoning Models
**Never use reasoning/thinking models as Tool Model:**
- OpenAI `o1`, `o3` series
- Anthropic models with extended thinking enabled
- Any model designed for deep reasoning

These models are optimized for complex problem-solving and take significantly longer to respond (10-60+ seconds), making them completely unsuitable for tool operations that need instant responses.
:::

### Auto-Detection

If you don't configure a Tool Model, Alma automatically selects one based on your enabled providers:

1. Checks enabled providers in priority order (OpenAI → Anthropic → Google → others)
2. Selects the fastest recommended model available
3. Falls back to your chat model if no suitable tool model is found

### Testing Your Tool Model

Use the **Test** button next to the model selector to verify performance:

| Result | Response Time | Meaning |
|--------|---------------|---------|
| ✅ Good | < 2.5s | Optimal for tool operations |
| ⚠️ Slow | 2.5s - 5s | Usable but may feel sluggish |
| ❌ Unusable | > 5s | Too slow for responsive tool use |

## Language

Choose the interface language:
- **English** (en)
- **Chinese** (zh)
- **Japanese** (ja)

Changes take effect immediately.

## Startup

### Auto-Start
Launch Alma automatically when you log in to your computer.

### Start Minimized
Start in the system tray instead of opening a window.

## Window Behavior

### Minimize to Tray
When minimizing the window, minimize to system tray instead of taskbar.

### Close to Tray
When clicking the close button, minimize to tray instead of quitting the application.

::: tip
These options are useful for keeping Alma running in the background for quick access via the Quick Chat shortcut.
:::

## Quick Chat

### Hide on Blur
When the Quick Chat window loses focus, automatically hide it.

When enabled, the Quick Chat window will close when you click outside of it. When disabled, it stays visible until you explicitly close it.
