import { useState, useRef, useCallback, useEffect } from 'react';
import { Mic, MicOff, Loader2 } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { useI18n, useSettings } from '@/hooks';
import { cn } from '@/lib/utils';

type SpeechInputActionProps = {
    onTranscript: (text: string) => void;
    disabled?: boolean;
};

// Audio processing constants
const SAMPLE_RATE = 16000; // Whisper expects 16kHz
const BUFFER_SIZE = 4096;

export function SpeechInputAction({ onTranscript, disabled }: SpeechInputActionProps) {
    const { t } = useI18n();
    const { settings } = useSettings();

    const [isRecording, setIsRecording] = useState(false);
    const [isProcessing, setIsProcessing] = useState(false);
    const [isInitializing, setIsInitializing] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const mediaRecorderRef = useRef<MediaRecorder | null>(null);
    const audioContextRef = useRef<AudioContext | null>(null);
    const audioChunksRef = useRef<Float32Array[]>([]);
    const streamRef = useRef<MediaStream | null>(null);
    const processorRef = useRef<ScriptProcessorNode | null>(null);
    const sourceRef = useRef<MediaStreamAudioSourceNode | null>(null);

    // Check if whisper is enabled
    const whisperEnabled = settings?.whisper?.enabled ?? false;
    const whisperModel = settings?.whisper?.model ?? 'base';
    const whisperLanguage = settings?.whisper?.language ?? 'auto';

    // Initialize whisper when needed
    const initializeWhisper = useCallback(async () => {
        if (!window.whisper) {
            setError('Whisper not available');
            return false;
        }

        try {
            setIsInitializing(true);
            setError(null);

            const status = await window.whisper.getStatus();

            // Check if model is downloaded
            if (!status.downloadedModels.includes(whisperModel)) {
                setError(t('speech.modelNotDownloaded'));
                return false;
            }

            // Initialize if not already initialized with the correct model
            if (!status.initialized || status.currentModel !== whisperModel) {
                const result = await window.whisper.initialize(whisperModel, whisperLanguage);
                if (!result.success) {
                    setError(result.error || 'Failed to initialize whisper');
                    return false;
                }
            }

            return true;
        } catch (err) {
            console.error('Failed to initialize whisper:', err);
            setError(err instanceof Error ? err.message : 'Initialization failed');
            return false;
        } finally {
            setIsInitializing(false);
        }
    }, [whisperModel, whisperLanguage, t]);

    // Clean up audio resources
    const cleanupAudio = useCallback(() => {
        if (processorRef.current) {
            processorRef.current.disconnect();
            processorRef.current = null;
        }
        if (sourceRef.current) {
            sourceRef.current.disconnect();
            sourceRef.current = null;
        }
        if (audioContextRef.current && audioContextRef.current.state !== 'closed') {
            audioContextRef.current.close();
            audioContextRef.current = null;
        }
        if (streamRef.current) {
            streamRef.current.getTracks().forEach(track => track.stop());
            streamRef.current = null;
        }
        if (mediaRecorderRef.current) {
            mediaRecorderRef.current = null;
        }
    }, []);

    // Cleanup on unmount
    useEffect(() => {
        return () => {
            cleanupAudio();
        };
    }, [cleanupAudio]);

    // Start recording
    const startRecording = useCallback(async () => {
        try {
            setError(null);

            // Initialize whisper first
            const initialized = await initializeWhisper();
            if (!initialized) {
                return;
            }

            // Request microphone access
            const stream = await navigator.mediaDevices.getUserMedia({
                audio: {
                    channelCount: 1,
                    sampleRate: SAMPLE_RATE,
                    echoCancellation: true,
                    noiseSuppression: true,
                },
            });

            streamRef.current = stream;

            // Create audio context for processing
            audioContextRef.current = new AudioContext({ sampleRate: SAMPLE_RATE });
            sourceRef.current = audioContextRef.current.createMediaStreamSource(stream);

            // Create script processor for capturing PCM data
            processorRef.current = audioContextRef.current.createScriptProcessor(BUFFER_SIZE, 1, 1);

            // Clear previous chunks
            audioChunksRef.current = [];

            processorRef.current.onaudioprocess = (e: AudioProcessingEvent) => {
                const inputData = e.inputBuffer.getChannelData(0);
                // Copy the data to avoid reference issues
                audioChunksRef.current.push(new Float32Array(inputData));
            };

            // Connect the nodes
            sourceRef.current.connect(processorRef.current);
            processorRef.current.connect(audioContextRef.current.destination);

            setIsRecording(true);
        } catch (err) {
            console.error('Failed to start recording:', err);
            setError(err instanceof Error ? err.message : 'Failed to start recording');
            cleanupAudio();
        }
    }, [initializeWhisper, cleanupAudio]);

    // Stop recording and transcribe
    const stopRecording = useCallback(async () => {
        if (!isRecording) return;

        setIsRecording(false);
        setIsProcessing(true);

        try {
            // Stop capturing
            if (processorRef.current) {
                processorRef.current.onaudioprocess = null;
            }

            // Combine all audio chunks
            const totalLength = audioChunksRef.current.reduce((acc, chunk) => acc + chunk.length, 0);
            const audioData = new Float32Array(totalLength);

            let offset = 0;
            for (const chunk of audioChunksRef.current) {
                audioData.set(chunk, offset);
                offset += chunk.length;
            }

            // Clear chunks
            audioChunksRef.current = [];

            // Clean up audio resources
            cleanupAudio();

            // Skip if no audio data
            if (audioData.length === 0) {
                setError(t('speech.noAudioData'));
                return;
            }

            // Transcribe
            if (window.whisper) {
                const result = await window.whisper.transcribe(audioData);
                if (result.error) {
                    setError(result.error);
                } else if (result.text) {
                    onTranscript(result.text);
                }
            }
        } catch (err) {
            console.error('Failed to transcribe:', err);
            setError(err instanceof Error ? err.message : 'Transcription failed');
        } finally {
            setIsProcessing(false);
        }
    }, [isRecording, cleanupAudio, onTranscript, t]);

    // Toggle recording
    const handleClick = useCallback(() => {
        if (isRecording) {
            stopRecording();
        } else {
            startRecording();
        }
    }, [isRecording, startRecording, stopRecording]);

    // Don't render if whisper is not enabled
    if (!whisperEnabled) {
        return null;
    }

    const isLoading = isInitializing || isProcessing;
    const tooltip = isRecording ? t('speech.stopRecording') : isProcessing ? t('speech.processing') : error ? error : t('speech.startRecording');

    return (
        <Action
            tooltip={tooltip}
            label={t('speech.button')}
            disabled={disabled || isLoading}
            onClick={handleClick}
            className={cn(
                isRecording && 'bg-red-500/20 text-red-500 hover:text-red-500 focus-visible:text-red-500 animate-pulse',
                error && 'text-destructive',
                !isRecording && !error && 'text-muted-foreground'
            )}
        >
            {isLoading ? <Loader2 className="size-4 animate-spin" /> : isRecording ? <MicOff className="size-4" /> : <Mic className="size-4" />}
        </Action>
    );
}
