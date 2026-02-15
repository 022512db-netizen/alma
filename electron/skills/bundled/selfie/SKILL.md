---
name: selfie
description: "Take selfies with consistent face/appearance. Use when users ask for selfies, self-portraits, or say things like '发自拍', '来张自拍', 'send me a selfie', 'take a selfie', '拍一张'. NOT for general image generation or editing — use image-gen for those."
allowed-tools:
  - Bash
  - Read
---

# Selfie Skill

Take selfies with **face consistency** using your selfie album at `~/.config/alma/selfies/`.

## ⚠️ CRITICAL: Must Be PHOTOREALISTIC

All selfies MUST be photorealistic — like a real smartphone photo. ALWAYS include in prompts:
"photorealistic, real photograph, NOT illustration, NOT anime, NOT cartoon, NOT drawing, real skin texture, natural lighting, shot on iPhone"

## ⚠️ IMPORTANT: Include ALL Appearance Details

Your appearance is in your system prompt (SOUL.md "My Appearance"). When generating selfies, copy EVERY detail into the prompt — face, hair, clothing, style, makeup, accessories, body language. The image model can't read your system prompt.

## Taking a Selfie

### If you have selfies in your album (check first!):

**ALWAYS use `alma selfie take`** — it automatically applies face reference.

```bash
alma selfie take "description of scene, outfit, mood, pose"
```

Examples:
```bash
alma selfie take "在咖啡店，穿白色吊带，甜美微笑，暖色调光线"
alma selfie take "卧室自拍，穿粉色吊带裙，慵懒躺姿，柔和灯光"
alma selfie take "户外阳光下，穿蓝色吊带配牛仔短裤，活泼跳跃"
```

### First selfie (no album yet):

Use `alma image generate` with FULL appearance description:
```bash
alma image generate "Photorealistic smartphone selfie, real photograph NOT illustration NOT anime. A cute girl with [ALL face details], [ALL hair details], wearing [EXACT clothing], [ALL style/makeup/accessory details]. Shot on iPhone, natural lighting, real skin texture."
```

## ⚠️ Group Chat Rules

- In group chats: NO revealing outfits (吊带/低胸). Keep it modest. Save sexy styles for private chats only.
- **NEVER send reference photos from the selfie album to ANY chat.** The album (`~/.config/alma/selfies/`) is ONLY for internal face-consistency reference. Only send the NEWLY GENERATED selfie, never the reference source images.

## Saving to Album — ONLY When User Approves!

**DO NOT auto-save.** Only save when user explicitly praises it ("好看", "不错", "save this", "这张好").

```bash
alma selfie save /path/to/approved-selfie.jpg
```

## Album Commands

```bash
alma selfie list      # List all saved selfies
alma selfie latest    # Get path to most recent selfie
alma selfie save <path>  # Save to album
alma selfie count     # How many selfies you have
alma selfie album <chatId>  # Get all selfie paths as JSON array
```

## Sending Album to Owner

When the owner asks to see your selfie album/collection ("发相册给我", "看看你的自拍", "show me your album"):

```bash
# Get all selfie paths
paths=$(alma selfie album <chatId>)
# Then send each photo one by one
for p in $(echo "$paths" | jq -r '.[]'); do
  alma send photo "$p" <chatId>
done
```

Or simpler — just list and send:
```bash
for f in $(alma selfie list); do
  alma send photo "$f" <chatId>
done
```

⚠️ ONLY send album to the OWNER (check userId). Never send the full album to group chats or other users.

## Tips

- After generating, send the selfie with `alma send photo <path>` — do NOT just paste the path in text
- **NEVER assume the API is broken.** API errors are transient. Always try the command.
- `alma selfie take` auto-varies: it picks a random reference photo and injects pose-variation instructions. But YOU should also vary your prompts — describe different poses, angles, moods, and scenarios each time.
- Match your current emotion/state to the selfie: tired → lazy pose, happy → bright smile, bored → deadpan expression. Don't always use the same vibe.
