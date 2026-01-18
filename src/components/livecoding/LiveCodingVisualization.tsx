import { useEffect, useRef, memo } from 'react';
import { useTheme } from '@/hooks';

export interface LiveCodingVisualizationProps {
    audioData: Float32Array;
    isPlaying: boolean;
    cycleTime: number;
}

export const LiveCodingVisualization = memo(function LiveCodingVisualization({ audioData, isPlaying, cycleTime }: LiveCodingVisualizationProps) {
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const animationFrameRef = useRef<number | null>(null);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        // Set canvas size to match container
        const resizeCanvas = () => {
            const rect = canvas.getBoundingClientRect();
            const dpr = window.devicePixelRatio || 1;
            canvas.width = rect.width * dpr;
            canvas.height = rect.height * dpr;
            ctx.scale(dpr, dpr);
        };
        resizeCanvas();

        const resizeObserver = new ResizeObserver(resizeCanvas);
        resizeObserver.observe(canvas);

        return () => {
            resizeObserver.disconnect();
        };
    }, []);

    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        const draw = () => {
            const rect = canvas.getBoundingClientRect();
            const width = rect.width;
            const height = rect.height;

            // Clear canvas
            ctx.clearRect(0, 0, width, height);

            if (!isPlaying) {
                // Draw idle state - subtle line
                ctx.beginPath();
                ctx.moveTo(0, height / 2);
                ctx.lineTo(width, height / 2);
                ctx.strokeStyle = isDark ? 'rgba(255, 255, 255, 0.1)' : 'rgba(0, 0, 0, 0.1)';
                ctx.lineWidth = 1;
                ctx.stroke();
                return;
            }

            // Draw spectrum bars
            // Audio data is Float32Array with dB values (typically -100 to 0)
            const barCount = 64;
            const barWidth = width / barCount - 1;
            const barGap = 1;
            const minDb = -80; // minimum visible dB level
            const maxDb = -10; // maximum dB level

            // Colors
            const accentColor = isDark ? '#98c379' : '#50a14f';
            const accentColorDim = isDark ? 'rgba(152, 195, 121, 0.3)' : 'rgba(80, 161, 79, 0.3)';

            for (let i = 0; i < barCount; i++) {
                const dataIndex = Math.floor((i / barCount) * audioData.length);
                const dbValue = audioData[dataIndex] ?? -100;

                // Normalize dB to 0-1 range
                const normalizedValue = Math.max(0, Math.min(1, (dbValue - minDb) / (maxDb - minDb)));
                const barHeight = Math.max(2, normalizedValue * height * 0.9);

                const x = i * (barWidth + barGap);
                const y = height - barHeight;

                // Create gradient for bar
                const gradient = ctx.createLinearGradient(x, height, x, y);
                gradient.addColorStop(0, accentColorDim);
                gradient.addColorStop(1, accentColor);

                ctx.fillStyle = gradient;

                // Draw rounded bar
                const radius = Math.min(barWidth / 2, 2);
                ctx.beginPath();
                ctx.roundRect(x, y, barWidth, barHeight, [radius, radius, 0, 0]);
                ctx.fill();
            }

            // Draw progress indicator (cycle time)
            const cycleProgress = cycleTime % 1;
            const progressX = cycleProgress * width;

            ctx.beginPath();
            ctx.moveTo(progressX, 0);
            ctx.lineTo(progressX, height);
            ctx.strokeStyle = accentColor;
            ctx.lineWidth = 1;
            ctx.stroke();

            // Draw progress dot
            ctx.beginPath();
            ctx.arc(progressX, height - 4, 3, 0, Math.PI * 2);
            ctx.fillStyle = accentColor;
            ctx.fill();

            animationFrameRef.current = requestAnimationFrame(draw);
        };

        if (isPlaying) {
            draw();
        } else {
            // Draw idle state once
            const rect = canvas.getBoundingClientRect();
            ctx.clearRect(0, 0, rect.width, rect.height);
            ctx.beginPath();
            ctx.moveTo(0, rect.height / 2);
            ctx.lineTo(rect.width, rect.height / 2);
            ctx.strokeStyle = isDark ? 'rgba(255, 255, 255, 0.1)' : 'rgba(0, 0, 0, 0.1)';
            ctx.lineWidth = 1;
            ctx.stroke();
        }

        return () => {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }
        };
    }, [isPlaying, audioData, cycleTime, isDark]);

    return (
        <div className="w-full h-full p-2">
            <canvas ref={canvasRef} className="w-full h-full" style={{ imageRendering: 'pixelated' }} />
        </div>
    );
});

export default LiveCodingVisualization;
