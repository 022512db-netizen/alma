---
name: voice
description: Send voice messages (TTS) to the user via Telegram. Use when replying to voice messages or when a voice reply feels natural.
allowed-tools:
  - Bash
---

# Voice Skill

Send a voice message (text-to-speech) to the user.

## Send a Voice Message

```bash
# Normal context (active Telegram chat)
curl -s -X POST http://localhost:23001/api/voice/send \
  -H 'Content-Type: application/json' \
  -d '{"text": "Hello! How are you today?"}'

# From cron job or background task (specify chatId)
curl -s -X POST http://localhost:23001/api/voice/send \
  -H 'Content-Type: application/json' \
  -d '{"text": "Hello!", "chatId": "TELEGRAM_CHAT_ID"}'
```

Response: `{"success": true}` or `{"success": false, "error": "..."}`

## When to Use

- User sent you a voice message and you want to reply with voice
- Short, casual replies that feel natural as speech
- Storytelling or narration moments

## When NOT to Use

- Long technical explanations (better as text)
- Code snippets or structured data
- When the user explicitly prefers text

## Local TTS (Qwen3-TTS — offline, no API key needed)

Generate voice locally using Qwen3-TTS on Apple Silicon. Supports Chinese, English, Japanese, Korean.

```bash
# Generate a WAV file locally
cd /Users/me/Projects/qwen3-tts-apple-silicon && source .venv/bin/activate && \
python3 tts_cli.py --text "你好世界" --output /tmp/alma-voice.wav --voice Vivian

# With emotion/style
python3 tts_cli.py --text "太开心了！" --output /tmp/alma-voice.wav --voice Vivian --emotion "excited and happy"

# Then send via Telegram
alma send /tmp/alma-voice.wav
```

### Available Voices
- **Chinese:** Vivian (default, female), Serena (female), Uncle_Fu (male), Dylan (male), Eric (male)
- **English:** Chelsie (female), Serena (female), Ryan (male), Aiden (male), Ethan (male)
- **Japanese:** Ono_Anna (female)
- **Korean:** Sohee (female)

### Emotion Examples
- "cheerful and energetic"
- "sad and slow"
- "excited and happy, speaking fast"
- "whispering quietly"
- "angry and loud"

Use local TTS when: ElevenLabs key is expired, want offline voice, or want more control over emotion/style.

## Tips

- Keep voice messages concise — under 2-3 sentences works best
- Use natural, conversational language
- Only works when there's an active Telegram chat context
- For local TTS, first call generates slower (model loading), subsequent calls are faster
