import { useState, useRef, useCallback, useEffect, memo } from 'react';
import { Mic, MicOff, Loader2 } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { useI18n, useSettings } from '@/hooks';
import { cn } from '@/lib/utils';

type SpeechInputActionProps = {
    onTranscript: (text: string) => void;
    disabled?: boolean;
};

// Calculate RMS (Root Mean Square) from time domain data
const calculateRMS = (data: Uint8Array) => {
    let sumSquares = 0;
    let maxAmplitude = 0;
    for (let i = 0; i < data.length; i++) {
        const normalizedValue = (data[i] - 128) / 128;
        sumSquares += normalizedValue * normalizedValue;
        maxAmplitude = Math.max(maxAmplitude, Math.abs(normalizedValue));
    }
    const rms = Math.sqrt(sumSquares / data.length);
    // Use a mix of RMS and peak for more responsive visualization
    return rms * 0.7 + maxAmplitude * 0.3;
};

// Normalize RMS to 0-1 range with aggressive scaling for better responsiveness
const normalizeRMS = (rms: number) => {
    // More aggressive scaling for better sensitivity
    const scaled = rms * 15;
    const exp = 1.2; // Lower exponent for more linear response
    const scaledRMS = Math.pow(scaled, exp);
    return Math.min(1.0, Math.max(0.02, scaledRMS));
};

// Format keybinding for display (e.g., "Cmd+Shift+V" -> "⌘⇧V")
const formatKeybinding = (keybinding: string | undefined): string => {
    if (!keybinding) return '';
    return keybinding
        .replace(/Cmd\+/g, '⌘')
        .replace(/Ctrl\+/g, '⌃')
        .replace(/Alt\+/g, '⌥')
        .replace(/Shift\+/g, '⇧')
        .replace(/\+/g, '');
};

// Sound wave visualization component - no CSS transitions for instant response
function SoundWave({ level }: { level: number }) {
    // Generate 5 bars with slight variation based on the level
    const bars = [0.6, 1.0, 0.75, 0.9, 0.5].map(factor => level * factor);

    return (
        <div className="flex items-center gap-[2px] h-6 mr-1.5">
            {bars.map((barLevel, i) => (
                <div
                    key={i}
                    className="w-[3px] bg-primary rounded-full"
                    style={{
                        height: `${Math.max(4, Math.min(22, 4 + barLevel * 18))}px`,
                    }}
                />
            ))}
        </div>
    );
}

