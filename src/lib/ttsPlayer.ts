/**
 * Gapless streaming Text-to-Speech player for the in-app "Read Aloud" feature.
 *
 * Port of the reference `tts-player.ts`. Synthesizes a reply sentence-by-
 * sentence (keeping a few requests in flight), decodes each chunk with the Web
 * Audio API and schedules them back-to-back for seamless playback. A module-
 * level state machine drives the speaker button UI via `useTtsStatus`.
 */

import { useSyncExternalStore } from 'react';
import { ttsSpeechApiClient } from '@/services/ttsSpeechApiClient';

export type TtsStatus = 'idle' | 'loading' | 'playing';

interface TtsState {
    activeId: string | null;
    status: TtsStatus;
}

type SynthesisResult = { ok: true; audio: string } | { ok: false; error: unknown };

let state: TtsState = { activeId: null, status: 'idle' };
let audioCtx: AudioContext | null = null;
let masterGain: GainNode | null = null;
let scheduled: AudioBufferSourceNode[] = [];
let playbackGen = 0;
let suspendTimer: number | null = null;
const listeners = new Set<() => void>();

const STOP_RAMP_SECONDS = 0.03;
const TEARDOWN_DELAY_MS = 100;
const SUSPEND_AFTER_IDLE_MS = 5000;

function emit(): void {
    listeners.forEach(l => l());
}

function setState(next: TtsState): void {
    state = next;
    emit();
}

function getAudioContext(): AudioContext {
    if (!audioCtx || audioCtx.state === 'closed') {
        audioCtx = new AudioContext();
    }
    return audioCtx;
}

function scheduleIdleSuspend(): void {
    if (suspendTimer !== null) {
        window.clearTimeout(suspendTimer);
    }
    suspendTimer = window.setTimeout(() => {
        suspendTimer = null;
        if (state.status === 'idle' && audioCtx && audioCtx.state === 'running') {
            audioCtx.suspend().catch(() => {});
        }
    }, SUSPEND_AFTER_IDLE_MS);
}

function reset(): void {
    playbackGen++;
    const ctx = audioCtx;
    const gain = masterGain;
    const sources = scheduled;
    masterGain = null;
    scheduled = [];
    setState({ activeId: null, status: 'idle' });
    if (!ctx || ctx.state === 'closed') return;

    try {
        if (gain) {
            gain.gain.setValueAtTime(gain.gain.value, ctx.currentTime);
            gain.gain.linearRampToValueAtTime(0, ctx.currentTime + STOP_RAMP_SECONDS);
        }
    } catch {
        // ignore
    }
    window.setTimeout(() => {
        for (const src of sources) {
            try {
                src.onended = null;
                src.stop();
                src.disconnect();
            } catch {
                // ignore
            }
        }
        try {
            gain?.disconnect();
        } catch {
            // ignore
        }
    }, TEARDOWN_DELAY_MS);
    scheduleIdleSuspend();
}

/** Stop any in-flight or playing speech. Safe to call when idle. */
export function stopSpeaking(): void {
    if (state.status !== 'idle') {
        reset();
    }
}

const prewarmingTexts = new Set<string>();
export function prewarmTtsForText(text: string): void {
    if (!text || prewarmingTexts.has(text)) return;
    prewarmingTexts.add(text);
    ttsSpeechApiClient
        .prewarm(text)
        .catch(() => {})
        .finally(() => {
            prewarmingTexts.delete(text);
        });
}

function base64ToArrayBuffer(b64: string): ArrayBuffer {
    const bin = atob(b64);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) {
        bytes[i] = bin.charCodeAt(i);
    }
    return bytes.buffer;
}

