# General Settings

Basic application settings and behavior.

## Language

Choose the interface language:
- **English** (en)
- **Chinese** (zh)
- **Japanese** (ja)

Changes take effect immediately.

## Theme

### Mode
- **Light**: Light background, dark text
- **Dark**: Dark background, light text
- **System**: Follow system preference

### Custom Themes
See [Themes](/settings/themes) for customization options.

## Startup

### Auto-Start
Launch Alma when you log in.

### Start Minimized
Start in the system tray instead of opening a window.

### Minimize to Tray
When closing the window, minimize to tray instead of quitting.

### Close to Tray
When clicking the close button, minimize to tray instead of quitting.

## Default Workspace

Set a workspace that new chat threads will use by default.

1. Select from your configured workspaces
2. Or choose "None" for no default

## Quick Chat

### Blur Behavior
When the Quick Chat window loses focus:
- **Hide**: Close the window
- **Stay**: Keep it visible

## Sound Effects

### Enable Sounds
Toggle all sound effects on/off.

### Volume
Adjust the volume of sound effects (0-100%).

### Sound Preset
Choose a sound style:
- **Classic**: Traditional notification sounds
- **Ethereal**: Soft, ambient sounds
- **Digital**: Modern, tech-inspired sounds
- **Retro**: Vintage computer sounds
- **Off**: No sounds

Click **Preview** to hear the current preset.

## Tool Model

The Tool Model is a dedicated model used for tool-related operations, separate from your main chat model. This allows you to use a fast, cost-effective model for tool analysis while using more capable (and expensive) models for conversation.

### What Tool Model Does

Tool Model is used for:
- **Tool Selection**: Analyzing which tools to use for a given task
- **Parameter Extraction**: Parsing user requests into tool parameters
- **Memory Operations**: Processing memory storage and retrieval (see [Memory Settings](/settings/memory))
- **Thread Title Generation**: Automatically generating titles for new chat threads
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

**Selection criteria:**
- **Speed first**: Response time < 2.5 seconds (< 1s ideal)
- **Quality**: Good enough for tool selection and parameter extraction
- **Tool support**: Must support function calling / tool use
- **Cost**: Frequent operations benefit from cost-effective models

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

### Configuration

1. Go to **Settings** → **General**
2. Find **Tool Model** section
3. Select a model or leave as "Auto" for automatic selection
4. Click **Test** to verify performance

::: tip
For most users, the auto-detected model works well. Only change it if you experience slow tool responses or want to optimize costs.
:::

## Data Location

View and change where Alma stores data:

```
~/Library/Application Support/alma/  (macOS)
%APPDATA%/alma/                      (Windows)
~/.config/alma/                      (Linux)
```

Contains:
- Database (chat history, memories)
- Provider configurations
- User settings
- Cache files

## Backup

### Enable Backup
Automatically backup your data.

### Backup Frequency
- **Daily**: Every day
- **Weekly**: Every week
- **Monthly**: Every month

### Max Backups
Number of backup files to keep (1-10).
