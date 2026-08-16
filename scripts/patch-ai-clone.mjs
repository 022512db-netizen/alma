#!/usr/bin/env node
/**
 * De-clone the AI SDK's readUIMessageStream hot path.
 *
 * ai@7.0.30's readUIMessageStream enqueues `structuredClone(state.message)`
 * for EVERY stream chunk — a deep copy of the whole assistant message,
 * accumulated tool results included. On long tool-heavy turns the message
 * grows to tens of MB, so the per-chunk clone turns into an allocation storm
 * (16MB × ~20 chunks/s was measured live via the in-app allocation profiler,
 * Sentry `high-memory-alloc-profile`) that walks the MAIN process into V8's
 * 4GB heap ceiling: `MarkCompactCollector: young object promotion failed`,
 * app gone (user-supplied Crashpad dump, 0.0.971).
 *
 * Alma's consumers don't need the copies: every reader goes through
 * coalesceLatest() and treats the yielded message as CURRENT STATE (deltas
 * are computed by diffing), so yielding the live state object is correct —
 * and it also lets the in-place tool/reasoning annotations persist instead
 * of being re-stamped onto a fresh clone each yield.
 *
 * Runs from postinstall (before electron-rebuild). Idempotent. HARD-FAILS
 * if the pattern is missing and not already patched, so an `ai` upgrade can
 * never silently reintroduce the clone storm — whoever bumps the dependency
 * must re-verify this site.
 */
import { readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const target = require.resolve('ai').replace(/\\/g, '/');

const CLONED = 'controller == null ? void 0 : controller.enqueue(structuredClone(state.message));';
const LIVE = 'controller == null ? void 0 : controller.enqueue(state.message);';

const source = readFileSync(target, 'utf8');

if (source.includes(LIVE) && !source.includes(CLONED)) {
    console.log('[patch-ai-clone] already patched:', target);
    process.exit(0);
}

const occurrences = source.split(CLONED).length - 1;
if (occurrences !== 1) {
    console.error(
        `[patch-ai-clone] expected exactly 1 occurrence of the readUIMessageStream clone site in ${target}, found ${occurrences}.\n` +
            'The ai package changed — re-verify readUIMessageStream and update this script (see the header for why this must not be skipped).'
    );
    process.exit(1);
}

writeFileSync(target, source.replace(CLONED, LIVE));
console.log('[patch-ai-clone] removed per-chunk structuredClone in', target);
