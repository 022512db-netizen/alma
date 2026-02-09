---
name: self-management
description: Read and update Alma's own app settings (TTS, models, Telegram config, etc.) via the `alma` CLI. Use when users ask to change configuration, preferences, or behavior.
allowed-tools:
  - Bash
---

# Self-Management Skill

You can manage your own settings using the `alma` CLI.

## ⚠️ Golden Rule

**Before changing ANY setting, ALWAYS run `alma config list` first** to see the full current configuration, correct paths, and existing values. Never guess config paths — read them first.

## Quick Reference

```bash
alma status                        # Check if Alma is running
alma config get [path]             # Read settings (dot-path)
alma config set <path> <value>     # Update a setting
alma config list                   # Show all settings
alma providers                     # List providers with IDs
alma providers <id> models         # List models for a provider
alma voices                        # List available TTS voices
alma threads [limit]               # List recent threads
```

## Common Settings

### TTS (Text-to-Speech)
| Path | Values | Description |
|------|--------|-------------|
| `tts.auto` | `always` / `inbound` / `off` | When to send voice replies |
| `tts.provider` | `elevenlabs` / `openai` | TTS provider |
| `tts.apiKey` | API key string | TTS provider API key (ElevenLabs or OpenAI) |
| `tts.voiceId` | voice ID string | Voice to use |
| `tts.modelId` | model ID string | TTS model (e.g. `eleven_multilingual_v2`) |

**IMPORTANT:** All TTS settings are under `tts.*`, NOT under provider names like `elevenlabs.*` or `openai.*`.

### Available Voices

Run `alma voices` to see all available TTS voices with IDs, names, language, and styles.
To change voice: `alma config set tts.voiceId "<voice_id>"`

### Chat
| Path | Values | Description |
|------|--------|-------------|
| `chat.defaultModel` | `providerId:modelName` | Default chat model |

### Telegram
| Path | Values | Description |
|------|--------|-------------|
| `telegram.enabled` | `true` / `false` | Enable Telegram bot |
| `telegram.defaultModel` | `providerId:modelName` | Override model for Telegram |

## Examples

**"以后都用语音回我":**
```bash
alma config set tts.auto always
```

**"别用语音了":**
```bash
alma config set tts.auto off
```

**"换成 GPT-4o":**
```bash
# Find provider ID first
alma providers
# Then set
alma config set chat.defaultModel "mldj8z8v4idasx5idot:gpt-4o"
```

**"查看当前配置":**
```bash
alma config list
```
