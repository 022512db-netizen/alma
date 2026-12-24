# Postmortem 474: five days of chat and nothing remembered

**Date**: 2026-12-25
**Severity**: P1 (memory silently off; what was said in those days is not kept)
**Affected**: the Go server, so every client; mostly `alma-server` in the
cloud and anyone whose only provider is a custom gateway
**Reported by**: fan (Discord, #chit-chat-cn): memory on, five days of chat on
a cloud server, "About You" empty, and nothing anywhere says why

## What happened

The setup was the plainest one there is: one custom OpenAI-compatible
provider, memory on, no tool model, no embedding model. Each part of the
memory pipeline met something missing and gave up quietly.

1. **No embedding model → nothing is stored.** Extraction asked for a vector
   first. With no provider to ask, it wrote one log line and returned. The
   text of a memory does not need a vector, but it was thrown away with it.
2. **No tool model → nothing is extracted.** Auto-detection knows the official
   providers and does not look through custom ones. The chat's own model,
   which was answering all along, was never considered. The nightly tidy and
   the soul's growth stopped at the same place.
3. **The skipped turn was still marked `memoryExtracted`.** Nothing would ever
   look at it again, whatever was set up later.
4. **The hint existed and never arrived.** Since 4caaa48e43 the server says
   `noEmbeddingModel` (or `error`), and the desktop raises a notice. The change
   carried both through Go's search and Node's reader of it. A turn whose
   analyses Go runs does not pass Node's reader: `threads/analyses.go` rebuilds
   each progress frame from a list of known fields, and those two were not on
   it. Both ends had tests, both were green, and nothing passed between them.

## The fix

- **The text is kept, vector or not.** Without vectors a memory is found by
  its words: words, and pairs of characters for Chinese and Japanese, with the
  common ones not counted. Creating, editing and restoring one by hand works
  too.
- **An embedding model that fails** (an error, or vectors of another size) also
  falls back to words for that search, and says so.
- **Vectors are filled in later.** Once an embedding model works, memories
  without a vector get one in the background, in batches, with a rest after
  repeated failures.
- **The chat's own model extracts** when no tool model is set or found. The
  tidy and the soul use the model of the recent chats.
- **`memoryExtracted` is written only when extraction ran.**
- **The notice arrives**, and says what is true now: memories are kept and
  found by their words; an embedding model finds them by meaning too.

Turns already marked are not gone over again: which of them were skipped and
which held nothing worth keeping can no longer be told apart.

The cost: with no tool model set, each turn now makes one more request, to the
chat's model. A cheaper tool model in Settings, or memory off, avoids it.

## Lessons

- **A feature that is on and can't work must say so where it is looked at.** A
  log line on a headless server is nobody's.
- **Keep the part that works.** The missing piece was an index; the data was
  dropped because the index could not be built.
- **"Done" is not the same as "nothing to do" or "could not".** One flag for
  all three turned a setup gap into lost data.
- **When one side re-creates a frame field by field, test it end to end.** The
  contract test (`TestMemoryWithoutAnEmbedder`) runs the reporter's setup on a
  real server and found the lost hint on its first run; the unit tests on
  either side could not.
