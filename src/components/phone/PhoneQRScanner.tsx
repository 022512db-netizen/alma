// Full-screen QR scanner for pairing with the Mac. The camera preview fills
// the screen behind a viewfinder cut-out; frames are decoded on a small
// canvas with jsQR (loaded on demand — the desktop bundle never pays for it).
//
// `onDecode` decides whether a code is the one we want: return true to
// accept (the scanner flashes, buzzes and stops), false to keep scanning and
// show "not an Alma code" under the finder.

import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'framer-motion';
import { ClipboardPaste, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

type ScanState = 'starting' | 'scanning' | 'denied' | 'unavailable' | 'accepted';

interface PhoneQRScannerProps {
    open: boolean;
    onClose: () => void;
    /** Return true when the decoded text is what we were waiting for. */
    onDecode: (text: string) => boolean | Promise<boolean>;
    /** Optional secondary route shown under the finder. */
    onPaste?: () => void;
}

const FINDER = 236;
const DECODE_EVERY_MS = 110;
const DECODE_WIDTH = 480;

export function PhoneQRScanner({ open, onClose, onDecode, onPaste }: PhoneQRScannerProps) {
    const { t } = useI18n();
    const videoRef = useRef<HTMLVideoElement>(null);
    const streamRef = useRef<MediaStream | null>(null);
    const rafRef = useRef(0);
    const lastDecodeRef = useRef(0);
    const lastTextRef = useRef<{ text: string; at: number } | null>(null);
    const doneRef = useRef(false);
    const [state, setState] = useState<ScanState>('starting');
    const [rejected, setRejected] = useState(false);

    const stop = useCallback(() => {
        cancelAnimationFrame(rafRef.current);
        streamRef.current?.getTracks().forEach(track => track.stop());
        streamRef.current = null;
        if (videoRef.current) videoRef.current.srcObject = null;
    }, []);

    useEffect(() => {
        if (!open) return;
        doneRef.current = false;
        lastTextRef.current = null;
        setRejected(false);
        setState('starting');

        let cancelled = false;
        (async () => {
            if (!navigator.mediaDevices?.getUserMedia) {
                setState('unavailable');
                return;
            }
            let stream: MediaStream;
            try {
                stream = await navigator.mediaDevices.getUserMedia({
                    video: { facingMode: { ideal: 'environment' }, width: { ideal: 1280 }, height: { ideal: 720 } },
                    audio: false,
                });
            } catch (err) {
                if (cancelled) return;
                const name = err instanceof Error ? err.name : '';
                setState(name === 'NotAllowedError' || name === 'SecurityError' ? 'denied' : 'unavailable');
                return;
            }
            if (cancelled) {
                stream.getTracks().forEach(track => track.stop());
                return;
            }
            streamRef.current = stream;
            const video = videoRef.current;
            if (!video) return;
            video.srcObject = stream;
            try {
                await video.play();
            } catch {
                /* autoplay policies never block a muted inline video, but be safe */
            }
            if (cancelled) return;
            setState('scanning');

            const { default: jsQR } = await import('jsqr');
            if (cancelled) return;
            const canvas = document.createElement('canvas');
            const ctx = canvas.getContext('2d', { willReadFrequently: true });
            if (!ctx) {
                setState('unavailable');
                return;
            }

            const tick = async (now: number) => {
                if (cancelled || doneRef.current) return;
                rafRef.current = requestAnimationFrame(tick);
                if (now - lastDecodeRef.current < DECODE_EVERY_MS) return;
                if (video.readyState < HTMLMediaElement.HAVE_ENOUGH_DATA || !video.videoWidth) return;
                lastDecodeRef.current = now;

                // Decode the centre of the frame at a modest resolution: the
                // finder tells the user where to hold the code, and a smaller
                // buffer keeps each pass well under a frame.
                const vw = video.videoWidth;
                const vh = video.videoHeight;
                const side = Math.min(vw, vh) * 0.72;
                const sx = (vw - side) / 2;
                const sy = (vh - side) / 2;
                const size = Math.min(DECODE_WIDTH, Math.round(side));
                if (canvas.width !== size) canvas.width = canvas.height = size;
                ctx.drawImage(video, sx, sy, side, side, 0, 0, size, size);
                const image = ctx.getImageData(0, 0, size, size);
                const hit = jsQR(image.data, size, size, { inversionAttempts: 'dontInvert' });
                if (!hit?.data) return;

                // Same code sitting in the finder: don't re-judge it every 110ms.
                const prev = lastTextRef.current;
                if (prev && prev.text === hit.data && now - prev.at < 2000) return;
                lastTextRef.current = { text: hit.data, at: now };

                const ok = await onDecode(hit.data);
                if (cancelled) return;
                if (ok) {
                    doneRef.current = true;
                    setState('accepted');
                    void window.almaHaptics?.notify('success');
                    stop();
                } else {
                    setRejected(true);
                    void window.almaHaptics?.notify('warning');
                    window.setTimeout(() => setRejected(false), 1600);
                }
            };
            rafRef.current = requestAnimationFrame(tick);
        })();

        return () => {
            cancelled = true;
            stop();
        };
    }, [open, onDecode, stop]);

    const cameraOff = state === 'denied' || state === 'unavailable';

    return createPortal(
        <AnimatePresence>
            {open && (
                <motion.div
                    className="fixed inset-0 z-[140] bg-black text-white"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 1 }}
                    exit={{ opacity: 0 }}
                    transition={{ duration: 0.22 }}
                    role="dialog"
                    aria-modal="true"
                >
                    <video ref={videoRef} playsInline muted autoPlay className={cn('absolute inset-0 h-full w-full object-cover', cameraOff && 'hidden')} />

                    {/* Finder: the box-shadow paints the dimmed surround, so the cut-out is
                        exactly the finder and nothing else is layered over the preview. */}
                    <div className="absolute inset-0 flex items-center justify-center">
                        <div
                            className={cn(
                                'relative rounded-[28px] transition-[box-shadow,transform] duration-300',
                                state === 'accepted' && 'scale-95',
                                rejected && 'animate-[phone-shake_0.4s_ease-in-out]'
                            )}
                            style={{
                                width: FINDER,
                                height: FINDER,
                                boxShadow: `0 0 0 100vmax rgba(0,0,0,${cameraOff ? 0.85 : 0.55})`,
                            }}
                        >
                            <Corner className="left-0 top-0 rounded-tl-[28px] border-l-[3px] border-t-[3px]" ok={state === 'accepted'} />
                            <Corner className="right-0 top-0 rounded-tr-[28px] border-r-[3px] border-t-[3px]" ok={state === 'accepted'} />
                            <Corner className="bottom-0 left-0 rounded-bl-[28px] border-b-[3px] border-l-[3px]" ok={state === 'accepted'} />
                            <Corner className="bottom-0 right-0 rounded-br-[28px] border-b-[3px] border-r-[3px]" ok={state === 'accepted'} />
                            {state === 'scanning' && (
                                <motion.div
                                    className="absolute inset-x-5 h-px bg-white/70 shadow-[0_0_12px_2px_rgba(255,255,255,0.5)]"
                                    initial={{ top: 24 }}
                                    animate={{ top: [24, FINDER - 24, 24] }}
                                    transition={{ duration: 2.4, ease: 'easeInOut', repeat: Infinity }}
                                />
                            )}
                        </div>
                    </div>

                    {/* Nav bar */}
                    <div className="absolute inset-x-0 top-0 flex items-center px-3" style={{ paddingTop: 'calc(env(safe-area-inset-top) + 6px)' }}>
                        <button
                            type="button"
                            onClick={onClose}
                            aria-label={t('phone.sheet.cancel', 'Cancel')}
                            className="flex h-11 w-11 items-center justify-center rounded-full bg-white/15 active:bg-white/30"
                        >
                            <X size={22} />
                        </button>
                        <div className="flex-1 pr-11 text-center text-[17px] font-semibold">{t('phone.pair.scanTitle', 'Scan the code on your Mac')}</div>
                    </div>

                    {/* Caption + secondary route */}
                    <div
                        className="absolute inset-x-0 bottom-0 flex flex-col items-center gap-5 px-8 text-center"
                        style={{ paddingBottom: 'calc(env(safe-area-inset-bottom) + 28px)' }}
                    >
                        <p className={cn('max-w-[300px] text-[15px] leading-6 transition-colors', rejected ? 'text-amber-300' : 'text-white/80')}>
                            {rejected
                                ? t('phone.pair.notAlmaCode', 'Not an Alma pairing code')
                                : state === 'starting'
                                  ? t('phone.pair.cameraStarting', 'Starting camera…')
                                  : state === 'denied'
                                    ? t('phone.pair.cameraDenied', 'Camera access is off. Allow it in iOS Settings → Alma.')
                                    : state === 'unavailable'
                                      ? t('phone.pair.cameraUnavailable', 'The camera isn’t available here.')
                                      : state === 'accepted'
                                        ? t('phone.pair.connected', 'Connected')
                                        : t('phone.pair.scanHint', 'On your Mac, open Alma → Settings → Remote Access.')}
                        </p>
                        {onPaste && state !== 'accepted' && (
                            <button
                                type="button"
                                onClick={onPaste}
                                className="flex h-12 items-center gap-2 rounded-full bg-white/15 px-5 text-[16px] font-medium active:bg-white/30"
                            >
                                <ClipboardPaste size={18} />
                                {t('phone.pair.paste', 'Paste pairing link')}
                            </button>
                        )}
                    </div>
                </motion.div>
            )}
        </AnimatePresence>,
        document.body
    );
}

function Corner({ className, ok }: { className: string; ok: boolean }) {
    return <span className={cn('absolute h-10 w-10 transition-colors duration-300', ok ? 'border-emerald-400' : 'border-white', className)} />;
}
