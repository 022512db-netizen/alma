# 475: The bot editor forgot what was just saved

**Date:** 2026-12-25
**Reported by:** Ringe (Discord, #general)
**Affects:** desktop, Settings → Bots & Rooms, connected to an Alma Server far away

## What was seen

A bot on a remote Alma Server had to be saved several times before the change
stuck. On this computer one Save was enough.

## Why

After a save the editor did two things in this order:

1. marked itself as not filled in (`loadedBotID = ""`);
2. asked for the list of bots again, in the background.

The next frame filled the fields from the list, which was still the one from
before the save. When the new list came, the editor was already filled in and
didn't look at it. So the save had worked, but the form showed the old values,
and **the next Save wrote those back**. With the server on the same computer
the event about the change usually had the list read before the save's own
answer came, and nothing showed.

The same shape was in three more places:

- **A new bot**: the list didn't have it yet, so the editor fell back to the
  first bot. What was typed next went into the default one.
- **A list already on its way** when the save finished was taken as the answer
  to it: `botsRefresh` does nothing while one is being read.
- **Saving the profile** also filled SOUL.md again, over text not saved yet.

And one that loses more: when SOUL.md or MEMORY.md couldn't be read, the box
was shown empty and could be saved, which would have replaced the file.

## Fix

- The server answers a save with the bot as it now is. That goes into the list
  (`botPut`) and, if the fields weren't touched meanwhile, into the fields. The
  editor isn't filled from the list after a save, and SOUL.md isn't touched.
- `botsChanged` replaces `botsRefresh` after every change made in the app: a
  list asked for before the change is thrown away and another one is read.
- SOUL.md can be typed in and saved only once it has been read
  (`soulReady`); MEMORY.md is shown only then. Otherwise there is a Retry.

## Tests

`settings_bots_slow_test.go` has a server whose list answers with what it held
when it was asked and arrives only when let through. All the profile, new-bot
and SOUL.md cases failed before the fix.

## Lessons

- "Mark as unloaded, then refresh in the background" fills a form from the data
  the change just made old. Use what the write answered.
- A refresh that is skipped because one is running has to leave a note that it
  was asked for.
- Not read is not empty. An editor over a file that couldn't be read must not
  offer Save.
- Local servers hide all of this. Test a settings form with the list held back.
