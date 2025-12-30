import { memo, useRef, useState, useEffect, useCallback } from 'react';
import { Play, Pause, Volume2, VolumeX } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Slider } from '@/components/ui/slider';
import { useTheme } from '@/hooks';

interface AudioPreviewProps {
    src: string;
    filePath: string;
    mimeType: string;
}

export const AudioPreview = memo(function AudioPreview({ src, mimeType }: AudioPreviewProps) {
    const audioRef = useRef<HTMLAudioElement>(null);
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const containerRef = useRef<HTMLDivElement>(null);
    const analyserRef = useRef<AnalyserNode | null>(null);
    const audioContextRef = useRef<AudioContext | null>(null);
    const sourceRef = useRef<MediaElementAudioSourceNode | null>(null);
    const animationRef = useRef<number | null>(null);

    const [isPlaying, setIsPlaying] = useState(false);
    const [isMuted, setIsMuted] = useState(false);
    const [currentTime, setCurrentTime] = useState(0);
    const [duration, setDuration] = useState(0);
    const [error, setError] = useState<string | null>(null);
    const [isAudioContextReady, setIsAudioContextReady] = useState(false);

    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    // Initialize audio context and analyser
    const initAudioContext = useCallback(() => {
        if (audioContextRef.current || !audioRef.current) return;

        try {
            const audioContext = new AudioContext();
            const analyser = audioContext.createAnalyser();
            analyser.fftSize = 256;
            analyser.smoothingTimeConstant = 0.8;

            const source = audioContext.createMediaElementSource(audioRef.current);
            source.connect(analyser);
            analyser.connect(audioContext.destination);

            audioContextRef.current = audioContext;
            analyserRef.current = analyser;
            sourceRef.current = source;
            setIsAudioContextReady(true);
        } catch (e) {
            console.error('Failed to initialize audio context:', e);
        }
    }, []);

    // Draw waveform visualization
    const drawVisualization = useCallback(() => {
        const canvas = canvasRef.current;
        const analyser = analyserRef.current;
        const container = containerRef.current;

        if (!canvas || !analyser || !container) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        // Update canvas size to match container
        const rect = container.getBoundingClientRect();
        if (canvas.width !== rect.width || canvas.height !== rect.height) {
            canvas.width = rect.width;
            canvas.height = rect.height;
        }

        const bufferLength = analyser.frequencyBinCount;
        const dataArray = new Uint8Array(bufferLength);
        analyser.getByteFrequencyData(dataArray);

        // Clear canvas
        ctx.clearRect(0, 0, canvas.width, canvas.height);

        // Draw bars
        const barCount = 64;
        const barWidth = canvas.width / barCount - 2;
        const barGap = 2;
        const maxBarHeight = canvas.height * 0.8;

        // Use primary color for bars
        const primaryColor = isDark ? 'rgba(152, 195, 121, 0.8)' : 'rgba(80, 161, 79, 0.8)';
        const primaryColorDim = isDark ? 'rgba(152, 195, 121, 0.3)' : 'rgba(80, 161, 79, 0.3)';

        for (let i = 0; i < barCount; i++) {
            // Sample from frequency data
            const dataIndex = Math.floor((i / barCount) * bufferLength);
            const value = dataArray[dataIndex] / 255;

            // Calculate bar height with minimum height for idle state
            const minHeight = 4;
            const barHeight = Math.max(minHeight, value * maxBarHeight);

            const x = i * (barWidth + barGap) + barGap;
            const y = (canvas.height - barHeight) / 2;

            // Create gradient for each bar
            const gradient = ctx.createLinearGradient(x, y, x, y + barHeight);
            gradient.addColorStop(0, primaryColor);
            gradient.addColorStop(0.5, primaryColor);
            gradient.addColorStop(1, primaryColorDim);

            ctx.fillStyle = gradient;
            ctx.beginPath();
            ctx.roundRect(x, y, barWidth, barHeight, 2);
            ctx.fill();
        }

        animationRef.current = requestAnimationFrame(drawVisualization);
    }, [isDark]);

    // Draw idle visualization (static bars)
    const drawIdleVisualization = useCallback(() => {
        const canvas = canvasRef.current;
        const container = containerRef.current;

        if (!canvas || !container) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        const rect = container.getBoundingClientRect();
        if (canvas.width !== rect.width || canvas.height !== rect.height) {
            canvas.width = rect.width;
            canvas.height = rect.height;
        }

        ctx.clearRect(0, 0, canvas.width, canvas.height);

        const barCount = 64;
        const barWidth = canvas.width / barCount - 2;
        const barGap = 2;

        const primaryColorDim = isDark ? 'rgba(152, 195, 121, 0.2)' : 'rgba(80, 161, 79, 0.2)';

        for (let i = 0; i < barCount; i++) {
            // Create a subtle wave pattern for idle state
            const wave = Math.sin((i / barCount) * Math.PI * 4) * 0.5 + 0.5;
            const barHeight = 4 + wave * 20;

            const x = i * (barWidth + barGap) + barGap;
            const y = (canvas.height - barHeight) / 2;

            ctx.fillStyle = primaryColorDim;
            ctx.beginPath();
            ctx.roundRect(x, y, barWidth, barHeight, 2);
            ctx.fill();
        }
    }, [isDark]);

    // Start/stop visualization based on playing state
    useEffect(() => {
        if (isPlaying && isAudioContextReady) {
            // Resume audio context if suspended
            if (audioContextRef.current?.state === 'suspended') {
                audioContextRef.current.resume();
            }
            drawVisualization();
        } else {
            if (animationRef.current) {
                cancelAnimationFrame(animationRef.current);
                animationRef.current = null;
            }
            drawIdleVisualization();
        }

        return () => {
            if (animationRef.current) {
                cancelAnimationFrame(animationRef.current);
            }
        };
    }, [isPlaying, isAudioContextReady, drawVisualization, drawIdleVisualization]);

    // Draw idle visualization on mount and resize
    useEffect(() => {
        drawIdleVisualization();

        const handleResize = () => {
            if (!isPlaying) {
                drawIdleVisualization();
            }
        };

        window.addEventListener('resize', handleResize);
        return () => window.removeEventListener('resize', handleResize);
    }, [drawIdleVisualization, isPlaying]);

    // Reset state when src changes
    useEffect(() => {
        setIsPlaying(false);
        setCurrentTime(0);
        setDuration(0);
        setError(null);

        // Clean up audio context
        if (animationRef.current) {
            cancelAnimationFrame(animationRef.current);
            animationRef.current = null;
        }

        if (audioContextRef.current) {
            audioContextRef.current.close();
            audioContextRef.current = null;
            analyserRef.current = null;
            sourceRef.current = null;
            setIsAudioContextReady(false);
        }

        if (audioRef.current) {
            audioRef.current.load();
        }

        // Redraw idle state
        setTimeout(drawIdleVisualization, 0);
    }, [src, drawIdleVisualization]);

    // Cleanup on unmount
    useEffect(() => {
        return () => {
            if (animationRef.current) {
                cancelAnimationFrame(animationRef.current);
            }
            if (audioContextRef.current) {
                audioContextRef.current.close();
            }
        };
    }, []);

    const togglePlay = () => {
        if (audioRef.current) {
            // Initialize audio context on first play (requires user interaction)
            if (!isAudioContextReady) {
                initAudioContext();
            }

            if (isPlaying) {
                audioRef.current.pause();
            } else {
                audioRef.current.play();
            }
            setIsPlaying(!isPlaying);
        }
    };

    const toggleMute = () => {
        if (audioRef.current) {
            audioRef.current.muted = !isMuted;
            setIsMuted(!isMuted);
        }
    };

    const handleTimeUpdate = () => {
        if (audioRef.current) {
            setCurrentTime(audioRef.current.currentTime);
        }
    };

    const handleLoadedMetadata = () => {
        if (audioRef.current) {
            setDuration(audioRef.current.duration);
        }
    };

    const handleSeek = (value: number[]) => {
        if (audioRef.current && value[0] !== undefined) {
            audioRef.current.currentTime = value[0];
            setCurrentTime(value[0]);
        }
    };

    const formatTime = (time: number) => {
        const minutes = Math.floor(time / 60);
        const seconds = Math.floor(time % 60);
        return `${minutes}:${seconds.toString().padStart(2, '0')}`;
    };

    if (error) {
        return (
            <div className="flex items-center justify-center h-full text-destructive">
                <p>Failed to load audio: {error}</p>
            </div>
        );
    }

    return (
        <div className="flex flex-col h-full">
            {/* Audio visualization area */}
            <div ref={containerRef} className="flex-1 flex items-center justify-center bg-muted/30 relative overflow-hidden">
                <canvas ref={canvasRef} className="absolute inset-0 w-full h-full" />

                {/* Play button overlay */}
                <Button
                    size="lg"
                    variant="outline"
                    className="rounded-full w-16 h-16 z-10 bg-background/80 backdrop-blur-sm hover:bg-background/90"
                    onClick={togglePlay}
                >
                    {isPlaying ? <Pause className="size-7" /> : <Play className="size-7 ml-1" />}
                </Button>
            </div>

            {/* Hidden audio element */}
            <audio
                ref={audioRef}
                crossOrigin="anonymous"
                onTimeUpdate={handleTimeUpdate}
                onLoadedMetadata={handleLoadedMetadata}
                onEnded={() => setIsPlaying(false)}
                onError={() => setError('Could not load audio')}
                onPlay={() => setIsPlaying(true)}
                onPause={() => setIsPlaying(false)}
            >
                <source src={src} type={mimeType} />
                Your browser does not support the audio tag.
            </audio>

            {/* Controls */}
            <div className="flex items-center gap-2 p-3 bg-background/90 border-t border-border">
                <Button size="icon" variant="ghost" className="h-8 w-8" onClick={togglePlay}>
                    {isPlaying ? <Pause className="size-4" /> : <Play className="size-4" />}
                </Button>

                <span className="text-xs text-muted-foreground min-w-[40px]">{formatTime(currentTime)}</span>

                <Slider className="flex-1" value={[currentTime]} max={duration || 100} step={0.1} onValueChange={handleSeek} />

                <span className="text-xs text-muted-foreground min-w-[40px]">{formatTime(duration)}</span>

                <Button size="icon" variant="ghost" className="h-8 w-8" onClick={toggleMute}>
                    {isMuted ? <VolumeX className="size-4" /> : <Volume2 className="size-4" />}
                </Button>
            </div>
        </div>
    );
});
