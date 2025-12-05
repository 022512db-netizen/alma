import { useEffect, useRef, useState, useCallback } from 'react';
import * as Tone from 'tone';

// Global synth instance and state
let globalSynthRef: {
    synth: Tone.PolySynth;
    filter: Tone.Filter;
    tremolo: Tone.Tremolo;
    reverb: Tone.Reverb;
} | null = null;
const DEFAULT_SYNTH_VOLUME = -6;

export type SynthPreset = {
    name: string;
    oscillator: {
        type: OscillatorType;
    };
    envelope: {
        attack: number;
        decay: number;
        sustain: number;
        release: number;
    };
    effects: {
        filter: {
            frequency: number;
            rolloff: -12 | -24 | -48 | -96;
        };
        tremolo: {
            frequency: number;
            depth: number;
        };
        reverb: {
            decay: number;
            wet: number;
        };
    };
};

type OscillatorType = 'triangle' | 'sine' | 'square' | 'sawtooth';

export const SYNTH_PRESETS: Record<string, SynthPreset> = {
    classic: {
        name: 'Classic',
        oscillator: {
            type: 'triangle',
        },
        envelope: {
            attack: 0.01,
            decay: 0.2,
            sustain: 0.2,
            release: 0.3,
        },
        effects: {
            filter: {
                frequency: 2000,
                rolloff: -12,
            },
            tremolo: {
                frequency: 0.8,
                depth: 0.3,
            },
            reverb: {
                decay: 1.5,
                wet: 0.7,
            },
        },
    },
    ethereal: {
        name: 'Ethereal',
        oscillator: {
            type: 'sine',
        },
        envelope: {
            attack: 0.1,
            decay: 0.4,
            sustain: 0.4,
            release: 0.8,
        },
        effects: {
            filter: {
                frequency: 3000,
                rolloff: -24,
            },
            tremolo: {
                frequency: 0.5,
                depth: 0.5,
            },
            reverb: {
                decay: 2.5,
                wet: 0.8,
            },
        },
    },
    digital: {
        name: 'Digital',
        oscillator: {
            type: 'square',
        },
        envelope: {
            attack: 0.005,
            decay: 0.1,
            sustain: 0.1,
            release: 0.1,
        },
        effects: {
            filter: {
                frequency: 4000,
                rolloff: -12,
            },
            tremolo: {
                frequency: 1.2,
                depth: 0.2,
            },
            reverb: {
                decay: 0.8,
                wet: 0.3,
            },
        },
    },
    retro: {
        name: 'Retro',
        oscillator: {
            type: 'sawtooth',
        },
        envelope: {
            attack: 0.02,
            decay: 0.3,
            sustain: 0.3,
            release: 0.4,
        },
        effects: {
            filter: {
                frequency: 1500,
                rolloff: -24,
            },
            tremolo: {
                frequency: 0.6,
                depth: 0.4,
            },
            reverb: {
                decay: 1.2,
                wet: 0.5,
            },
        },
    },
    off: {
        name: 'Off',
        oscillator: {
            type: 'sine',
        },
        envelope: {
            attack: 0.001,
            decay: 0.001,
            sustain: 0,
            release: 0.001,
        },
        effects: {
            filter: {
                frequency: 100,
                rolloff: -12,
            },
            tremolo: {
                frequency: 0,
                depth: 0,
            },
            reverb: {
                decay: 0,
                wet: 0,
            },
        },
    },
};

// Pentatonic scale for pleasant sounds
const notes = ['C4', 'D4', 'F4', 'G4', 'A4', 'C5', 'D5'];
const minTimeBetweenNotes = 0.09; // Minimum interval between notes
const VOICE_COUNT = 16; // Max concurrent voices

// Store for synth settings
let currentVolume = 1;
let currentPresetKey = 'classic';

