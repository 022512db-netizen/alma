'use client';

import { useEffect, useRef, memo } from 'react';
import { useChristmas } from '@/contexts/ChristmasContext';

const SNOWFLAKE_COUNT = 150;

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
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const snowflakesRef = useRef<Snowflake[]>([]);
    const animationRef = useRef<number | null>(null);
    const timeRef = useRef(0);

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
        if (snowflakesRef.current.length === 0) {
            for (let i = 0; i < SNOWFLAKE_COUNT; i++) {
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

                // Draw realistic snowflake with gradient
                const gradient = ctx.createRadialGradient(flake.x, flake.y, 0, flake.x, flake.y, flake.radius);
                gradient.addColorStop(0, `rgba(255, 255, 255, ${flake.opacity})`);
                gradient.addColorStop(0.5, `rgba(255, 255, 255, ${flake.opacity * 0.8})`);
                gradient.addColorStop(1, `rgba(255, 255, 255, 0)`);

                ctx.beginPath();
                ctx.arc(flake.x, flake.y, flake.radius, 0, Math.PI * 2);
                ctx.fillStyle = gradient;
                ctx.fill();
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
    }, [isSnowing]);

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
}

export const SnowAccumulation = memo(function SnowAccumulation({ variant, className = '', borderRadius = 12 }: SnowAccumulationProps) {
    const { isSnowing } = useChristmas();
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const bumpDataRef = useRef<number[] | null>(null);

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

            // Generate consistent bumps (only once per resize)
            const segments = Math.ceil(width / 15);
            if (!bumpDataRef.current || bumpDataRef.current.length !== segments + 1) {
                bumpDataRef.current = [];
                for (let i = 0; i <= segments; i++) {
                    bumpDataRef.current.push(Math.sin(i * 0.8) * 3 + Math.sin(i * 1.5) * 2 + Math.random() * 2);
                }
            }

            const gradient = ctx.createLinearGradient(0, 0, 0, height);
            gradient.addColorStop(0, 'rgba(255, 255, 255, 0.95)');
            gradient.addColorStop(0.5, 'rgba(248, 250, 252, 0.9)');
            gradient.addColorStop(1, 'rgba(241, 245, 249, 0.85)');

            ctx.fillStyle = gradient;
            ctx.beginPath();

            if (variant === 'hanging') {
                // Snow hangs down from top - bumpy bottom edge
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
            } else if (variant === 'piling-rounded') {
                // Snow piles on top with edges draping down along the outside of the input's border radius
                // Canvas is positioned: extends 4px beyond input on each side, 14px above input top
                const inputLeft = 4; // Left edge of input in canvas coords
                const inputRight = width - 4; // Right edge of input
                const inputTop = 14; // Top edge of input
                const snowThickness = 3; // Thickness of corner drapes

                // Draw main snow body (over the input area)
                ctx.beginPath();
                ctx.moveTo(inputLeft, inputTop);

                // Bumpy top edge across the input width
                for (let i = 0; i <= segments; i++) {
                    const x = inputLeft + (i / segments) * (inputRight - inputLeft);
                    const bump = bumpDataRef.current![i] * 0.6;
                    const y = 4 + bump;
                    if (i === 0) {
                        ctx.lineTo(x, y);
                    } else {
                        const segmentWidth = (inputRight - inputLeft) / segments;
                        const cpX = x - segmentWidth / 2;
                        ctx.quadraticCurveTo(cpX, y - 0.5, x, y);
                    }
                }

                ctx.lineTo(inputRight, inputTop);
                ctx.closePath();
                ctx.fill();

                // Draw left corner drape - follows the curve down from top
                ctx.beginPath();
                ctx.moveTo(inputLeft, inputTop);
                // Go down along the input's left edge, following the border radius curve
                ctx.arc(
                    inputLeft + borderRadius,
                    inputTop + borderRadius,
                    borderRadius, // inner edge follows input exactly
                    -Math.PI / 2, // start at top
                    Math.PI, // end at left side
                    true // counterclockwise (top -> left)
                );
                // Continue down a bit as a drip
                ctx.lineTo(inputLeft, inputTop + borderRadius + 6);
                // Taper outward to a point
                ctx.lineTo(inputLeft - snowThickness * 0.5, inputTop + borderRadius + 10);
                // Go back up on the outer edge
                ctx.lineTo(inputLeft - snowThickness, inputTop + borderRadius);
                // Outer arc going back up
                ctx.arc(
                    inputLeft + borderRadius,
                    inputTop + borderRadius,
                    borderRadius + snowThickness,
                    Math.PI, // start at left
                    -Math.PI / 2, // end at top
                    false // clockwise (left -> top)
                );
                ctx.closePath();
                ctx.fill();

                // Draw right corner drape - follows the curve down from top
                ctx.beginPath();
                ctx.moveTo(inputRight, inputTop);
                // Go down along the input's right edge, following the border radius curve
                ctx.arc(
                    inputRight - borderRadius,
                    inputTop + borderRadius,
                    borderRadius, // inner edge follows input exactly
                    -Math.PI / 2, // start at top
                    0, // end at right side
                    false // clockwise (top -> right)
                );
                // Continue down a bit as a drip
                ctx.lineTo(inputRight, inputTop + borderRadius + 6);
                // Taper outward to a point
                ctx.lineTo(inputRight + snowThickness * 0.5, inputTop + borderRadius + 10);
                // Go back up on the outer edge
                ctx.lineTo(inputRight + snowThickness, inputTop + borderRadius);
                // Outer arc going back up
                ctx.arc(
                    inputRight - borderRadius,
                    inputTop + borderRadius,
                    borderRadius + snowThickness,
                    0, // start at right
                    -Math.PI / 2, // end at top
                    true // counterclockwise (right -> top)
                );
                ctx.closePath();
                ctx.fill();

                // Add sparkles on main snow
                ctx.fillStyle = 'rgba(255, 255, 255, 0.9)';
                for (let i = 0; i < 12; i++) {
                    const sparkleX = inputLeft + (i * (inputRight - inputLeft)) / 12 + Math.random() * ((inputRight - inputLeft) / 12);
                    const sparkleY = 6 + Math.random() * 6;
                    const sparkleSize = Math.random() * 1.2 + 0.4;
                    ctx.beginPath();
                    ctx.arc(sparkleX, sparkleY, sparkleSize, 0, Math.PI * 2);
                    ctx.fill();
                }
                return;
            } else {
                // Snow piles up from bottom - bumpy top edge
                ctx.moveTo(0, height);
                ctx.lineTo(0, height - 6);
                for (let i = 0; i <= segments; i++) {
                    const x = (i / segments) * width;
                    const bump = bumpDataRef.current![i];
                    const y = height - 6 - bump;
                    if (i === 0) {
                        ctx.lineTo(x, y);
                    } else {
                        const cpX = x - width / segments / 2;
                        ctx.quadraticCurveTo(cpX, y - 1, x, y);
                    }
                }
                ctx.lineTo(width, height);
                ctx.closePath();
            }

            ctx.fill();

            // Add subtle sparkles (only for hanging and piling variants - piling-rounded handles its own)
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
    }, [isSnowing, variant, borderRadius]);

    if (!isSnowing) return null;

    return (
        <div className={`absolute inset-0 pointer-events-none overflow-visible ${className}`} style={{ zIndex: 50 }}>
            <canvas ref={canvasRef} className="absolute inset-0 w-full h-full" style={{ filter: 'drop-shadow(0 1px 2px rgba(200, 220, 240, 0.3))' }} />
        </div>
    );
});

export const CHRISTMAS_MARKER = '<--Christmas-->';
