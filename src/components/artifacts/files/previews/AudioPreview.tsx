import { memo, useRef, useState, useEffect } from 'react';
import { Play, Pause, Volume2, VolumeX, Music } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Slider } from '@/components/ui/slider';

interface AudioPreviewProps {
    src: string;
    filePath: string;
    mimeType: string;
}

export const AudioPreview = memo(function AudioPreview({ src, mimeType }: AudioPreviewProps) {
    const audioRef = useRef<HTMLAudioElement>(null);
    const [isPlaying, setIsPlaying] = useState(false);
    const [isMuted, setIsMuted] = useState(false);
    const [currentTime, setCurrentTime] = useState(0);
    const [duration, setDuration] = useState(0);
    const [error, setError] = useState<string | null>(null);

    // Reset state when src changes
    useEffect(() => {
        setIsPlaying(false);
        setCurrentTime(0);
        setDuration(0);
        setError(null);
        if (audioRef.current) {
            audioRef.current.load();
        }
    }, [src]);

    const togglePlay = () => {
        if (audioRef.current) {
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
            <div className="flex-1 flex items-center justify-center bg-muted/30">
                <div className="flex flex-col items-center gap-4">
                    <div className="w-32 h-32 rounded-full bg-primary/10 flex items-center justify-center">
                        <Music className="size-16 text-primary/60" />
                    </div>
                    <Button size="lg" variant="outline" className="rounded-full w-14 h-14" onClick={togglePlay}>
                        {isPlaying ? <Pause className="size-6" /> : <Play className="size-6 ml-1" />}
                    </Button>
                </div>
            </div>

            {/* Hidden audio element */}
            <audio
                ref={audioRef}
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
