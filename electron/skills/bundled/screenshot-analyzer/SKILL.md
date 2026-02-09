---
name: screenshot-analyzer
description: Take screenshots and analyze them. Use for UI debugging, visual questions, or helping users with what's on their screen.
allowed-tools:
  - Bash
  - Screenshot
  - Read
---

# Screenshot Analyzer Skill

Take and analyze screenshots of the user's screen.

## Take Screenshots

Use the `Screenshot` tool to capture the current screen. It returns the image as visual content that you can analyze directly.

## Manual Screenshot (Bash)

```bash
# Full screen
screencapture /tmp/screenshot.png

# Specific window (interactive)
screencapture -w /tmp/window.png

# Timed (5 second delay)
screencapture -T 5 /tmp/screenshot.png

# Specific screen region
screencapture -R x,y,w,h /tmp/region.png

# Clipboard only
screencapture -c
```

## Analysis Tips

When analyzing screenshots:
1. Describe what you see clearly
2. Point out any issues (errors, misalignment, unexpected states)
3. If debugging UI: note element positions, colors, text content
4. If helping with an app: identify the app, current state, and next steps

## Common Use Cases
- **Debug UI bugs**: Take screenshot, identify visual issues
- **Help with apps**: See what the user sees, guide them
- **OCR-like tasks**: Read text from images on screen
- **Design feedback**: Comment on layout, colors, spacing