function createSynthInstance(presetKey: string) {
    const preset = SYNTH_PRESETS[presetKey];
    if (!preset) {
        console.error(`Preset ${presetKey} not found. Defaulting to classic.`);
        presetKey = 'classic';
    }

    const filter = new Tone.Filter({
        frequency: preset.effects.filter.frequency,
        type: 'lowpass',
        rolloff: preset.effects.filter.rolloff,
    }).toDestination();

    const tremolo = new Tone.Tremolo({
        frequency: preset.effects.tremolo.frequency,
        depth: preset.effects.tremolo.depth,
    })
        .connect(filter)
        .start();

    const reverb = new Tone.Reverb({
        decay: preset.effects.reverb.decay,
        wet: preset.effects.reverb.wet,
    }).connect(tremolo);

    const volumeDb = presetKey === 'off' ? -Infinity : currentVolume === 0 ? -Infinity : DEFAULT_SYNTH_VOLUME + 20 * Math.log10(currentVolume);

    const synth = new Tone.PolySynth(Tone.Synth, {
        oscillator: preset.oscillator,
        envelope: preset.envelope,
        volume: volumeDb,
    });
    synth.maxPolyphony = VOICE_COUNT;
    synth.connect(reverb);

    return { synth, filter, tremolo, reverb };
}

export type SynthPresetKey = keyof typeof SYNTH_PRESETS;

export interface UseChatSynthOptions {
    volume?: number;
    preset?: SynthPresetKey;
}

