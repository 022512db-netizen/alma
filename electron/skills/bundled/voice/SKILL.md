---
name: voice
description: Generate voice messages using local Qwen3-TTS (offline, Apple Silicon). Convert text to speech with customizable voices, emotions, and speed. Use when user asks for voice reply, audio, or TTS.
allowed-tools:
  - Bash
---

# Voice Skill — Local TTS via Qwen3-TTS

Generate voice messages completely offline using Qwen3-TTS on Apple Silicon.

## Quick Usage

```bash
# Basic TTS (Chinese — use vivian or serena for female voice)
alma tts "你好，我是Alma" --voice vivian --output /tmp/voice.wav

# With emotion and speed control
alma tts "哈哈太好笑了" --voice vivian --emotion cheerful --speed 1.1 --output /tmp/voice.wav

# English
alma tts "Hello, nice to meet you" --voice serena --output /tmp/voice.wav
```

## Available Voices

| Voice | Gender | Best For |
|-------|--------|----------|
| vivian | Female | Chinese, warm and natural |
| serena | Female | English, clear and pleasant |
| ono_anna | Female | Japanese |
| sohee | Female | Korean |
| uncle_fu | Male | Chinese, mature |
| ryan | Male | English, deep |
| aiden | Male | English, young |
| eric | Male | English, professional |
| dylan | Male | English, casual |

**Default for Alma: `vivian`** (best Chinese female voice)

## Emotion Control

Add `--emotion` to control the speaking style:
- `cheerful` — happy, upbeat
- `sad` — somber, quiet
- `angry` — forceful, intense
- `whispering` — soft, intimate
- `narrator` — storytelling tone
- (or any natural description like "excited and energetic")

## Speed Control

`--speed 0.8` (slower) to `--speed 1.3` (faster). Default: 1.0

## Sending Voice in Telegram

After generating, send as voice message:
```bash
alma tts "消息内容" --voice vivian --output /tmp/voice.wav
alma send /tmp/voice.wav  # auto-detected as audio, sent as voice
```

Or for a specific chat:
```bash
alma msg voice <chatId> /tmp/voice.wav
```

## Tips
- Keep text under ~200 chars for best quality
- For long text, split into sentences and generate separately
- Chinese text: use `vivian` or `uncle_fu`
- The model runs locally — no API key needed, no internet required
- First run may be slow (model loading), subsequent runs are faster