export const SpeechInputAction = memo(function SpeechInputAction({ onTranscript, disabled }: SpeechInputActionProps) {
    const { t } = useI18n();
    const { settings } = useSettings();

    const [isRecording, setIsRecording] = useState(false);
    const [isProcessing, setIsProcessing] = useState(false);
    const [isInitializing, setIsInitializing] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [audioLevel, setAudioLevel] = useState(0);

    const streamRef = useRef<MediaStream | null>(null);
    const mediaRecorderRef = useRef<MediaRecorder | null>(null);
    const audioChunksRef = useRef<Blob[]>([]);
    const audioContextRef = useRef<AudioContext | null>(null);
    const analyserRef = useRef<AnalyserNode | null>(null);
    const sourceRef = useRef<MediaStreamAudioSourceNode | null>(null);
    const animationFrameRef = useRef<number | null>(null);

    // Check if whisper is enabled
    const whisperEnabled = settings?.whisper?.enabled ?? false;
    const whisperModel = settings?.whisper?.model ?? 'base';
    const whisperLanguage = settings?.whisper?.language ?? 'auto';

    // Initialize whisper when needed
    const initializeWhisper = useCallback(async () => {
        console.log('[SpeechInput] initializeWhisper called');
        if (!window.whisper) {
            console.log('[SpeechInput] window.whisper not available');
            setError('Whisper not available');
            return false;
        }

        try {
            setIsInitializing(true);
            setError(null);

            console.log('[SpeechInput] Getting whisper status...');
            const status = await window.whisper.getStatus();
            console.log('[SpeechInput] Whisper status:', status);

            // Check if model is downloaded
            if (!status.downloadedModels.includes(whisperModel)) {
                console.log('[SpeechInput] Model not downloaded:', whisperModel);
                setError(t('speech.modelNotDownloaded'));
                return false;
            }

            // Initialize if not already initialized with the correct model
            if (!status.initialized || status.currentModel !== whisperModel) {
                console.log('[SpeechInput] Initializing whisper model:', whisperModel);
                const result = await window.whisper.initialize(whisperModel, whisperLanguage);
                console.log('[SpeechInput] Initialize result:', result);
                if (!result.success) {
                    setError(result.error || 'Failed to initialize whisper');
                    return false;
                }
            } else {
                console.log('[SpeechInput] Whisper already initialized with model:', whisperModel);
            }

            return true;
        } catch (err) {
            console.error('[SpeechInput] Failed to initialize whisper:', err);
            setError(err instanceof Error ? err.message : 'Initialization failed');
            return false;
        } finally {
            setIsInitializing(false);
        }
    }, [whisperModel, whisperLanguage, t]);

    // Start audio level visualization
    const startVisualization = useCallback((stream: MediaStream) => {
        // Create a separate AudioContext for visualization (use default sample rate)
        const audioContext = new AudioContext();
        audioContextRef.current = audioContext;

        const source = audioContext.createMediaStreamSource(stream);
        sourceRef.current = source;

        const analyser = audioContext.createAnalyser();
        analyser.minDecibels = -60; // Lower threshold to capture quieter sounds
        analyser.maxDecibels = -10;
        analyser.fftSize = 256;
        analyser.smoothingTimeConstant = 0.3; // Lower = more responsive (0-1, default is 0.8)
        analyserRef.current = analyser;

        // Connect source to analyser (no need to connect to destination for visualization)
        source.connect(analyser);

        const timeDomainData = new Uint8Array(analyser.fftSize);

        const updateLevel = () => {
            if (!analyserRef.current) return;

            analyserRef.current.getByteTimeDomainData(timeDomainData);
            const rmsLevel = calculateRMS(timeDomainData);
            const normalized = normalizeRMS(rmsLevel);

            setAudioLevel(normalized);
            animationFrameRef.current = requestAnimationFrame(updateLevel);
        };

        updateLevel();
        console.log('[SpeechInput] Visualization started');
    }, []);

    // Stop visualization
    const stopVisualization = useCallback(() => {
        if (animationFrameRef.current) {
            cancelAnimationFrame(animationFrameRef.current);
            animationFrameRef.current = null;
        }
        if (sourceRef.current) {
            sourceRef.current.disconnect();
            sourceRef.current = null;
        }
        if (analyserRef.current) {
            analyserRef.current = null;
        }
        if (audioContextRef.current && audioContextRef.current.state !== 'closed') {
            audioContextRef.current.close();
            audioContextRef.current = null;
        }
        setAudioLevel(0);
    }, []);

    // Clean up all resources
    const cleanup = useCallback(() => {
        stopVisualization();

        if (mediaRecorderRef.current) {
            if (mediaRecorderRef.current.state !== 'inactive') {
                mediaRecorderRef.current.stop();
            }
            mediaRecorderRef.current = null;
        }

        if (streamRef.current) {
            streamRef.current.getTracks().forEach(track => track.stop());
            streamRef.current = null;
        }

        audioChunksRef.current = [];
    }, [stopVisualization]);

    // Cleanup on unmount
    useEffect(() => {
        return () => {
            cleanup();
        };
    }, [cleanup]);

    // Convert blob to Float32Array PCM data
    const blobToFloat32Array = useCallback(async (blob: Blob): Promise<{ data: Float32Array; sampleRate: number }> => {
        const arrayBuffer = await blob.arrayBuffer();
        const audioContext = new AudioContext();
        const audioBuffer = await audioContext.decodeAudioData(arrayBuffer);

        // Get the first channel's data
        const channelData = audioBuffer.getChannelData(0);
        const sampleRate = audioBuffer.sampleRate;

        await audioContext.close();

        return { data: channelData, sampleRate };
    }, []);

    // Start recording
    const startRecording = useCallback(async () => {
        try {
            setError(null);
            console.log('[SpeechInput] Starting recording...');

            // Request microphone permission first (macOS system level)
            if (window.whisper?.requestMicrophonePermission) {
                console.log('[SpeechInput] Requesting microphone permission...');
                const permResult = await window.whisper.requestMicrophonePermission();
                console.log('[SpeechInput] Permission result:', permResult);
                if (!permResult.granted) {
                    if (permResult.status === 'denied' || permResult.status === 'restricted') {
                        setError(t('speech.microphoneDenied'));
                        // Open system preferences so user can enable microphone access
                        if (window.whisper?.openMicrophoneSettings) {
                            await window.whisper.openMicrophoneSettings();
                        }
                    } else {
                        setError(t('speech.microphonePermissionRequired'));
                    }
                    return;
                }
            }

            // Initialize whisper
            const initialized = await initializeWhisper();
            if (!initialized) {
                console.log('[SpeechInput] Whisper initialization failed');
                return;
            }
            console.log('[SpeechInput] Whisper initialized');

            // Request microphone access
            console.log('[SpeechInput] Requesting microphone access...');
            const stream = await navigator.mediaDevices.getUserMedia({
                audio: {
                    deviceId: 'default',
                },
                video: false,
            });
            console.log('[SpeechInput] Microphone access granted');

            streamRef.current = stream;
            audioChunksRef.current = [];

            // Create MediaRecorder
            const mediaRecorder = new MediaRecorder(stream, {
                audioBitsPerSecond: 128000,
            });
            mediaRecorderRef.current = mediaRecorder;

            mediaRecorder.ondataavailable = event => {
                if (event.data.size > 0) {
                    audioChunksRef.current.push(event.data);
                }
            };

            mediaRecorder.onstart = () => {
                console.log('[SpeechInput] MediaRecorder started');
                startVisualization(stream);
                setIsRecording(true);
            };

            mediaRecorder.start();
            console.log('[SpeechInput] Recording started');
        } catch (err) {
            console.error('[SpeechInput] Failed to start recording:', err);
            setError(err instanceof Error ? err.message : 'Failed to start recording');
            cleanup();
        }
    }, [initializeWhisper, cleanup, startVisualization, t]);

    // Stop recording and transcribe
    const stopRecording = useCallback(async () => {
        if (!isRecording || !mediaRecorderRef.current) return;

        console.log('[SpeechInput] Stopping recording...');
        setIsRecording(false);
        setIsProcessing(true);

        try {
            // Stop visualization first
            stopVisualization();

            // Create a promise that resolves when mediaRecorder stops
            const recordingBlob = await new Promise<Blob>(resolve => {
                const mediaRecorder = mediaRecorderRef.current!;

                mediaRecorder.onstop = () => {
                    const blob = new Blob(audioChunksRef.current, { type: mediaRecorder.mimeType });
                    console.log('[SpeechInput] Recording stopped, blob size:', blob.size, 'type:', blob.type);
                    resolve(blob);
                };

                mediaRecorder.stop();
            });

            // Stop all tracks
            if (streamRef.current) {
                streamRef.current.getTracks().forEach(track => track.stop());
                streamRef.current = null;
            }

            // Clear refs
            mediaRecorderRef.current = null;
            audioChunksRef.current = [];

            // Convert blob to PCM
            if (recordingBlob.size === 0) {
                setError(t('speech.noAudioData'));
                return;
            }

            console.log('[SpeechInput] Converting blob to PCM...');
            const { data: audioData, sampleRate } = await blobToFloat32Array(recordingBlob);
            console.log('[SpeechInput] Converted to PCM, samples:', audioData.length, 'sampleRate:', sampleRate);

            // Transcribe
            if (window.whisper) {
                console.log('[SpeechInput] Sending audio for transcription...');
                const result = await window.whisper.transcribe(audioData, sampleRate);
                if (result.error) {
                    setError(result.error);
                } else if (result.text) {
                    console.log('[SpeechInput] Transcription result:', result.text);
                    onTranscript(result.text);
                }
            }
        } catch (err) {
            console.error('[SpeechInput] Failed to transcribe:', err);
            setError(err instanceof Error ? err.message : 'Transcription failed');
        } finally {
            setIsProcessing(false);
        }
    }, [isRecording, stopVisualization, blobToFloat32Array, onTranscript, t]);

    // Toggle recording
    const handleClick = useCallback(() => {
        console.log('[SpeechInput] Button clicked, isRecording:', isRecording, 'isInitializing:', isInitializing, 'isProcessing:', isProcessing);
        if (isRecording) {
            stopRecording();
        } else {
            startRecording();
        }
    }, [isRecording, isInitializing, isProcessing, startRecording, stopRecording]);

    // Listen for keyboard shortcut event
    useEffect(() => {
        const handleToggleWhisper = () => {
            if (!whisperEnabled || disabled || isInitializing || isProcessing) return;
            handleClick();
        };

        window.addEventListener('app:toggleWhisper', handleToggleWhisper);
        return () => {
            window.removeEventListener('app:toggleWhisper', handleToggleWhisper);
        };
    }, [whisperEnabled, disabled, isInitializing, isProcessing, handleClick]);

    // Don't render if whisper is not enabled
    if (!whisperEnabled) {
        return null;
    }

    const isLoading = isInitializing || isProcessing;
    const shortcut = formatKeybinding(settings?.keybindings?.toggleWhisper);
    const baseTooltip = isRecording ? t('speech.stopRecording') : isProcessing ? t('speech.processing') : error ? error : t('speech.startRecording');
    const tooltip = shortcut && !error ? `${baseTooltip} (${shortcut})` : baseTooltip;

    return (
        <div className="flex items-center">
            {isRecording && <SoundWave level={audioLevel} />}
            <Action
                tooltip={tooltip}
                label={t('speech.button')}
                disabled={disabled || isLoading}
                onClick={handleClick}
                className={cn(
                    'composer-action',
                    isRecording && 'text-destructive hover:text-destructive focus-visible:text-destructive',
                    error && 'text-destructive',
                    !isRecording && !error && 'text-muted-foreground'
                )}
            >
                {isLoading ? <Loader2 className="size-4 animate-spin" /> : isRecording ? <MicOff className="size-4" /> : <Mic className="size-4" />}
            </Action>
        </div>
    );
});
