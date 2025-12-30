# Settings Overview

Alma offers extensive customization through its settings panel.

## Accessing Settings

- Press `Cmd+,` (macOS) or `Ctrl+,` (Windows)
- Click the **gear icon** in the sidebar

## Settings Categories

| Category | Description |
|----------|-------------|
| [General](/settings/general) | Tool Model, language, startup, window behavior |
| [Providers](/settings/providers) | AI provider configurations and API keys |
| [Chat](/settings/chat) | Response parameters, streaming, tools, sound effects |
| [Prompts](/settings/prompts) | System prompts for conversations |
| [Memory](/settings/memory) | Memory system and retrieval settings |
| [MCP](/settings/mcp) | Model Context Protocol servers |
| [Skills](/settings/skills) | Skills configuration |
| [Workspace](/settings/workspace) | Workspace management |
| [Whisper](/settings/whisper) | Speech-to-text settings |
| [Web Search](/settings/websearch) | Search engine configuration |
| [UI](/settings/ui) | Appearance, fonts, layout, editor settings |
| [Themes](/settings/themes) | Color themes (dark/light mode) |
| [Network](/settings/network) | Proxy and connection settings |
| [Keybindings](/settings/keybindings) | Keyboard shortcuts |
| [About](/settings/about) | Version info and updates |

## Quick Settings

Some settings are accessible directly from the chat interface:

- **Model Selection**: Click the model name in the chat header
- **Tools**: Click the tools icon in the input area
- **Extended Thinking**: Click the brain icon to toggle extended thinking
- **Workspace**: Click the folder icon to select workspace

## Settings Sync

Settings are stored locally in:
- macOS: `~/Library/Application Support/alma/`
- Windows: `%APPDATA%/alma/`
- Linux: `~/.config/alma/`

## Resetting Settings

To reset to defaults:
1. Open Settings
2. Click **Reset Settings** in the sidebar
3. Confirm the reset

::: warning
This resets all settings but preserves your data (threads, providers, memories).
:::

## Import/Export Settings

You can export your settings to a JSON file for backup or sharing:
1. Open Settings
2. Click **Export Settings** in the sidebar
3. Save the JSON file

To import settings:
1. Open Settings
2. Click **Import Settings** in the sidebar
3. Select a previously exported JSON file

## Keyboard Shortcuts

Customize keyboard shortcuts in **Settings** → **Keybindings**.

| Action | Default (macOS) | Default (Windows) |
|--------|-----------------|-------------------|
| New Chat | `Cmd+N` | `Ctrl+N` |
| Settings | `Cmd+,` | `Ctrl+,` |
| Toggle Sidebar | `Cmd+B` | `Ctrl+B` |
| Search Threads | `Cmd+F` | `Ctrl+F` |
| Quick Chat | `Cmd+Shift+Space` | `Ctrl+Shift+Space` |
| Toggle Whisper | `Cmd+Shift+V` | `Ctrl+Shift+V` |
