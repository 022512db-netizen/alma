import { useEffect, useRef, useState } from 'react';
import { Volume2, VolumeX, Headphones, VolumeOff } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/utils';
import { BRAND_TITLE, BRAND_SUBTITLE } from '@/constants/branding';

const BACKGROUND_VIDEO_URL = 'https://assets.alma.now/videos/2842fbceda5c00dcc84c4c956649cbeb.mp4';
const BACKGROUND_AUDIO_URL = 'https://assets.alma.now/audios/My%20Favorite%20Things%20-%20Sleeping%20at%20Last%20(1).flac';
const TITLE_DELAY = 10_000;
const TITLE_FADE_DURATION = 5_000;
const SUBTITLE_DELAY_AFTER_TITLE = 3_000;
const SUBTITLE_FADE_DURATION = 5_000;
const BUTTON_FADE_DURATION = 15_000;
const BUTTON_DELAY_AFTER_SUBTITLE = 2_000;
const EXIT_DURATION = 2_500;
const AUDIO_FADE_DURATION = 3_000;
const MUTE_BUTTON_DELAY = 1_000;
const MUTE_BUTTON_FADE_DURATION = 1_500;
const AUDIO_CHECK_FADE_DURATION = 800;

interface OnboardingOverlayProps {
    onBeginReveal?: () => void;
    onComplete?: () => void;
}

type AudioCheckState = 'pending' | 'with-sound' | 'muted';

