'use client';

import { useEffect, useRef, memo } from 'react';
import { useChristmas } from '@/contexts/ChristmasContext';
import { useTheme } from '@/hooks';

const SNOWFLAKE_COUNT_DARK = 150;
const SNOWFLAKE_COUNT_LIGHT = 220; // More snowflakes in light mode for better visibility

interface Snowflake {
    x: number;
    y: number;
    radius: number;
    speed: number;
    wind: number;
    opacity: number;
    wobble: number;
    wobbleSpeed: number;
    drift: number;
}

export const Snowfall = memo(function Snowfall() {
    const { isSnowing } = useChristmas();
    const { effectiveTheme } = useTheme();
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const snowflakesRef = useRef<Snowflake[]>([]);
    const animationRef = useRef<number | null>(null);
    const timeRef = useRef(0);
    const isDark = effectiveTheme === 'dark';

    useEffect(() => {
        if (!isSnowing) {
            if (animationRef.current) {
                cancelAnimationFrame(animationRef.current);
                animationRef.current = null;
            }
            return;
        }

        const canvas = canvasRef.current;
        if (!canvas) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        const resizeCanvas = () => {
            canvas.width = window.innerWidth;
            canvas.height = window.innerHeight;
        };

        resizeCanvas();
        window.addEventListener('resize', resizeCanvas);

        // Initialize snowflakes with realistic distribution
        // Reinitialize when theme changes or first load
        const targetCount = isDark ? SNOWFLAKE_COUNT_DARK : SNOWFLAKE_COUNT_LIGHT;
        if (snowflakesRef.current.length !== targetCount) {
            snowflakesRef.current = [];
            for (let i = 0; i < targetCount; i++) {
                snowflakesRef.current.push(createSnowflake(canvas.width, canvas.height, true));
            }
        }

        const animate = () => {
            timeRef.current += 0.016; // ~60fps
            ctx.clearRect(0, 0, canvas.width, canvas.height);

            // Global wind that changes over time
            const globalWind = Math.sin(timeRef.current * 0.3) * 0.3;

            snowflakesRef.current.forEach(flake => {
                // Update position with physics
                flake.y += flake.speed;
                flake.wobble += flake.wobbleSpeed;

                // Horizontal movement: wind + wobble + drift
                const wobbleX = Math.sin(flake.wobble) * flake.drift;
                flake.x += flake.wind + globalWind + wobbleX;

                // Reset snowflake when it goes off screen
                if (flake.y > canvas.height + 10) {
                    Object.assign(flake, createSnowflake(canvas.width, canvas.height, false));
                }
                if (flake.x > canvas.width + 10) {
                    flake.x = -10;
                }
                if (flake.x < -10) {
                    flake.x = canvas.width + 10;
                }

                // Draw snowflake with gradient
                const gradient = ctx.createRadialGradient(flake.x, flake.y, 0, flake.x, flake.y, flake.radius);
                if (isDark) {
                    gradient.addColorStop(0, `rgba(255, 255, 255, ${flake.opacity})`);
                    gradient.addColorStop(0.5, `rgba(255, 255, 255, ${flake.opacity * 0.8})`);
                    gradient.addColorStop(1, `rgba(255, 255, 255, 0)`);
                } else {
                    // Light mode: use blur shadow + slightly gray-blue tinted snow
                    ctx.shadowColor = 'rgba(80, 110, 150, 0.6)';
                    ctx.shadowBlur = flake.radius * 2;
                    ctx.shadowOffsetX = 0;
                    ctx.shadowOffsetY = 0.5;
                    // Slightly gray-blue core for visibility
                    gradient.addColorStop(0, `rgba(210, 225, 245, ${flake.opacity})`);
                    gradient.addColorStop(0.4, `rgba(225, 238, 252, ${flake.opacity * 0.85})`);
                    gradient.addColorStop(1, `rgba(240, 248, 255, 0)`);
                }

                ctx.beginPath();
                ctx.arc(flake.x, flake.y, flake.radius, 0, Math.PI * 2);
                ctx.fillStyle = gradient;
                ctx.fill();

                // Reset shadow for next flake
                if (!isDark) {
                    ctx.shadowColor = 'transparent';
                    ctx.shadowBlur = 0;
                }
            });

            animationRef.current = requestAnimationFrame(animate);
        };

        animate();

        return () => {
            window.removeEventListener('resize', resizeCanvas);
            if (animationRef.current) {
                cancelAnimationFrame(animationRef.current);
            }
        };
    }, [isSnowing, isDark]);

    if (!isSnowing) return null;

    return <canvas ref={canvasRef} className="fixed inset-0 pointer-events-none z-[200]" style={{ background: 'transparent' }} />;
});