async function playPipeline(id: string, sentences: string[], gen: number): Promise<void> {
    const ctx = getAudioContext();
    if (suspendTimer !== null) {
        window.clearTimeout(suspendTimer);
        suspendTimer = null;
    }
    const gain = ctx.createGain();
    gain.connect(ctx.destination);
    masterGain = gain;
    try {
        await ctx.resume();
    } catch {
        // ignore
    }

    const LOOKAHEAD = 3;
    const pending: Array<Promise<SynthesisResult> | undefined> = new Array(sentences.length);
    const kick = (i: number) => {
        if (i < sentences.length && !pending[i]) {
            pending[i] = ttsSpeechApiClient.synthesize(sentences[i]).then(
                audio => ({ ok: true, audio }) as SynthesisResult,
                (error: unknown) => ({ ok: false, error }) as SynthesisResult
            );
        }
    };
    for (let i = 0; i < LOOKAHEAD; i++) kick(i);

    let nextStart = ctx.currentTime;
    let started = false;
    let pipelineFinished = false;
    let activeSources = 0;
    let lastSynthesisError: unknown;
    const finishIfComplete = () => {
        if (pipelineFinished && activeSources === 0 && state.activeId === id && playbackGen === gen) {
            reset();
        }
    };

    for (let i = 0; i < sentences.length; i++) {
        const result = await pending[i]!;
        if (state.activeId !== id || playbackGen !== gen) return;
        if (!result.ok) {
            lastSynthesisError = result.error;
            kick(i + LOOKAHEAD);
            continue; // skip a chunk that failed to synthesize
        }
        kick(i + LOOKAHEAD);

        let buffer: AudioBuffer;
        try {
            buffer = await ctx.decodeAudioData(base64ToArrayBuffer(result.audio));
        } catch {
            continue;
        }
        if (state.activeId !== id || playbackGen !== gen) return;

        const src = ctx.createBufferSource();
        src.buffer = buffer;
        src.connect(gain);
        const startAt = Math.max(nextStart, ctx.currentTime);
        src.start(startAt);
        nextStart = startAt + buffer.duration;
        scheduled.push(src);
        activeSources++;
        src.onended = () => {
            activeSources--;
            finishIfComplete();
        };

        if (!started) {
            started = true;
            setState({ activeId: id, status: 'playing' });
        }
    }

    if (state.activeId !== id || playbackGen !== gen) return;
    pipelineFinished = true;
    if (!started) {
        reset();
        if (lastSynthesisError) {
            throw lastSynthesisError;
        }
        return;
    }
    finishIfComplete();
}

/**
 * Toggle speech for a message. Clicking the currently active (loading or
 * playing) message stops it; clicking any other message stops the previous one
 * and speaks the new text, streamed gaplessly.
 */
export async function toggleSpeak(id: string, text: string): Promise<void> {
    if (state.activeId === id && state.status !== 'idle') {
        reset();
        return;
    }
    reset();
    const gen = playbackGen;
    setState({ activeId: id, status: 'loading' });

    let sentences: string[];
    try {
        sentences = await ttsSpeechApiClient.split(text);
    } catch (err) {
        if (state.activeId === id && playbackGen === gen) {
            setState({ activeId: null, status: 'idle' });
        }
        throw err;
    }

    if (state.activeId !== id || playbackGen !== gen) return;
    if (sentences.length === 0) {
        reset();
        return;
    }
    await playPipeline(id, sentences, gen);
}

function subscribe(cb: () => void): () => void {
    listeners.add(cb);
    return () => {
        listeners.delete(cb);
    };
}

function getSnapshot(): TtsState {
    return state;
}

/** React hook: returns the TTS status for a given message id. */
export function useTtsStatus(id: string): TtsStatus {
    const snap = useSyncExternalStore(subscribe, getSnapshot);
    return snap.activeId === id ? snap.status : 'idle';
}

let autoSpeakSeq = 0;

/**
 * Speak text with a fresh id on every call — for automatic, non-toggle
 * playback (auto-read replies, notifications) that has no manual speaker
 * button to toggle against. A repeat of the SAME text never matches the active
 * id, so it interrupts the previous auto-speech and plays instead of going
 * silent. The id is internal (no UI subscribes to it via useTtsStatus).
 */
export async function speakOnce(text: string): Promise<void> {
    const trimmed = text?.trim();
    if (!trimmed) return;
    autoSpeakSeq += 1;
    await toggleSpeak(`auto-speak:${autoSpeakSeq}`, trimmed);
}
