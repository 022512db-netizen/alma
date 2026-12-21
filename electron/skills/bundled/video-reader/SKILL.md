---
name: video-reader
description: Read, watch, and listen to video/audio files. Default is a local pipeline (speech-to-text transcript + ffmpeg contact sheets + targeted high-res frames) that uploads nothing; Gemini native video understanding (`alma video analyze`) when the user agrees to upload or the task needs motion across frames. Use when a user sends a video/audio and asks about its content, what's in it, what someone said, etc.
tools: [Bash]
description-zh: "看和听视频音频：默认本地转写并截取画面，不上传；需要时用 Gemini 理解视频"
description-ja: "動画や音声を視聴：既定はローカルで文字起こしとフレーム抽出（アップロードなし）、必要なら Gemini で解析"
---

# Video Reader Skill

Two routes. Pick one per the decision flow below; don't run both by reflex.

- **Local pipeline** — transcript + contact sheets + targeted frames. Nothing leaves the machine. Works without a Google provider.
- **Gemini native** — `alma video analyze` uploads the file to the Gemini Files API. Sees motion and hears audio together, but the video leaves the machine and costs tokens (about 1 frame/second for the whole file).

## Decision Flow

1. **The user agreed to upload, or the question is about motion across frames** (how something moves, what happens between two moments, a fast action that stills can't show) → `alma video analyze`.
   - **The task depends on what the audio sounds like, not only what is said** (music: mood, tempo, beats, where a song changes; sound effects; scoring, cutting to the beat, picking or matching background music) → a transcript can't hear it, so use `alma audio analyze` on the extracted track (or `alma video analyze` on the video) when a Google provider is set. Tell the user in one line that the audio goes to Gemini, then do it.
   - Agreement carries over: if the user has said uploading to Gemini is fine (in this chat, in memory, or by asking you to use it before), don't ask again. When they say yes, save it to memory so the next task uses it too.
2. **Otherwise — the default, a private video, or no Google provider** → the local pipeline.
3. **Audio only** ("what did they say", an audio file) → just the transcript step of the local pipeline.
4. If the local pipeline can't answer (no speech-to-text tool and the answer is in the audio, or the question really needs motion), say so and ask before uploading with `alma video analyze`.
5. If `alma video analyze` fails (no Google provider, API error, unsupported format), fall back to the local pipeline.

## Local Pipeline

Work in a temp dir and clean it up at the end:

```bash
WORK=$(mktemp -d /tmp/alma-video-XXXXXX)
ffprobe -v error -show_entries format=duration:stream=codec_type,codec_name,width,height -of json "$VIDEO"
```

`ffprobe` tells you the duration and whether there is an audio stream at all. No audio stream → skip the transcript.

### 1. Transcript (find where things are said)

```bash
ffmpeg -v error -i "$VIDEO" -vn -ac 1 -ar 16000 "$WORK/audio.wav"
```

Then transcribe `$WORK/audio.wav` with a speech-to-text tool **already on this machine**. Alma doesn't ship one, so resolve it — don't assume `whisper` exists:

1. A tool named in memory, USER.md or earlier in the conversation → use it, with the options recorded there.
2. Otherwise look for a common one: `command -v whisper whisper-cli whisper-cpp mlx_whisper mlx-qwen3-asr faster-whisper 2>/dev/null`.
3. None found → tell the user no speech-to-text tool is set up, suggest one for their machine (e.g. `pip install openai-whisper`, or an MLX build on Apple Silicon), and ask whether to install it or to upload with `alma video analyze`. Don't fail silently, and don't install anything without asking.

Ask for timestamped output (JSON/SRT/VTT) so you can jump to moments. Examples — adapt to the tool you found:

```bash
whisper "$WORK/audio.wav" --model turbo --output_format json --output_dir "$WORK"
mlx-qwen3-asr "$WORK/audio.wav" --language Chinese --output-format json
```

Notes:
- A domain hint (`--initial_prompt`, `--context`, …) helps a lot with names and jargon, especially in Chinese. But on a video with no speech it can be "heard" as speech — if a hinted transcript looks suspiciously on-topic, re-run without the hint.
- Music-only or silent videos are common: the information is in on-screen text. A near-empty transcript means "read the frames", not "nothing there".
- Timestamps are segment boundaries, not word-level alignment.

### 2. Contact sheets (overview of the picture)

Sample frames across the whole video and tile them with the time printed on each cell, then Read the sheets. Several dozen frames in 2–3 sheets cost far fewer image tokens than separate frames.

```bash
DUR=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$VIDEO")
# one frame every STEP seconds, ~48 frames total, at least 1s apart
STEP=$(awk -v d="$DUR" 'BEGIN{s=d/48; if(s<1)s=1; printf "%.2f", s}')
ffmpeg -v error -i "$VIDEO" -vf "fps=1/$STEP,scale=480:-1,drawtext=text='%{pts\:hms}':x=8:y=8:fontsize=28:fontcolor=white:box=1:boxcolor=black@0.6,tile=4x4" -q:v 3 "$WORK/sheet-%02d.jpg"
ls "$WORK"/sheet-*.jpg
```

If `drawtext` isn't available in this ffmpeg build, drop that filter and work out times from the cell position: cell n (from 0) of sheet k (from 1) is at `((k-1)*16 + n) * STEP` seconds.

For a short video, or when something happens fast, lower `STEP`.

### 3. Targeted frames (the details)

For a moment the transcript or a sheet points to, take one full-resolution frame:

```bash
ffmpeg -v error -ss 83.5 -i "$VIDEO" -frames:v 1 -vf scale=1500:-1 "$WORK/at-83.5.jpg"
```

Use this to read on-screen text, UI, code or small details a sheet cell is too small for.

### Clean up

```bash
rm -rf "$WORK"
```

## Gemini Native (`alma video analyze`, `alma audio analyze`)

```bash
alma video analyze "/path/to/video.mp4" "Describe what's happening in this video"
alma video analyze "/path/to/video.mp4" "What language are they speaking? Summarize what they said"
alma video analyze "/path/to/video.mp4" "Transcribe all spoken words in this video"
```

Uploads to the Gemini Files API; needs a Google provider. Works with mp4, mov, webm, avi, mkv, m4v, 3gp, up to 2GB. Best when the user is fine with uploading and the answer depends on motion, or on picture and sound together.

For sound alone, upload just the audio track (smaller, and the model listens instead of watching):

```bash
ffmpeg -v error -i "$VIDEO" -vn -ac 2 -b:a 128k "$WORK/audio.mp3"
alma audio analyze "$WORK/audio.mp3" "Describe the music: genre, mood, BPM, and the timestamps where sections change or the beat drops"
```

`alma audio analyze` takes mp3, wav, aiff, aac/m4a, ogg/opus and flac.

## When the usual way doesn't work

Don't quietly drop part of the task. If you can't hear or see something the task depends on, never mute, cut or ignore that track to get around it: use the route above that can (the user set up a Google provider for exactly this), or tell the user what is missing and ask.