function createSnowflake(width: number, height: number, randomY: boolean): Snowflake {
    // Size distribution: more small flakes, fewer large ones
    const sizeRandom = Math.random();
    const radius = sizeRandom < 0.7 ? Math.random() * 2 + 1 : Math.random() * 3 + 2;

    // Speed based on size (larger = faster due to weight)
    const speed = radius * 0.4 + Math.random() * 0.5;

    return {
        x: Math.random() * width,
        y: randomY ? Math.random() * height : -10 - Math.random() * 50,
        radius,
        speed,
        wind: Math.random() * 0.4 - 0.2,
        opacity: Math.random() * 0.5 + 0.5,
        wobble: Math.random() * Math.PI * 2,
        wobbleSpeed: Math.random() * 0.03 + 0.01,
        drift: Math.random() * 0.8 + 0.2,
    };
}

interface SnowAccumulationProps {
    // 'hanging' = snow hangs down from top (like icicles from a roof)
    // 'piling' = snow piles up from bottom (like snow on ground)
    // 'piling-rounded' = snow piles up with edges draping down along rounded corners
    variant: 'hanging' | 'piling' | 'piling-rounded';
    className?: string;
    borderRadius?: number; // for piling-rounded variant
    heightScale?: number; // scale the snow height (default 1)
    showSparkles?: boolean; // show sparkle animation (default true)
}

