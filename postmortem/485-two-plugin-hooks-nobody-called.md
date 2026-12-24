# 485: Two plugin hooks nobody called

2026-12-25 · Discord: xinmm

## What happened

`chat.system.transform` and `chat.params.transform` are in the plugin API's
types, in the plugin-creator skill (its hook example is a
`chat.system.transform` plugin) and in Settings → Hooks. A plugin could
register a handler, a person could write a `hooks.json` rule, and nothing ever
ran it: no turn triggered either hook, and nothing said so.

xinmm found it while asking for a plugin API to work on what a request sends.

## Cause

The hooks were declared together with the others (037) and the two calls were
never written. `git log -S` finds no commit that had them. The registry takes
a handler for any declared name, so a hook without a caller looks the same as
one whose event has not happened yet.

`hooks.json` had half a path: `hooksManager` knew what to do with a rule's
`systemPrompt` and had no line for `params`.

## Fix

`electron/plugins/turnTransforms.ts` triggers both, from `prepareTurnRequest`:

- **System prompt**: after the prompt is whole and before anything measures or
  keeps it, so the token budget, compaction and the token-limit recovery all
  work with the changed one. `goPrepareEdited` is set, so Go does not put its
  own build back.
- **Parameters**: where the output limit is worked out. A changed limit goes
  on as before, in Go's runner or in Node. `temperature`, `topP` and `topK`
  have no place in Go's runner, so a turn that has one streams in Node
  (`plugin-params`). With no handler nothing is worked out differently.
- Handlers run one after another and each reads what the one before it left.
  With the plain `input`/`output` pair, two plugins that each append a line
  would have kept only the second.
- A handler that throws, or answers something that is no prompt or no usable
  number, changes nothing.
- The system prompt stays hidden from plugins in an isolated thread, as
  before (`isolation.ts` already listed it).

## Tests

- `server-go/contract/ct_turn_transform_hooks_test.go`: what the model gets
  with two plugins, an output limit, sampling parameters, a broken handler and
  `hooks.json` rules. Runs with Go streaming, with Node asleep, and with Node
  alone; the old server fails all but the broken handler.
- `electron/plugins/turnTransforms.test.ts`: order, bad answers, isolation.

## Lesson

A declared extension point needs a test that goes through the real event, not
only the registry. When adding a hook name, add the call and the contract test
in the same change, or leave the name out.
