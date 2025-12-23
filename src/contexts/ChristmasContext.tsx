'use client';

import { createContext, useContext, useState, useCallback, useRef, useEffect, type ReactNode } from 'react';

const CHRISTMAS_MUSIC_URL = "https://assets.alma.now/audios/Vienna%20Boys'%20Choir-Jingle%20Bells.m4a";
const MUSIC_VOLUME = 0.7;
const STORAGE_KEY_EFFECT = 'christmas-effect-enabled';
const STORAGE_KEY_MUSIC = 'christmas-music-muted';

// Check if it's Christmas time (Dec 24th 18:30+ or Dec 25th all day)
function isChristmasTime(): boolean {
    const now = new Date();
    const month = now.getMonth(); // 0-indexed, December = 11
    const date = now.getDate();
    const hour = now.getHours();
    const minute = now.getMinutes();

    if (month !== 11) return false; // Not December

    // December 25th - all day
    if (date === 25) return true;

    // December 24th - from 18:30 onwards (Christmas Eve)
    if (date === 24 && (hour > 18 || (hour === 18 && minute >= 30))) return true;

    return false;
}

function getStoredBoolean(key: string, defaultValue: boolean): boolean {
    try {
        const stored = localStorage.getItem(key);
        if (stored === null) return defaultValue;
        return stored === 'true';
    } catch {
        return defaultValue;
    }
}

interface ChristmasContextType {
    isSnowing: boolean;
    isEffectEnabled: boolean;
    isMusicMuted: boolean;
    enableChristmasForThread: (threadId: string) => void;
    setCurrentThread: (threadId: string | null) => void;
    toggleEffect: () => void;
    toggleMusicMute: () => void;
    isChristmasThread: boolean;
}

const ChristmasContext = createContext<ChristmasContextType | null>(null);

export function ChristmasProvider({ children }: { children: ReactNode }) {
    const [isEffectEnabled, setIsEffectEnabled] = useState(() => getStoredBoolean(STORAGE_KEY_EFFECT, true));
    const [isMusicMuted, setIsMusicMuted] = useState(() => getStoredBoolean(STORAGE_KEY_MUSIC, false));
    const [isChristmasThread, setIsChristmasThread] = useState(false);
    const christmasThreadsRef = useRef<Set<string>>(new Set());
    const currentThreadIdRef = useRef<string | null>(null);
    const audioRef = useRef<HTMLAudioElement | null>(null);
    const hasAutoPlayedRef = useRef(false);

    // Initialize audio element
    useEffect(() => {
        const audio = new Audio(CHRISTMAS_MUSIC_URL);
        audio.loop = true;
        audio.volume = MUSIC_VOLUME;
        audioRef.current = audio;

        return () => {
            audio.pause();
            audio.src = '';
        };
    }, []);

    // Handle music playback based on Christmas thread and mute state
    useEffect(() => {
        const audio = audioRef.current;
        if (!audio) return;

        if (isChristmasThread && !isMusicMuted) {
            // Auto-play when entering Christmas thread (only once per session)
            if (!hasAutoPlayedRef.current) {
                hasAutoPlayedRef.current = true;
            }
            audio.play().catch(() => {
                // Browser may block autoplay, user needs to interact first
            });
        } else {
            audio.pause();
        }
    }, [isChristmasThread, isMusicMuted]);

    const enableChristmasForThread = useCallback((threadId: string) => {
        // Only enable Christmas effects during Christmas time
        if (!isChristmasTime()) return;

        christmasThreadsRef.current.add(threadId);
        // If this is the current thread, mark as Christmas thread
        if (currentThreadIdRef.current === threadId) {
            setIsChristmasThread(true);
        }
    }, []);

    const setCurrentThread = useCallback((threadId: string | null) => {
        currentThreadIdRef.current = threadId;
        // Check if this thread has Christmas enabled (and it's still Christmas day)
        const hasChristmas = threadId && isChristmasTime() ? christmasThreadsRef.current.has(threadId) : false;
        setIsChristmasThread(hasChristmas);
    }, []);

    const toggleEffect = useCallback(() => {
        setIsEffectEnabled(prev => {
            const newValue = !prev;
            try {
                localStorage.setItem(STORAGE_KEY_EFFECT, String(newValue));
            } catch {
                // Ignore localStorage errors
            }
            return newValue;
        });
    }, []);

    const toggleMusicMute = useCallback(() => {
        setIsMusicMuted(prev => {
            const newValue = !prev;
            try {
                localStorage.setItem(STORAGE_KEY_MUSIC, String(newValue));
            } catch {
                // Ignore localStorage errors
            }
            return newValue;
        });
    }, []);

    // Only show snow if it's a Christmas thread AND effects are enabled
    const isSnowing = isChristmasThread && isEffectEnabled;

    return (
        <ChristmasContext.Provider
            value={{
                isSnowing,
                isEffectEnabled,
                isMusicMuted,
                enableChristmasForThread,
                setCurrentThread,
                toggleEffect,
                toggleMusicMute,
                isChristmasThread,
            }}
        >
            {children}
        </ChristmasContext.Provider>
    );
}

// eslint-disable-next-line react-refresh/only-export-components
export function useChristmas() {
    const context = useContext(ChristmasContext);
    if (!context) {
        throw new Error('useChristmas must be used within a ChristmasProvider');
    }
    return context;
}