export const SnowAccumulation = memo(function SnowAccumulation({
    variant,
    className = '',
    borderRadius = 12,
    heightScale = 1,
    showSparkles = true,
}: SnowAccumulationProps) {
    const { isSnowing } = useChristmas();
    const { effectiveTheme } = useTheme();
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const bumpDataRef = useRef<number[] | null>(null);
    const isDark = effectiveTheme === 'dark';

    useEffect(() => {
        if (!isSnowing) return;

        const canvas = canvasRef.current;
        if (!canvas) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        const draw = () => {
            const width = canvas.width;
            const height = canvas.height;

            ctx.clearRect(0, 0, width, height);

            // Generate consistent bumps with multiple frequencies for more organic look
            const segments = Math.ceil(width / 10); // More segments for smoother curves
            if (!bumpDataRef.current || bumpDataRef.current.length !== segments + 1) {
                bumpDataRef.current = [];
                for (let i = 0; i <= segments; i++) {
                    // Layer multiple sine waves for natural-looking bumps
                    const noise = Math.sin(i * 0.5) * 2.5 + Math.sin(i * 1.2) * 1.5 + Math.sin(i * 2.3) * 0.8 + Math.random() * 1.5;
                    bumpDataRef.current.push(noise);
                }
            }

            // Main snow gradient - adjust based on theme
            const gradient = ctx.createLinearGradient(0, 0, 0, height);
            if (isDark) {
                gradient.addColorStop(0, 'rgba(255, 255, 255, 0.98)');
                gradient.addColorStop(0.3, 'rgba(250, 252, 255, 0.95)');
                gradient.addColorStop(0.7, 'rgba(240, 245, 250, 0.92)');
                gradient.addColorStop(1, 'rgba(230, 238, 245, 0.88)');
            } else {
                // Light mode: more visible blue-tinted snow
                gradient.addColorStop(0, 'rgba(235, 245, 255, 0.98)');
                gradient.addColorStop(0.3, 'rgba(220, 235, 250, 0.95)');
                gradient.addColorStop(0.7, 'rgba(200, 220, 240, 0.92)');
                gradient.addColorStop(1, 'rgba(180, 205, 230, 0.88)');
            }

            ctx.fillStyle = gradient;
            ctx.beginPath();

            if (variant === 'hanging') {
                // Layer 1: Shadow layer for depth - stronger in light mode
                const shadowGradient = ctx.createLinearGradient(0, 0, 0, 16);
                if (isDark) {
                    shadowGradient.addColorStop(0, 'rgba(220, 230, 245, 0.5)');
                    shadowGradient.addColorStop(1, 'rgba(200, 215, 235, 0.3)');
                } else {
                    shadowGradient.addColorStop(0, 'rgba(160, 180, 210, 0.7)');
                    shadowGradient.addColorStop(1, 'rgba(140, 165, 200, 0.5)');
                }

                ctx.fillStyle = shadowGradient;
                ctx.beginPath();
                ctx.moveTo(0, 0);
                ctx.lineTo(0, 7);
                for (let i = 0; i <= segments; i++) {
                    const x = (i / segments) * width;
                    const bump = bumpDataRef.current![i] * 1.15;
                    const y = 7 + bump;
                    if (i === 0) {
                        ctx.lineTo(x, y);
                    } else {
                        const cpX = x - width / segments / 2;
                        ctx.quadraticCurveTo(cpX, y + 1, x, y);
                    }
                }
                ctx.lineTo(width, 0);
                ctx.closePath();
                ctx.fill();

                // Layer 2: Main snow layer
                ctx.fillStyle = gradient;
                ctx.beginPath();
                ctx.moveTo(0, 0);
                ctx.lineTo(0, 6);
                for (let i = 0; i <= segments; i++) {
                    const x = (i / segments) * width;
                    const bump = bumpDataRef.current![i];
                    const y = 6 + bump;
                    if (i === 0) {
                        ctx.lineTo(x, y);
                    } else {
                        const cpX = x - width / segments / 2;
                        ctx.quadraticCurveTo(cpX, y + 1, x, y);
                    }
                }
                ctx.lineTo(width, 0);
                ctx.closePath();
                ctx.fill();
            } else if (variant === 'piling-rounded') {
                // Snow piles on top with edges draping down along the outside of the input's border radius
                // Canvas is positioned: extends 4px beyond input on each side, 14px above input top
                const inputLeft = 4; // Left edge of input in canvas coords
                const inputRight = width - 4; // Right edge of input
                const inputTop = 14; // Top edge of input
                const edgeHeight = 2 * heightScale;

                // Layer 1: Shadow layer for depth - stronger in light mode
                const shadowGradient = ctx.createLinearGradient(0, 0, 0, inputTop);
                if (isDark) {
                    shadowGradient.addColorStop(0, 'rgba(215, 228, 242, 0.6)');
                    shadowGradient.addColorStop(1, 'rgba(230, 240, 250, 0.3)');
                } else {
                    shadowGradient.addColorStop(0, 'rgba(150, 175, 205, 0.75)');
                    shadowGradient.addColorStop(1, 'rgba(170, 195, 220, 0.5)');
                }

                ctx.fillStyle = shadowGradient;
                ctx.beginPath();
                ctx.moveTo(inputLeft - 1, inputTop + 1);
                ctx.lineTo(inputLeft - 1, inputTop - edgeHeight);

                for (let i = 1; i < segments; i++) {
                    const x = inputLeft + (i / segments) * (inputRight - inputLeft);
                    const bump = bumpDataRef.current![i] * 0.7 * heightScale;
                    const t = i / segments;
                    const edgeTaper = 0.5 + 0.5 * Math.sin(t * Math.PI);
                    const baseHeight = 11 * heightScale;
                    const y = inputTop - (baseHeight * edgeTaper + bump * edgeTaper) + 1;
                    const segmentWidth = (inputRight - inputLeft) / segments;
                    const cpX = x - segmentWidth / 2;
                    const cpY = i <= 2 || i >= segments - 2 ? y : y - 0.5 * edgeTaper * heightScale;
                    ctx.quadraticCurveTo(cpX, cpY, x, y);
                }

                ctx.lineTo(inputRight + 1, inputTop - edgeHeight);
                ctx.lineTo(inputRight + 1, inputTop + 1);
                ctx.closePath();
                ctx.fill();

                // Layer 2: Main snow body
                ctx.fillStyle = gradient;
                ctx.beginPath();
                ctx.moveTo(inputLeft - 1, inputTop);
                ctx.lineTo(inputLeft - 1, inputTop - edgeHeight);

                for (let i = 1; i < segments; i++) {
                    const x = inputLeft + (i / segments) * (inputRight - inputLeft);
                    const bump = bumpDataRef.current![i] * 0.6 * heightScale;
                    const t = i / segments;
                    const edgeTaper = 0.5 + 0.5 * Math.sin(t * Math.PI);
                    const baseHeight = 10 * heightScale;
                    const y = inputTop - (baseHeight * edgeTaper + bump * edgeTaper);
                    const segmentWidth = (inputRight - inputLeft) / segments;
                    const cpX = x - segmentWidth / 2;
                    const cpY = i <= 2 || i >= segments - 2 ? y : y - 0.5 * edgeTaper * heightScale;
                    ctx.quadraticCurveTo(cpX, cpY, x, y);
                }

                ctx.lineTo(inputRight + 1, inputTop - edgeHeight);
                ctx.lineTo(inputRight + 1, inputTop);
                ctx.closePath();
                ctx.fill();

                // Left corner drape - thin snow following border radius down
                ctx.beginPath();
                ctx.moveTo(inputLeft, inputTop);
                ctx.lineTo(inputLeft - 2, inputTop);
                ctx.lineTo(inputLeft - 2, inputTop + borderRadius);
                ctx.lineTo(inputLeft, inputTop + borderRadius);
                ctx.arc(inputLeft + borderRadius, inputTop + borderRadius, borderRadius, Math.PI, -Math.PI / 2, false);
                ctx.closePath();
                ctx.fill();

                // Right corner drape - thin snow following border radius down
                ctx.beginPath();
                ctx.moveTo(inputRight, inputTop);
                ctx.lineTo(inputRight + 2, inputTop);
                ctx.lineTo(inputRight + 2, inputTop + borderRadius);
                ctx.lineTo(inputRight, inputTop + borderRadius);
                ctx.arc(inputRight - borderRadius, inputTop + borderRadius, borderRadius, 0, -Math.PI / 2, true);
                ctx.closePath();
                ctx.fill();

                // Add sparkles on main snow
                if (showSparkles) {
                    ctx.fillStyle = 'rgba(255, 255, 255, 0.9)';
                    for (let i = 0; i < 12; i++) {
                        const sparkleX = inputLeft + (i * (inputRight - inputLeft)) / 12 + Math.random() * ((inputRight - inputLeft) / 12);
                        const sparkleY = 6 + Math.random() * 6;
                        const sparkleSize = Math.random() * 1.2 + 0.4;
                        ctx.beginPath();
                        ctx.arc(sparkleX, sparkleY, sparkleSize, 0, Math.PI * 2);
                        ctx.fill();
                    }
                }
                return;
            } else {
                // Snow piles up from bottom - bumpy top edge
                const snowBase = height - 6;

                // Layer 1: Shadow layer for depth - stronger in light mode
                const shadowGradient = ctx.createLinearGradient(0, snowBase - 10, 0, height);
                if (isDark) {
                    shadowGradient.addColorStop(0, 'rgba(210, 225, 240, 0.4)');
                    shadowGradient.addColorStop(1, 'rgba(225, 238, 250, 0.5)');
                } else {
                    shadowGradient.addColorStop(0, 'rgba(150, 175, 200, 0.6)');
                    shadowGradient.addColorStop(1, 'rgba(170, 195, 220, 0.7)');
                }

                ctx.fillStyle = shadowGradient;
                ctx.beginPath();
                ctx.moveTo(0, height);
                ctx.lineTo(0, snowBase - 1);
                for (let i = 0; i <= segments; i++) {
                    const x = (i / segments) * width;
                    const bump = bumpDataRef.current![i] * 1.15;
                    const y = snowBase - 1 - bump;
                    if (i === 0) {
                        ctx.lineTo(x, y);
                    } else {
                        const cpX = x - width / segments / 2;
                        ctx.quadraticCurveTo(cpX, y - 1, x, y);
                    }
                }
                ctx.lineTo(width, height);
                ctx.closePath();
                ctx.fill();

                // Layer 2: Main snow layer
                ctx.fillStyle = gradient;
                ctx.beginPath();
                ctx.moveTo(0, height);
                ctx.lineTo(0, snowBase);
                for (let i = 0; i <= segments; i++) {
                    const x = (i / segments) * width;
                    const bump = bumpDataRef.current![i];
                    const y = snowBase - bump;
                    if (i === 0) {
                        ctx.lineTo(x, y);
                    } else {
                        const cpX = x - width / segments / 2;
                        ctx.quadraticCurveTo(cpX, y - 1, x, y);
                    }
                }
                ctx.lineTo(width, height);
                ctx.closePath();
                ctx.fill();
            }

            // Add subtle sparkles (only for hanging and piling variants - piling-rounded handles its own)
            if (showSparkles) {
                ctx.fillStyle = 'rgba(255, 255, 255, 0.9)';
                const sparkleCount = 12;
                for (let i = 0; i < sparkleCount; i++) {
                    const sparkleX = (i * width) / sparkleCount + Math.random() * (width / sparkleCount);
                    const sparkleY = variant === 'hanging' ? Math.random() * 5 + 2 : height - Math.random() * 5 - 2;
                    const sparkleSize = Math.random() * 1.2 + 0.4;
                    ctx.beginPath();
                    ctx.arc(sparkleX, sparkleY, sparkleSize, 0, Math.PI * 2);
                    ctx.fill();
                }
            }
        };

        const resizeCanvas = () => {
            const parent = canvas.parentElement;
            if (parent) {
                canvas.width = parent.offsetWidth;
                canvas.height = parent.offsetHeight;
                bumpDataRef.current = null; // Reset bumps on resize
                draw();
            }
        };

        resizeCanvas();
        window.addEventListener('resize', resizeCanvas);

        // Redraw occasionally for sparkle animation
        const interval = setInterval(draw, 2000);

        return () => {
            window.removeEventListener('resize', resizeCanvas);
            clearInterval(interval);
        };
    }, [isSnowing, variant, borderRadius, heightScale, showSparkles, isDark]);

    if (!isSnowing) return null;

    return (
        <div className={`absolute inset-0 pointer-events-none overflow-visible ${className}`} style={{ zIndex: 50 }}>
            <canvas
                ref={canvasRef}
                className="absolute inset-0 w-full h-full"
                style={{ filter: 'drop-shadow(0 1px 1px rgba(180, 200, 220, 0.25)) drop-shadow(0 2px 3px rgba(200, 215, 230, 0.15))' }}
            />
        </div>
    );
});

