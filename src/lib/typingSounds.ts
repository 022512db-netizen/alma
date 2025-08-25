export interface TypingSoundConfig {
    enabled: boolean;
    volume: number;
    pitch: number;
    speed: number;
    style: 'soft' | 'animalese';
}

class TypingSoundManager {
    private audioContext: AudioContext | null = null;
    private isPlaying = false;
    private playbackTimer: NodeJS.Timeout | null = null;
    private textScheduler: NodeJS.Timeout | null = null;
    private textMode = false;
    private textQueue: string[] = [];
    private lastPitchHz = 440;
    private currentConfig: TypingSoundConfig = {
        enabled: true,
        volume: 0.3,
        pitch: 1.0,
        speed: 1.0,
        style: 'animalese',
    };

    constructor() {
        this.initializeAudioContext();
    }

    private initializeAudioContext() {
        try {
            const AudioContextConstructor = window.AudioContext || (window as typeof window & { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
            this.audioContext = new AudioContextConstructor();
        } catch (error) {
            console.warn('Audio context not supported:', error);
        }
    }

    // Character-driven Animalese scheduler
    private scheduleNextCharTick() {
        if (!this.textMode || !this.audioContext) return;

        const cfg = this.currentConfig;
        // Compute pacing from speed, clamp to keep rhythm (not too dense)
        const baseInterval = 95 / Math.max(0.5, Math.min(2, cfg.speed)); // ms
        const jitter = Math.random() * 22 - 11; // +-11 ms
        const next = Math.max(28, baseInterval + jitter);

        this.textScheduler = setTimeout(() => {
            if (!this.textMode) return;

            const ch = this.textQueue.shift();
            if (ch) {
                this.createAnimaleseSyllable(ch);
            }

            // If queue is too long, drop some to avoid audio backlog
            if (this.textQueue.length > 120) {
                this.textQueue.splice(0, this.textQueue.length - 120);
            }

            // Keep ticking while in text mode
            this.scheduleNextCharTick();
        }, next);
    }

    // Map char to pleasant pitch (pentatonic around alto range)
    private charToPitchHz(ch: string): number {
        const scale = [392, 440, 494, 587, 659]; // G4 A4 B4 D5 E5
        const c = ch.toLowerCase().charCodeAt(0) || 0;
        const idx = c % scale.length;
        let base = scale[idx];
        // Nudge vowels a bit brighter
        if ('aeiou'.includes(ch.toLowerCase())) base *= 1.06;
        // Smooth transitions: blend with last used pitch
        const blended = this.lastPitchHz * 0.35 + base * 0.65;
        this.lastPitchHz = blended;
        return blended * this.currentConfig.pitch;
    }

    private vowelFormants(ch: string): [number, number] {
        const l = ch.toLowerCase();
        if (l === 'a') return [800, 1200];
        if (l === 'e') return [500, 2100];
        if (l === 'i') return [300, 2400];
        if (l === 'o') return [500, 900];
        if (l === 'u') return [350, 800];
        // Default gentle pair
        return [700, 1100];
    }

    private createAnimaleseSyllable(ch: string) {
        if (!this.audioContext || !this.currentConfig.enabled) return;
        try {
            const oscillator = this.audioContext.createOscillator();
            const gainNode = this.audioContext.createGain();

            const formant1 = this.audioContext.createBiquadFilter();
            const formant2 = this.audioContext.createBiquadFilter();
            oscillator.connect(formant1);
            oscillator.connect(formant2);
            formant1.connect(gainNode);
            formant2.connect(gainNode);
            gainNode.connect(this.audioContext.destination);

            oscillator.type = 'square';
            const now = this.audioContext.currentTime;
            const base = this.charToPitchHz(ch);
            oscillator.frequency.setValueAtTime(base, now);
            // Small glide upward, stronger for vowels
            const glide = 'aeiou'.includes(ch.toLowerCase()) ? 1.12 : 1.06;
            const dur = 0.085;
            oscillator.frequency.linearRampToValueAtTime(base * glide, now + dur * 0.6);

            const [f1, f2] = this.vowelFormants(ch);
            formant1.type = 'bandpass';
            formant1.frequency.setValueAtTime(f1, now);
            formant1.Q.value = 9;
            formant2.type = 'bandpass';
            formant2.frequency.setValueAtTime(f2, now);
            formant2.Q.value = 6.5;

            // Envelope: slightly stronger presence for readability
            const peak = Math.min(1, this.currentConfig.volume * 1.6);
            gainNode.gain.setValueAtTime(0, now);
            gainNode.gain.linearRampToValueAtTime(peak, now + 0.012);
            gainNode.gain.exponentialRampToValueAtTime(0.008, now + dur);

            oscillator.start(now);
            oscillator.stop(now + dur);
        } catch (e) {
            console.warn('Failed to create animalese syllable:', e);
        }
    }

    private async resumeAudioContext() {
        if (this.audioContext?.state === 'suspended') {
            await this.audioContext.resume();
        }
    }

    private createTypingSound(frequency: number, duration: number = 0.08): void {
        if (!this.audioContext || !this.currentConfig.enabled) return;

        try {
            const oscillator = this.audioContext.createOscillator();
            const gainNode = this.audioContext.createGain();

            // Build filter graph per style and end at gainNode

            // Configure sound based on style
            switch (this.currentConfig.style) {
                case 'soft': {
                    const filter = this.audioContext.createBiquadFilter();
                    filter.type = 'lowpass';
                    filter.frequency.setValueAtTime(800, this.audioContext.currentTime);
                    oscillator.type = 'sine';
                    oscillator.frequency.setValueAtTime(frequency * this.currentConfig.pitch * 0.5, this.audioContext.currentTime);
                    oscillator.connect(filter);
                    filter.connect(gainNode);
                    break;
                }
                case 'animalese': {
                    // Square wave + dual formants in parallel, tiny glide
                    const f1 = this.audioContext.createBiquadFilter();
                    const f2 = this.audioContext.createBiquadFilter();
                    f1.type = 'bandpass';
                    f2.type = 'bandpass';
                    const now = this.audioContext.currentTime;
                    const base = frequency * this.currentConfig.pitch;
                    oscillator.type = 'square';
                    oscillator.frequency.setValueAtTime(base, now);
                    oscillator.frequency.linearRampToValueAtTime(base * 1.08, now + duration * 0.55);
                    // Choose one of the pleasant vowel-ish pairs
                    const pairs: Array<[number, number]> = [
                        [700, 1100],
                        [500, 1500],
                        [800, 2200],
                    ];
                    const [vf1, vf2] = pairs[Math.floor(Math.random() * pairs.length)];
                    f1.frequency.setValueAtTime(vf1, now);
                    f1.Q.value = 9;
                    f2.frequency.setValueAtTime(vf2, now);
                    f2.Q.value = 6;
                    oscillator.connect(f1);
                    oscillator.connect(f2);
                    f1.connect(gainNode);
                    f2.connect(gainNode);
                    break;
                }
            }

            // Envelope
            const now = this.audioContext.currentTime;
            const peak = this.currentConfig.style === 'animalese' ? Math.min(1, this.currentConfig.volume * 1.5) : this.currentConfig.volume;
            gainNode.connect(this.audioContext.destination);
            gainNode.gain.setValueAtTime(0, now);
            gainNode.gain.linearRampToValueAtTime(peak, now + 0.012);
            gainNode.gain.exponentialRampToValueAtTime(0.008, now + duration);

            oscillator.start(now);
            oscillator.stop(now + duration);
        } catch (error) {
            console.warn('Failed to create typing sound:', error);
        }
    }

    private getRandomFrequency(): number {
        if (this.currentConfig.style === 'animalese') {
            // Pentatonic-ish scale for pleasant chirps (around alto range)
            const scale = [392, 440, 494, 587, 659]; // G4, A4, B4, D5, E5
            const note = scale[Math.floor(Math.random() * scale.length)];
            // Add slight jitter to avoid monotony
            return note + (Math.random() - 0.5) * 30;
        }
        // Default for soft: gentle lower range
        const baseFrequencies = [200, 230, 260, 300, 330];
        const baseFreq = baseFrequencies[Math.floor(Math.random() * baseFrequencies.length)];
        return baseFreq + (Math.random() - 0.5) * 40; // Add some variation
    }

    updateConfig(config: TypingSoundConfig): void {
        this.currentConfig = { ...config };

        // If we're playing and the config was disabled, stop immediately
        if (this.isPlaying && !config.enabled) {
            this.stopStreaming();
        }
    }

    async startStreaming(config?: TypingSoundConfig): Promise<void> {
        if (config) {
            this.updateConfig(config);
        }

        if (this.isPlaying || !this.currentConfig.enabled) return;

        await this.resumeAudioContext();

        // Only start if audio context is ready
        if (!this.audioContext || this.audioContext.state !== 'running') {
            console.warn('Audio context not available or not running');
            return;
        }

        this.isPlaying = true;

        // If animalese and text-driven mode is requested, do not run free-running timer here
        if (this.currentConfig.style === 'animalese' && this.textMode) {
            // scheduler is handled by text mode
            return;
        }

        const playNext = () => {
            if (!this.isPlaying || !this.currentConfig.enabled) return;

            if (this.currentConfig.style === 'animalese') {
                // A quick 2-chirp syllable for cuteness
                const f1 = this.getRandomFrequency();
                const f2 = f1 * (1 + (Math.random() * 0.12 + 0.06)); // slightly wider upward step
                this.createTypingSound(f1, 0.08);
                // Schedule second chirp slightly after the first
                setTimeout(() => this.createTypingSound(f2, 0.07), 42);

                // Faster cadence but still with a little variability
                const baseInterval = 85 / this.currentConfig.speed;
                const variation = Math.random() * 28 - 14;
                const nextInterval = Math.max(24, baseInterval + variation);
                this.playbackTimer = setTimeout(playNext, nextInterval);
                return;
            }

            this.createTypingSound(this.getRandomFrequency());

            // Variable timing to simulate natural typing
            const baseInterval = 120 / this.currentConfig.speed;
            const variation = Math.random() * 50 - 25;
            const nextInterval = Math.max(30, baseInterval + variation);

            this.playbackTimer = setTimeout(playNext, nextInterval);
        };

        playNext();
    }

    stopStreaming(): void {
        this.isPlaying = false;
        if (this.playbackTimer) {
            clearTimeout(this.playbackTimer);
            this.playbackTimer = null;
        }
        if (this.textScheduler) {
            clearTimeout(this.textScheduler);
            this.textScheduler = null;
        }
        this.textMode = false;
        this.textQueue = [];
    }

    playClickSound(config?: TypingSoundConfig): void {
        if (config) {
            this.updateConfig(config);
        }

        if (!this.currentConfig.enabled) return;

        this.resumeAudioContext();

        // Different sound for click events (like message sent)
        this.createTypingSound(450, 0.15);
    }

    async playDemoSound(style: TypingSoundConfig['style'], volume: number = 0.3, pitch: number = 1.0): Promise<void> {
        const demoConfig: TypingSoundConfig = {
            enabled: true,
            volume,
            pitch,
            speed: 1.0,
            style,
        };

        await this.resumeAudioContext();

        if (!this.audioContext || this.audioContext.state !== 'running') {
            console.warn('Audio context not available for demo');
            return;
        }

        // Play a sequence of demo sounds to showcase the style
        const frequencies = [300, 350, 280, 320]; // A nice melodic sequence
        const oldConfig = { ...this.currentConfig };

        this.updateConfig(demoConfig);

        if (style === 'animalese') {
            const phrase = 'alma!';
            const oldMode = this.textMode;
            this.textMode = true;
            await this.resumeAudioContext();
            // Quick demo paced by scheduler
            this.enqueueText(phrase);
            this.scheduleNextCharTick();
            // Restore text mode flag later
            setTimeout(() => {
                this.textMode = oldMode;
            }, 800);
        } else {
            for (let i = 0; i < frequencies.length; i++) {
                setTimeout(() => {
                    this.createTypingSound(frequencies[i], 0.12);
                }, i * 150);
            }
        }

        // Restore original config after demo
        setTimeout(
            () => {
                this.updateConfig(oldConfig);
            },
            frequencies.length * 150 + 200
        );
    }

    isEnabled(): boolean {
        return this.currentConfig.enabled && this.audioContext !== null;
    }

    // Public API for text-driven animalese
    async startTextStreaming(config?: TypingSoundConfig): Promise<void> {
        if (config) this.updateConfig(config);
        await this.resumeAudioContext();
        if (!this.audioContext || !this.currentConfig.enabled) return;
        this.isPlaying = true;
        this.textMode = true;
        if (!this.textScheduler) {
            this.scheduleNextCharTick();
        }
    }

    enqueueText(text: string) {
        if (!text) return;
        // Keep only printable characters; coalesce whitespace to single space to keep rhythm
        const sanitized = text.replace(/\s+/g, ' ');
        for (const ch of sanitized) {
            // Skip if queue is very large; keep last N to retain cadence
            if (this.textQueue.length > 200) break;
            this.textQueue.push(ch);
        }
        if (this.textMode && !this.textScheduler) {
            this.scheduleNextCharTick();
        }
    }
}

// Global instance
export const typingSoundManager = new TypingSoundManager();