export function OnboardingOverlay({ onBeginReveal, onComplete }: OnboardingOverlayProps) {
    const { t } = useTranslation();
    const [audioCheckState, setAudioCheckState] = useState<AudioCheckState>('pending');
    const [audioCheckVisible, setAudioCheckVisible] = useState(true);
    const [titleVisible, setTitleVisible] = useState(false);
    const [subtitleVisible, setSubtitleVisible] = useState(false);
    const [buttonVisible, setButtonVisible] = useState(false);
    const [audioMuted, setAudioMuted] = useState(false);
    const [muteButtonVisible, setMuteButtonVisible] = useState(false);
    const [isExiting, setIsExiting] = useState(false);
    const videoRef = useRef<HTMLVideoElement>(null);
    const audioRef = useRef<HTMLAudioElement>(null);
    const audioFadeFrame = useRef<number>();

    const handleAudioCheckChoice = (withSound: boolean) => {
        setAudioCheckState(withSound ? 'with-sound' : 'muted');
        setAudioMuted(!withSound);

        // Start fade out animation
        setTimeout(() => {
            setAudioCheckVisible(false);
        }, 50);
    };

    // Only start the main experience after audio check is done
    useEffect(() => {
        if (audioCheckState === 'pending') {
            return;
        }

        const titleTimer = window.setTimeout(() => setTitleVisible(true), TITLE_DELAY);
        const muteButtonTimer = window.setTimeout(() => setMuteButtonVisible(true), MUTE_BUTTON_DELAY);

        return () => {
            window.clearTimeout(titleTimer);
            window.clearTimeout(muteButtonTimer);
        };
    }, [audioCheckState]);

    // Handle spacebar to skip animations sequentially
    useEffect(() => {
        const handleKeyDown = (e: KeyboardEvent) => {
            if (e.code !== 'Space' || isExiting) {
                return;
            }

            e.preventDefault();

            // Skip to next stage in sequence
            if (!titleVisible) {
                setTitleVisible(true);
            } else if (!subtitleVisible) {
                setSubtitleVisible(true);
            } else if (!buttonVisible) {
                setButtonVisible(true);
            }
        };

        window.addEventListener('keydown', handleKeyDown);
        return () => {
            window.removeEventListener('keydown', handleKeyDown);
        };
    }, [titleVisible, subtitleVisible, buttonVisible, isExiting]);

    useEffect(() => {
        if (!titleVisible) {
            setSubtitleVisible(false);
            return;
        }

        // Wait for title fade to complete + delay before showing subtitle
        const timer = window.setTimeout(() => {
            setSubtitleVisible(true);
        }, TITLE_FADE_DURATION + SUBTITLE_DELAY_AFTER_TITLE);

        return () => {
            window.clearTimeout(timer);
        };
    }, [titleVisible]);

    useEffect(() => {
        if (!subtitleVisible) {
            setButtonVisible(false);
            return;
        }

        // Wait for subtitle fade to complete + delay before showing button
        const timer = window.setTimeout(() => {
            setButtonVisible(true);
        }, SUBTITLE_FADE_DURATION + BUTTON_DELAY_AFTER_SUBTITLE);

        return () => {
            window.clearTimeout(timer);
        };
    }, [subtitleVisible]);

    // Only start video after audio check is done
    useEffect(() => {
        if (audioCheckState === 'pending') {
            return;
        }

        const video = videoRef.current;
        if (!video) {
            return;
        }

        const handleCanPlay = () => {
            video.playbackRate = 0.3;
            video.play().catch(() => {
                // Autoplay might fail before user interaction; ignore silently.
            });
        };

        video.addEventListener('canplay', handleCanPlay);
        handleCanPlay();

        return () => {
            video.removeEventListener('canplay', handleCanPlay);
        };
    }, [audioCheckState]);

    // Only start audio after audio check is done
    useEffect(() => {
        if (audioCheckState === 'pending') {
            return;
        }

        const audio = audioRef.current;
        if (!audio) {
            return;
        }

        audio.loop = true;
        audio.muted = audioMuted;

        if (!audioMuted) {
            audio.volume = 0.8;
            audio.play().catch(() => {
                // Autoplay might fail before user interaction; ignore silently.
            });
        } else {
            audio.pause();
        }
    }, [audioMuted, audioCheckState]);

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
                'pointer-events-auto fixed inset-0 z-[200] flex items-center justify-center overflow-hidden bg-black transition-opacity duration-[2000ms]',
                isExiting ? 'pointer-events-none opacity-0' : 'opacity-100'
            )}
        >
            {/* Video - only rendered after audio check */}
            {audioCheckState !== 'pending' && (
                <video ref={videoRef} className="absolute inset-0 h-full w-full object-cover" src={BACKGROUND_VIDEO_URL} autoPlay loop muted playsInline />
            )}
            <div className="absolute inset-0 bg-gradient-to-b from-black/35 via-black/35 to-black/55" />

            {/* Audio - only rendered after audio check */}
            {audioCheckState !== 'pending' && <audio ref={audioRef} src={BACKGROUND_AUDIO_URL} autoPlay loop />}

            {/* Audio Check Screen */}
            {audioCheckState === 'pending' && (
                <div
                    className={cn(
                        'absolute inset-0 z-50 flex items-center justify-center transition-opacity ease-out',
                        audioCheckVisible ? 'opacity-100' : 'opacity-0 pointer-events-none'
                    )}
                    style={{ transitionDuration: `${AUDIO_CHECK_FADE_DURATION}ms` }}
                >
                    <div className="flex flex-col items-center gap-8 px-6 text-center">
                        {/* Icon */}
                        <div className="relative">
                            <div className="absolute inset-0 animate-pulse rounded-full bg-white/10 blur-2xl" />
                            <div className="relative flex h-32 w-32 items-center justify-center rounded-full border border-white/20 bg-white/5 backdrop-blur-sm">
                                <Headphones className="h-14 w-14 text-white/90" strokeWidth={1.5} />
                            </div>
                        </div>

                        {/* Title */}
                        <div className="space-y-3">
                            <h2 className="text-2xl font-medium text-white/95 drop-shadow-lg" style={{ fontFamily: '"Slabo 27px", serif' }}>
                                {t('onboarding.audioCheck.title')}
                            </h2>
                            <p className="max-w-md text-base text-white/60">{t('onboarding.audioCheck.description')}</p>
                        </div>

                        {/* Buttons */}
                        <div className="flex flex-col gap-3 sm:flex-row sm:gap-4">
                            <button
                                type="button"
                                onClick={() => handleAudioCheckChoice(true)}
                                className="group flex min-w-[200px] items-center justify-center gap-3 rounded-full border border-white/30 bg-white/10 px-6 py-3.5 text-sm font-medium text-white backdrop-blur-sm transition-all duration-300 hover:border-white/50 hover:bg-white/20 focus:outline-none focus-visible:ring-2 focus-visible:ring-white/30"
                            >
                                <Volume2 className="h-5 w-5 transition-transform group-hover:scale-110" />
                                <span>{t('onboarding.audioCheck.withSound')}</span>
                            </button>
                            <button
                                type="button"
                                onClick={() => handleAudioCheckChoice(false)}
                                className="group flex min-w-[200px] items-center justify-center gap-3 rounded-full border border-white/20 bg-white/5 px-6 py-3.5 text-sm font-medium text-white/70 backdrop-blur-sm transition-all duration-300 hover:border-white/30 hover:bg-white/10 hover:text-white/90 focus:outline-none focus-visible:ring-2 focus-visible:ring-white/30"
                            >
                                <VolumeOff className="h-5 w-5 transition-transform group-hover:scale-110" />
                                <span>{t('onboarding.audioCheck.muted')}</span>
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {/* Main Content - only shown after audio check */}
            {audioCheckState !== 'pending' && (
                <>
                    <div className="pointer-events-none relative z-10 mx-auto h-full w-full max-w-3xl px-6 text-center text-white">
                        <div className="pointer-events-none absolute inset-x-0 top-1/2 -translate-y-1/2 px-6 flex flex-col items-center gap-4">
                            <div
                                className={cn(
                                    'text-7xl font-medium opacity-0 transition-opacity ease-out',
                                    titleVisible && 'opacity-100 text-white drop-shadow-[0_10px_35px_rgba(0,0,0,0.45)]'
                                )}
                                style={{
                                    fontFamily: '"Slabo 27px", serif',
                                    transitionDuration: `${TITLE_FADE_DURATION}ms`,
                                }}
                            >
                                {BRAND_TITLE}
                            </div>
                            <div
                                className={cn(
                                    'mx-auto max-w-2xl text-xl leading-relaxed opacity-0 transition-opacity ease-out',
                                    subtitleVisible && 'opacity-100 text-white/80 drop-shadow-[0_10px_35px_rgba(0,0,0,0.45)]'
                                )}
                                style={{
                                    fontFamily: '"Slabo 27px", serif',
                                    transitionDuration: `${SUBTITLE_FADE_DURATION}ms`,
                                }}
                            >
                                {BRAND_SUBTITLE}
                            </div>
                        </div>

                        <div className="pointer-events-none absolute inset-x-0 top-1/2 flex justify-center">
                            <div className="mt-32 flex min-h-[64px] w-full items-center justify-center">
                                <button
                                    type="button"
                                    className={cn(
                                        'rounded-full border border-white/40 bg-white/10 px-8 py-2.5 text-sm font-medium tracking-wide text-white backdrop-blur-sm transition-all duration-300 hover:bg-white/20 hover:border-white/60 focus:outline-none focus-visible:ring-2 focus-visible:ring-white/30',
                                        buttonVisible ? 'pointer-events-auto opacity-100' : 'pointer-events-none !opacity-0',
                                        isExiting && 'backdrop-blur-none'
                                    )}
                                    style={{
                                        transition: `opacity ${BUTTON_FADE_DURATION}ms ease-out, visibility ${BUTTON_FADE_DURATION}ms ease-out, background-color 300ms, border-color 300ms`,
                                    }}
                                    onClick={handleStart}
                                    disabled={!buttonVisible}
                                >
                                    Start Now
                                </button>
                            </div>
                        </div>
                    </div>

                    <button
                        type="button"
                        onClick={handleToggleAudio}
                        className={cn(
                            'absolute top-6 right-6 z-30 inline-flex items-center justify-center rounded-full border border-white/40 bg-black/40 p-1.5 text-white transition hover:bg-white/10',
                            muteButtonVisible ? 'opacity-90' : 'opacity-0'
                        )}
                        style={
                            {
                                WebkitAppRegion: 'no-drag',
                                transitionDuration: `${MUTE_BUTTON_FADE_DURATION}ms`,
                            } as React.CSSProperties
                        }
                    >
                        {audioMuted ? <VolumeX className="size-3.5" /> : <Volume2 className="size-3.5" />}
                    </button>
                </>
            )}
        </div>
    );
}