export const CHRISTMAS_MARKER = '<--Christmas-->';

// Christmas stocking control widget - replaces the marker in messages
export const ChristmasControl = memo(function ChristmasControl() {
    const { isEffectEnabled, isMusicMuted, toggleEffect, toggleMusicMute } = useChristmas();

    return (
        <div className="inline-flex items-center my-2">
            <div className="relative" style={{ width: '200px', height: '48px' }}>
                {/* Main stocking SVG */}
                <svg
                    width="200"
                    height="48"
                    viewBox="0 0 200 48"
                    className="absolute inset-0 drop-shadow-md"
                    style={{ filter: 'drop-shadow(0 2px 4px rgba(0,0,0,0.15))' }}
                >
                    <defs>
                        {/* Gradients */}
                        <linearGradient id="xmas-red" x1="0%" y1="0%" x2="0%" y2="100%">
                            <stop offset="0%" stopColor="#ef4444" />
                            <stop offset="50%" stopColor="#dc2626" />
                            <stop offset="100%" stopColor="#b91c1c" />
                        </linearGradient>
                        <linearGradient id="xmas-green" x1="0%" y1="0%" x2="0%" y2="100%">
                            <stop offset="0%" stopColor="#22c55e" />
                            <stop offset="50%" stopColor="#16a34a" />
                            <stop offset="100%" stopColor="#15803d" />
                        </linearGradient>
                        <linearGradient id="xmas-cuff" x1="0%" y1="0%" x2="100%" y2="0%">
                            <stop offset="0%" stopColor="#fafafa" />
                            <stop offset="50%" stopColor="#f5f5f5" />
                            <stop offset="100%" stopColor="#e5e5e5" />
                        </linearGradient>
                        {/* Realistic knit stitch pattern - row 1 */}
                        <pattern id="xmas-knit-red" x="0" y="0" width="6" height="8" patternUnits="userSpaceOnUse">
                            {/* Each stitch is a V shape with yarn texture */}
                            {/* Row 1 */}
                            <path d="M0.5 2 Q1.5 0.5 3 2 Q4.5 0.5 5.5 2" stroke="#c41e1e" strokeWidth="1.8" fill="none" strokeLinecap="round" />
                            <path d="M0.5 2 Q1.5 3.5 3 2 Q4.5 3.5 5.5 2" stroke="#f87171" strokeWidth="0.8" fill="none" strokeLinecap="round" />
                            {/* Row 2 - offset */}
                            <path d="M-2.5 6 Q-1.5 4.5 0 6 Q1.5 4.5 2.5 6" stroke="#c41e1e" strokeWidth="1.8" fill="none" strokeLinecap="round" />
                            <path d="M-2.5 6 Q-1.5 7.5 0 6 Q1.5 7.5 2.5 6" stroke="#f87171" strokeWidth="0.8" fill="none" strokeLinecap="round" />
                            <path d="M3.5 6 Q4.5 4.5 6 6 Q7.5 4.5 8.5 6" stroke="#c41e1e" strokeWidth="1.8" fill="none" strokeLinecap="round" />
                            <path d="M3.5 6 Q4.5 7.5 6 6 Q7.5 7.5 8.5 6" stroke="#f87171" strokeWidth="0.8" fill="none" strokeLinecap="round" />
                        </pattern>
                        <pattern id="xmas-knit-green" x="0" y="0" width="6" height="8" patternUnits="userSpaceOnUse">
                            {/* Row 1 */}
                            <path d="M0.5 2 Q1.5 0.5 3 2 Q4.5 0.5 5.5 2" stroke="#0f6f2f" strokeWidth="1.8" fill="none" strokeLinecap="round" />
                            <path d="M0.5 2 Q1.5 3.5 3 2 Q4.5 3.5 5.5 2" stroke="#4ade80" strokeWidth="0.8" fill="none" strokeLinecap="round" />
                            {/* Row 2 - offset */}
                            <path d="M-2.5 6 Q-1.5 4.5 0 6 Q1.5 4.5 2.5 6" stroke="#0f6f2f" strokeWidth="1.8" fill="none" strokeLinecap="round" />
                            <path d="M-2.5 6 Q-1.5 7.5 0 6 Q1.5 7.5 2.5 6" stroke="#4ade80" strokeWidth="0.8" fill="none" strokeLinecap="round" />
                            <path d="M3.5 6 Q4.5 4.5 6 6 Q7.5 4.5 8.5 6" stroke="#0f6f2f" strokeWidth="1.8" fill="none" strokeLinecap="round" />
                            <path d="M3.5 6 Q4.5 7.5 6 6 Q7.5 7.5 8.5 6" stroke="#4ade80" strokeWidth="0.8" fill="none" strokeLinecap="round" />
                        </pattern>
                        {/* Stocking body clip */}
                        <clipPath id="xmas-body-clip">
                            <path d="M28 4 L168 4 Q176 4 180 10 L194 30 Q198 36 194 40 L184 44 Q178 46 172 42 L166 38 Q162 34 156 34 L28 34 Q22 34 22 27 L22 11 Q22 4 28 4 Z" />
                        </clipPath>
                    </defs>

                    {/* Stocking body base */}
                    <path
                        d="M28 4 L168 4 Q176 4 180 10 L194 30 Q198 36 194 40 L184 44 Q178 46 172 42 L166 38 Q162 34 156 34 L28 34 Q22 34 22 27 L22 11 Q22 4 28 4 Z"
                        fill="url(#xmas-red)"
                    />

                    {/* Stripes group with clip */}
                    <g clipPath="url(#xmas-body-clip)">
                        {/* Base colors */}
                        <rect x="22" y="2" width="180" height="46" fill="url(#xmas-red)" />
                        {/* Green stripes */}
                        <rect x="46" y="2" width="18" height="34" fill="url(#xmas-green)" />
                        <rect x="82" y="2" width="18" height="34" fill="url(#xmas-green)" />
                        <rect x="118" y="2" width="18" height="34" fill="url(#xmas-green)" />
                        {/* Toe area - green */}
                        <path d="M156 2 L200 2 L200 48 L156 48 Z" fill="url(#xmas-green)" />

                        {/* Knit texture overlays - red areas */}
                        <rect x="22" y="2" width="24" height="34" fill="url(#xmas-knit-red)" />
                        <rect x="64" y="2" width="18" height="34" fill="url(#xmas-knit-red)" />
                        <rect x="100" y="2" width="18" height="34" fill="url(#xmas-knit-red)" />
                        <rect x="136" y="2" width="20" height="34" fill="url(#xmas-knit-red)" />

                        {/* Knit texture overlays - green areas */}
                        <rect x="46" y="2" width="18" height="34" fill="url(#xmas-knit-green)" />
                        <rect x="82" y="2" width="18" height="34" fill="url(#xmas-knit-green)" />
                        <rect x="118" y="2" width="18" height="34" fill="url(#xmas-knit-green)" />
                        <rect x="156" y="2" width="44" height="46" fill="url(#xmas-knit-green)" />
                    </g>

                    {/* Stocking outline for definition */}
                    <path
                        d="M28 4 L168 4 Q176 4 180 10 L194 30 Q198 36 194 40 L184 44 Q178 46 172 42 L166 38 Q162 34 156 34 L28 34 Q22 34 22 27 L22 11 Q22 4 28 4 Z"
                        fill="none"
                        stroke="rgba(0,0,0,0.1)"
                        strokeWidth="0.5"
                    />

                    {/* White fur cuff - narrower */}
                    <rect x="4" y="4" width="22" height="30" rx="5" ry="5" fill="url(#xmas-cuff)" />
                    <rect x="4" y="4" width="22" height="30" rx="5" ry="5" fill="none" stroke="rgba(0,0,0,0.08)" strokeWidth="0.5" />

                    {/* Cuff fluffy edge */}
                    <ellipse cx="26" cy="10" rx="4" ry="5" fill="#fafafa" />
                    <ellipse cx="27" cy="19" rx="4" ry="5" fill="#f8f8f8" />
                    <ellipse cx="26" cy="28" rx="4" ry="5" fill="#fafafa" />

                    {/* Cuff texture dots */}
                    <circle cx="10" cy="12" r="1.2" fill="rgba(0,0,0,0.04)" />
                    <circle cx="16" cy="10" r="0.8" fill="rgba(0,0,0,0.03)" />
                    <circle cx="12" cy="20" r="1" fill="rgba(0,0,0,0.04)" />
                    <circle cx="18" cy="18" r="0.8" fill="rgba(0,0,0,0.03)" />
                    <circle cx="10" cy="28" r="0.8" fill="rgba(0,0,0,0.04)" />
                    <circle cx="16" cy="26" r="1" fill="rgba(0,0,0,0.03)" />

                    {/* Holly decoration - smaller */}
                    <ellipse cx="13" cy="17" rx="3" ry="2.2" fill="#15803d" transform="rotate(-20 13 17)" />
                    <ellipse cx="16" cy="18.5" rx="3" ry="2.2" fill="#16a34a" transform="rotate(20 16 18.5)" />
                    <circle cx="14.5" cy="20" r="2" fill="#dc2626" />
                    <circle cx="14.5" cy="20" r="1.2" fill="#ef4444" />
                    <ellipse cx="14.5" cy="19.6" rx="0.6" ry="0.4" fill="rgba(255,255,255,0.4)" />
                </svg>

                {/* Content inside stocking - positioned to match stocking shape */}
                <div className="absolute flex items-center" style={{ left: '38px', top: '6px', width: '100px', height: '28px' }}>
                    {/* Text in the main body area */}
                    <span className="text-[11px] text-white italic font-semibold drop-shadow-md leading-tight">
                        Merry
                        <br />
                        Christmas
                    </span>
                </div>

                {/* Controls - positioned in the straight part before toe curves down */}
                <div className="absolute flex items-center gap-1" style={{ left: '120px', top: '8px', height: '20px' }}>
                    <button
                        onClick={toggleEffect}
                        className={`p-0.5 rounded transition-all ${isEffectEnabled ? 'text-white hover:text-white/80' : 'text-white/40 hover:text-white/60'}`}
                        title={isEffectEnabled ? 'Disable snow effect' : 'Enable snow effect'}
                    >
                        <svg className="w-3.5 h-3.5 drop-shadow-md" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5">
                            <path d="M12 2v20M2 12h20M6 6l12 12M18 6L6 18" strokeLinecap="round" />
                        </svg>
                    </button>
                    <button
                        onClick={toggleMusicMute}
                        className={`p-0.5 rounded transition-all ${!isMusicMuted ? 'text-white hover:text-white/80' : 'text-white/40 hover:text-white/60'}`}
                        title={isMusicMuted ? 'Play Christmas music' : 'Mute Christmas music'}
                    >
                        <svg className="w-3.5 h-3.5 drop-shadow-md" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5">
                            {isMusicMuted ? (
                                <>
                                    <path d="M11 5L6 9H2v6h4l5 4V5z" strokeLinecap="round" strokeLinejoin="round" />
                                    <line x1="22" y1="9" x2="16" y2="15" strokeLinecap="round" />
                                    <line x1="16" y1="9" x2="22" y2="15" strokeLinecap="round" />
                                </>
                            ) : (
                                <>
                                    <path d="M11 5L6 9H2v6h4l5 4V5z" strokeLinecap="round" strokeLinejoin="round" />
                                    <path d="M15.54 8.46a5 5 0 0 1 0 7.07" strokeLinecap="round" />
                                </>
                            )}
                        </svg>
                    </button>
                </div>
            </div>
        </div>
    );
});
