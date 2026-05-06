/**
 * Tasteful notification chime synthesised on the fly via Web Audio.
 *
 * Why synthesise instead of shipping an MP3:
 *   - No asset / packaging / licensing overhead
 *   - Identical on macOS / Windows / Linux
 *   - Ships ~0 bytes; the real audio cost is one AudioContext per ping
 *
 * The "expensive" feel comes from three things:
 *   1. **Sine carriers**, not square/saw — keeps it clean, not video-gamey
 *   2. **Bell-shaped envelope** — fast attack, exponential decay (mimics a
 *      struck object, which the human ear instantly reads as "physical")
 *   3. **Octave + fifth voicing** with tiny detune — fills out the spectrum
 *      so it sounds like a real chime, not a single tone
 *
 * Tuned to ~580ms total, peak gain 0.18; quiet enough to not annoy when
 * notifications stack, bright enough to register without being startling.
 */

let sharedCtx: AudioContext | null = null;

function getCtx(): AudioContext | null {
    if (typeof window === 'undefined' || !window.AudioContext) return null;
    if (!sharedCtx) sharedCtx = new AudioContext();
    // Browsers suspend the context if it was created before user gesture;
    // resume() is a no-op if already running.
    if (sharedCtx.state === 'suspended') void sharedCtx.resume();
    return sharedCtx;
}

interface VoiceOpts {
    /** Pitch in Hz */
    freq: number;
    /** Seconds from `now` until the note attacks */
    delay: number;
    /** Total decay length in seconds */
    decay: number;
    /** Peak gain (0..1) */
    peak: number;
    /** Tiny pitch offset in cents for chorus thickness; pass 0 to disable */
    detuneCents?: number;
}

function strikeVoice(ctx: AudioContext, master: GainNode, opts: VoiceOpts) {
    const { freq, delay, decay, peak, detuneCents = 0 } = opts;
    const start = ctx.currentTime + delay;

    const osc = ctx.createOscillator();
    osc.type = 'sine';
    osc.frequency.value = freq;
    osc.detune.value = detuneCents;

    // A gentle low-pass that closes slightly during decay gives the tone a
    // "darkening as it fades" quality — like a real bell losing energy in
    // its high partials first.
    const filter = ctx.createBiquadFilter();
    filter.type = 'lowpass';
    filter.frequency.setValueAtTime(freq * 6, start);
    filter.frequency.exponentialRampToValueAtTime(freq * 1.5, start + decay);
    filter.Q.value = 0.7;

    const gain = ctx.createGain();
    gain.gain.setValueAtTime(0, start);
    gain.gain.linearRampToValueAtTime(peak, start + 0.006); // 6ms attack
    // exponentialRampToValueAtTime can't reach 0; ramp to a tiny epsilon
    gain.gain.exponentialRampToValueAtTime(0.0001, start + decay);

    osc.connect(filter).connect(gain).connect(master);
    osc.start(start);
    osc.stop(start + decay + 0.05);
}

/**
 * Play the notification chime. Safe to call any number of times — old
 * voices keep ringing as they decay so rapid calls overlap pleasingly
 * rather than cutting each other off.
 *
 * Pass `volume` (0..1) to adjust globally. Defaults to 0.18 — quiet
 * enough that stacked notifications don't add up to noise.
 */
export function playNotificationChime(volume = 0.18): void {
    const ctx = getCtx();
    if (!ctx) return;

    const master = ctx.createGain();
    master.gain.value = Math.max(0, Math.min(1, volume));
    master.connect(ctx.destination);

    // Two-note "ting → ling" — A5 then E6 (a perfect fifth up).
    // Each note is doubled an octave higher at low gain to add air;
    // tiny detune (±4 cents) on the lower voice gives chorus warmth.
    const A5 = 880;
    const E6 = 1318.5;

    // First strike — fundamental + octave
    strikeVoice(ctx, master, { freq: A5, delay: 0, decay: 0.55, peak: 1.0, detuneCents: -4 });
    strikeVoice(ctx, master, { freq: A5, delay: 0, decay: 0.55, peak: 0.5, detuneCents: +4 });
    strikeVoice(ctx, master, { freq: A5 * 2, delay: 0, decay: 0.45, peak: 0.18 });

    // Second strike — same recipe, a fifth up, slightly later & slightly louder
    strikeVoice(ctx, master, { freq: E6, delay: 0.11, decay: 0.6, peak: 1.0, detuneCents: -4 });
    strikeVoice(ctx, master, { freq: E6, delay: 0.11, decay: 0.6, peak: 0.5, detuneCents: +4 });
    strikeVoice(ctx, master, { freq: E6 * 2, delay: 0.11, decay: 0.5, peak: 0.18 });
}