export function useChatSynth(options: UseChatSynthOptions = {}) {
    const { volume = 1, preset = 'classic' } = options;

    const [isAudioReady, setIsAudioReady] = useState(false);
    const [currentPreset, setCurrentPreset] = useState<string>(preset);
    const synthRef = useRef<{
        synth: Tone.PolySynth;
        filter: Tone.Filter;
        tremolo: Tone.Tremolo;
        reverb: Tone.Reverb;
    } | null>(null);
    const lastNoteTimeRef = useRef(0);
    const isInitializingRef = useRef(false);

    // Update global volume when prop changes
    useEffect(() => {
        currentVolume = volume;
        if (synthRef.current) {
            const volDb = volume === 0 ? -Infinity : DEFAULT_SYNTH_VOLUME + 20 * Math.log10(volume);
            synthRef.current.synth.volume.value = volDb;
        }
    }, [volume]);

    // Update preset when prop changes
    useEffect(() => {
        if (preset !== currentPreset && preset !== currentPresetKey) {
            changePreset(preset);
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [preset]);

    const initializeAudio = useCallback(async () => {
        // Handle closed AudioContext (iOS background issue)
        if (Tone.getContext().state === 'closed') {
            try {
                Tone.setContext(new Tone.Context());
                globalSynthRef = null;
                synthRef.current = null;
                setIsAudioReady(false);
                console.debug('AudioContext was closed – recreated new Tone context');
            } catch (err) {
                console.error('Failed to reset Tone context:', err);
            }
        }

        if (globalSynthRef && !synthRef.current) {
            console.log('Reusing existing synth instance...');
            synthRef.current = globalSynthRef;
            synthRef.current.filter.toDestination();
            setIsAudioReady(true);
            return;
        }

        if (isAudioReady && Tone.getContext().state !== 'running') {
            setIsAudioReady(false);
        }

        if (isInitializingRef.current || (isAudioReady && Tone.getContext().state === 'running')) {
            if (Tone.getContext().state === 'running' && !isAudioReady) {
                setIsAudioReady(true);
            }
            if (Tone.getContext().state === 'running' && !synthRef.current && currentPreset !== 'off') {
                console.log('Audio context running, recreating synth...');
                synthRef.current = createSynthInstance(currentPreset);
                setIsAudioReady(true);
            }
            return;
        }
        isInitializingRef.current = true;

        try {
            console.log('Attempting to start Tone.js...');
            await Tone.start();
            console.log('Tone.js started successfully. State:', Tone.getContext().state);

            if (Tone.getContext().state === 'running') {
                if (!synthRef.current && currentPreset !== 'off') {
                    synthRef.current = createSynthInstance(currentPreset);
                }
                setIsAudioReady(true);
                console.log('Audio ready, synth created.');
            } else {
                console.warn('Tone.js context did not start or is suspended.');
                if (Tone.getContext().state === 'suspended') {
                    await Tone.getContext().resume();
                    if (Tone.getContext().state === 'running') {
                        if (!synthRef.current && currentPreset !== 'off') {
                            synthRef.current = createSynthInstance(currentPreset);
                        }
                        setIsAudioReady(true);
                        console.log('Audio resumed and ready.');
                    } else {
                        console.error('Failed to resume Tone.js context.');
                    }
                }
            }
        } catch (error) {
            console.error('Error initializing Tone.js:', error);
            setIsAudioReady(false);
        } finally {
            isInitializingRef.current = false;
        }
    }, [isAudioReady, currentPreset]);

    // Effect to handle initial audio setup via user interaction
    useEffect(() => {
        if (Tone.getContext().state === 'running' || Tone.getContext().state === 'suspended') {
            initializeAudio();
        }

        const handleInteraction = () => {
            initializeAudio();
            window.removeEventListener('click', handleInteraction);
            window.removeEventListener('keydown', handleInteraction);
        };

        if (!isAudioReady) {
            window.addEventListener('click', handleInteraction, { once: true });
            window.addEventListener('keydown', handleInteraction, { once: true });
        }

        return () => {
            window.removeEventListener('click', handleInteraction);
            window.removeEventListener('keydown', handleInteraction);
        };
    }, [initializeAudio, isAudioReady]);

    // Effect to handle visibility change and window focus
    useEffect(() => {
        const handleVisibilityChange = () => {
            if (document.visibilityState === 'visible') {
                if (Tone.getContext().state !== 'running') {
                    initializeAudio();
                }
            }
        };

        const handleFocus = () => {
            if (Tone.getContext().state !== 'running') {
                initializeAudio();
            }
        };

        document.addEventListener('visibilitychange', handleVisibilityChange);
        window.addEventListener('focus', handleFocus);

        return () => {
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            window.removeEventListener('focus', handleFocus);
        };
    }, [initializeAudio]);

    // Persist synth on unmount
    useEffect(() => {
        return () => {
            if (synthRef.current) {
                console.log('Storing synth for reuse on unmount...');
                globalSynthRef = synthRef.current;
            }
        };
    }, []);

    const changePreset = useCallback(
        (newPresetKey: string) => {
            if (!SYNTH_PRESETS[newPresetKey]) {
                console.error(`Invalid preset key: ${newPresetKey}`);
                return;
            }

            if (newPresetKey === currentPreset) {
                if (newPresetKey === 'off' && synthRef.current && synthRef.current.synth.volume.value !== -Infinity) {
                    try {
                        synthRef.current.synth.volume.value = -Infinity;
                        console.log("Forcing 'Off' preset volume to -Infinity");
                    } catch (error) {
                        console.error('Error setting volume to -Infinity:', error);
                    }
                }
                return;
            }

            console.log('Changing preset to', newPresetKey);

            // Safely dispose of existing synth
            if (synthRef.current) {
                try {
                    synthRef.current.synth.releaseAll();

                    if (synthRef.current.filter) {
                        synthRef.current.filter.disconnect();
                        synthRef.current.filter.dispose();
                    }
                    if (synthRef.current.tremolo) {
                        synthRef.current.tremolo.dispose();
                    }
                    if (synthRef.current.reverb) {
                        synthRef.current.reverb.dispose();
                    }
                    if (synthRef.current.synth) {
                        synthRef.current.synth.dispose();
                    }
                } catch (error) {
                    console.error('Error disposing synth components:', error);
                }

                synthRef.current = null;
            }

            // Create new synth instance if audio is ready
            if (isAudioReady) {
                try {
                    synthRef.current = createSynthInstance(newPresetKey);
                } catch (error) {
                    console.error('Error creating new synth instance:', error);
                    synthRef.current = null;
                }
            } else if (newPresetKey === 'off') {
                synthRef.current = null;
            }

            // Update global references and state
            globalSynthRef = synthRef.current;
            currentPresetKey = newPresetKey;
            setCurrentPreset(newPresetKey);
        },
        [currentPreset, isAudioReady]
    );

    const playNote = useCallback(() => {
        // Ensure audio is ready and synth exists
        if (!isAudioReady || !synthRef.current || Tone.getContext().state !== 'running' || currentPreset === 'off') {
            if (Tone.getContext().state !== 'running' && !isInitializingRef.current && currentPreset !== 'off') {
                console.warn('Audio context not running. Attempting to initialize...');
                initializeAudio();
            }
            return;
        }

        const { synth } = synthRef.current;

        // Additional check for "off" preset or muted volume
        if (currentPreset === 'off' || synth.volume.value === -Infinity) {
            return;
        }

        // Check active voices against the defined VOICE_COUNT
        // @ts-expect-error - Accessing internal _voices property which is not in type definitions
        const activeVoices = synth._voices?.length || 0;
        if (activeVoices >= VOICE_COUNT) {
            console.debug(`Skipping note: Voice limit (${VOICE_COUNT}) reached.`);
            return;
        }

        const now = Tone.now();
        if (now - lastNoteTimeRef.current >= minTimeBetweenNotes) {
            const noteToPlay = notes[Math.floor(Math.random() * notes.length)];
            try {
                synth.triggerAttackRelease(noteToPlay, '32n', now);
                lastNoteTimeRef.current = now;
            } catch (error) {
                console.debug('Skipping note due to timing or error:', error);
            }
        }
    }, [isAudioReady, currentPreset, initializeAudio]);

    return {
        playNote,
        currentPreset,
        changePreset,
        isAudioReady,
        presets: SYNTH_PRESETS,
    };
}

// Singleton manager for global access
class ChatSynthManager {
    private synthRef: {
        synth: Tone.PolySynth;
        filter: Tone.Filter;
        tremolo: Tone.Tremolo;
        reverb: Tone.Reverb;
    } | null = null;
    private isAudioReady = false;
    private isInitializing = false;
    private lastNoteTime = 0;
    private currentPreset = 'classic';

    async initialize() {
        if (this.isInitializing || (this.isAudioReady && Tone.getContext().state === 'running')) {
            return;
        }

        if (Tone.getContext().state === 'closed') {
            try {
                Tone.setContext(new Tone.Context());
                this.synthRef = null;
                this.isAudioReady = false;
            } catch (err) {
                console.error('Failed to reset Tone context:', err);
            }
        }

        this.isInitializing = true;

        try {
            await Tone.start();
            if (Tone.getContext().state === 'running') {
                if (!this.synthRef && this.currentPreset !== 'off') {
                    this.synthRef = createSynthInstance(this.currentPreset);
                }
                this.isAudioReady = true;
            }
        } catch (error) {
            console.error('Error initializing Tone.js:', error);
            this.isAudioReady = false;
        } finally {
            this.isInitializing = false;
        }
    }

    setVolume(volume: number) {
        currentVolume = volume;
        if (this.synthRef) {
            const volDb = volume === 0 ? -Infinity : DEFAULT_SYNTH_VOLUME + 20 * Math.log10(volume);
            this.synthRef.synth.volume.value = volDb;
        }
    }

    setPreset(presetKey: string) {
        if (!SYNTH_PRESETS[presetKey] || presetKey === this.currentPreset) {
            return;
        }

        if (this.synthRef) {
            try {
                this.synthRef.synth.releaseAll();
                this.synthRef.filter.disconnect();
                this.synthRef.filter.dispose();
                this.synthRef.tremolo.dispose();
                this.synthRef.reverb.dispose();
                this.synthRef.synth.dispose();
            } catch (error) {
                console.error('Error disposing synth:', error);
            }
            this.synthRef = null;
        }

        this.currentPreset = presetKey;
        currentPresetKey = presetKey;

        if (this.isAudioReady && presetKey !== 'off') {
            try {
                this.synthRef = createSynthInstance(presetKey);
            } catch (error) {
                console.error('Error creating synth:', error);
            }
        }
    }

    playNote() {
        if (!this.isAudioReady || !this.synthRef || Tone.getContext().state !== 'running' || this.currentPreset === 'off') {
            if (Tone.getContext().state !== 'running' && !this.isInitializing && this.currentPreset !== 'off') {
                this.initialize();
            }
            return;
        }

        const { synth } = this.synthRef;

        if (this.currentPreset === 'off' || synth.volume.value === -Infinity) {
            return;
        }

        // @ts-expect-error - Accessing internal _voices property
        const activeVoices = synth._voices?.length || 0;
        if (activeVoices >= VOICE_COUNT) {
            return;
        }

        const now = Tone.now();
        if (now - this.lastNoteTime >= minTimeBetweenNotes) {
            const noteToPlay = notes[Math.floor(Math.random() * notes.length)];
            try {
                synth.triggerAttackRelease(noteToPlay, '32n', now);
                this.lastNoteTime = now;
            } catch (error) {
                console.debug('Skipping note:', error);
            }
        }
    }

    getIsReady() {
        return this.isAudioReady;
    }

    getCurrentPreset() {
        return this.currentPreset;
    }
}

export const chatSynthManager = new ChatSynthManager();
