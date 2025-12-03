import { useEffect, useRef, useState } from 'react';
import { Volume2, VolumeX } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

const BACKGROUND_VIDEO_URL = 'https://assets.alma.now/videos/38e5c41c-1cc9-4762-81dd-224e8806c19f.mp4';
const BACKGROUND_AUDIO_URL = 'https://assets.alma.now/audios/My%20Favorite%20Things%20-%20Sleeping%20at%20Last%20(1).flac';
const MESSAGE_COPY = 'This is another AI Chat app choice prepared for you by yetone.';
const MESSAGE_DELAY = 10_000;
const CTA_DELAY_AFTER_MESSAGE = 1_000;
const EXIT_DURATION = 1_200;
const AUDIO_FADE_DURATION = 1_000;

interface OnboardingOverlayProps {
    onBeginReveal?: () => void;
    onComplete?: () => void;
}

export function OnboardingOverlay({ onBeginReveal, onComplete }: OnboardingOverlayProps) {
    const [messageVisible, setMessageVisible] = useState(false);
    const [ctaMounted, setCtaMounted] = useState(false);
    const [ctaVisible, setCtaVisible] = useState(false);
    const [audioMuted, setAudioMuted] = useState(false);
    const [isExiting, setIsExiting] = useState(false);
    const videoRef = useRef<HTMLVideoElement>(null);
    const audioRef = useRef<HTMLAudioElement>(null);
    const audioFadeFrame = useRef<number>();

    useEffect(() => {
        const messageTimer = window.setTimeout(() => setMessageVisible(true), MESSAGE_DELAY);

        return () => {
            window.clearTimeout(messageTimer);
        };
    }, []);

    useEffect(() => {
        if (!messageVisible) {
            setCtaMounted(false);
            setCtaVisible(false);
            return;
        }

        const timer = window.setTimeout(() => {
            setCtaMounted(true);
            window.requestAnimationFrame(() => setCtaVisible(true));
        }, CTA_DELAY_AFTER_MESSAGE);

        return () => {
            window.clearTimeout(timer);
        };
    }, [messageVisible]);

    useEffect(() => {
        const video = videoRef.current;
        if (!video) {
            return;
        }

        const handleCanPlay = () => {
            video.playbackRate = 0.75;
            video.play().catch(() => {
                // Autoplay might fail before user interaction; ignore silently.
            });
        };

        video.addEventListener('canplay', handleCanPlay);
        handleCanPlay();

        return () => {
            video.removeEventListener('canplay', handleCanPlay);
        };
    }, []);

    useEffect(() => {
        const audio = audioRef.current;
        if (!audio) {
            return;
        }

        audio.loop = true;
        audio.muted = audioMuted;

        if (!audioMuted) {
            audio.volume = 1;
            audio.play().catch(() => {
                // Autoplay might fail before user interaction; ignore silently.
            });
        } else {
            audio.pause();
        }
    }, [audioMuted]);

    useEffect(() => {
        return () => {
            if (audioFadeFrame.current) {
                window.cancelAnimationFrame(audioFadeFrame.current);
            }
        };
    }, []);

    const fadeOutAudio = () => {
        const audio = audioRef.current;
        if (!audio) {
            return;
        }

        if (audioFadeFrame.current) {
            window.cancelAnimationFrame(audioFadeFrame.current);
        }

        const initialVolume = audio.muted ? 0 : audio.volume;
        if (initialVolume === 0) {
            audio.pause();
            return;
        }

        const startTime = performance.now();

        const step = (now: number) => {
            const elapsed = now - startTime;
            const progress = Math.min(elapsed / AUDIO_FADE_DURATION, 1);
            audio.volume = initialVolume * (1 - progress);

            if (progress < 1) {
                audioFadeFrame.current = window.requestAnimationFrame(step);
            } else {
                audio.pause();
                audio.currentTime = 0;
            }
        };

        audioFadeFrame.current = window.requestAnimationFrame(step);
    };

    const handleToggleAudio = () => {
        setAudioMuted(prev => !prev);
    };

    const handleStart = () => {
        if (isExiting) {
            return;
        }

        setIsExiting(true);
        onBeginReveal?.();
        fadeOutAudio();

        window.setTimeout(() => {
            onComplete?.();
        }, EXIT_DURATION);
    };

    return (
        <div
            className={cn(
                'pointer-events-auto fixed inset-0 z-[200] flex items-center justify-center overflow-hidden bg-black transition-opacity duration-700',
                isExiting ? 'pointer-events-none opacity-0' : 'opacity-100'
            )}
        >
            <video
                ref={videoRef}
                className="absolute inset-0 h-full w-full scale-[1.12] object-cover"
                src={BACKGROUND_VIDEO_URL}
                autoPlay
                loop
                muted
                playsInline
            />
            <div className="absolute inset-0 bg-gradient-to-b from-black/40 via-black/60 to-black/80" />

            <audio ref={audioRef} src={BACKGROUND_AUDIO_URL} autoPlay loop />

            <button
                type="button"
                onClick={handleToggleAudio}
                className="absolute top-6 right-6 z-10 inline-flex items-center gap-2 rounded-full border border-white/40 bg-black/40 px-3 py-1 text-xs font-medium uppercase tracking-wide text-white opacity-90 transition hover:bg-white/10"
            >
                {audioMuted ? <VolumeX className="size-3.5" /> : <Volume2 className="size-3.5" />}
                {audioMuted ? 'Unmute' : 'Mute'}
            </button>

            <div className="relative z-10 flex h-full w-full max-w-3xl flex-col items-center px-6 pb-24 text-center text-white">
                <div className="flex w-full flex-1 items-center justify-center">
                    <div
                        className={cn(
                            'text-center text-3xl font-semibold leading-snug text-white/40 opacity-0 transition-[color,opacity] duration-1000 ease-out',
                            messageVisible && 'opacity-100 text-white drop-shadow-[0_10px_35px_rgba(0,0,0,0.45)]'
                        )}
                    >
                        {MESSAGE_COPY}
                    </div>
                </div>

                <div className="mb-32 flex min-h-[64px] w-full items-center justify-center">
                    {ctaMounted ? (
                        <Button
                            size="lg"
                            className={cn(
                                'min-w-[240px] bg-white/90 text-black shadow-2xl backdrop-blur-sm transition-[opacity,transform] duration-[1200ms] ease-out hover:bg-white focus-visible:ring-white/30',
                                ctaVisible ? 'opacity-100 translate-y-0 scale-100' : 'opacity-0 translate-y-4 scale-95'
                            )}
                            onClick={handleStart}
                            disabled={!ctaVisible}
                        >
                            Start Now
                        </Button>
                    ) : (
                        <div className="h-14 w-[240px] opacity-0" aria-hidden="true" />
                    )}
                </div>
            </div>
        </div>
    );
}
