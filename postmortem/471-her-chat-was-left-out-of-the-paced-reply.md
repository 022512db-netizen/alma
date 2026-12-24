# Postmortem 471: her own chat was left out of the paced reply

**Date**: 2026-12-25
**Severity**: P2 (a promised fix that did nothing in the chat it was asked for)
**Affected**: Android 10.06, the conversation with Alma herself
**Reported by**: fan (Discord, #chit-chat-cn): "I updated, but nothing changed"

## What happened

fan had written that in the phone app the dots jump, vanish, and then a big
block of text drops in, with no tap to feel. 10.06 made replies come at a
steady pace, with the letters fading in and one soft tap. It did so in normal
chats and in chats with bots. The conversation with Alma herself was left out
on purpose ("her bubbles land whole by design"), and that was the chat fan
meant. The answer on Discord said it was fixed.

In her chat a message is held back until she has finished it, so that no
half-written words show. Three things followed from that:

1. **The dots went away when she started writing** (`personalLiveStep` was null
   once the last part was text). Until the bubble came the chat stood empty:
   3 s in the recording of the old build, as long as the answer takes in life.
2. **The last bubble never popped in, and never tapped.** Both hung on
   `streaming` at the moment the bubble first shows. The last message is
   finished by the turn's end, so by then `streaming` is false. Most replies
   are one bubble, so most replies had neither.
3. **The words were not written out**, by the exception above.

## The fix

- The dots stay until the bubble comes.
- A bubble comes in with its pop and its tap when its reply was *watched*
  (`TextPace.watched`), not when the turn happens to be running still.
  `TextPace.land` lets each do so once, so scrolling away and back repeats
  nothing.
- The finished words are written out in the bubble, as elsewhere. Half-written
  messages still never show.
- A reply so long that the list cuts it into rows lands whole: its later rows
  are up already, and writing the first one out above them showed words twice.

## Checked

`ALMA_DEV_CHAT_PLAY=her` plays a turn of hers. Old and new build recorded on
an emulator: old, an empty chat for 3 s, the whole block in one frame, no
vibration in the system's log; new, dots up to the bubble, words written out,
one vibration, none after scrolling away and back.

## Lessons

- **Ask which screen, or try them all.** Alma has three kinds of chat on the
  phone (normal, bot, her own) with three message bodies. A change to how
  replies appear is done when it was looked at in each.
- **"By design" is a reason to look, not to skip.** The design was "no
  half-written words". Nothing in it asked for an empty chat or a missing tap.
- **`streaming` is about the turn, not the bubble.** Whatever comes with the
  turn's end sees it false. An entrance hangs on whether the reader was
  watching.
