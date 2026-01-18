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
    const smoothedDataRef = useRef<Float32Array>(new Float32Array(64));
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        // Set canvas size to match container with high DPI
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

        const rect = canvas.getBoundingClientRect();
        const width = rect.width;
        const height = rect.height;

        // Colors
        const primaryColor = isDark ? '#98c379' : '#50a14f';
        const primaryColorDim = isDark ? 'rgba(152, 195, 121, 0.15)' : 'rgba(80, 161, 79, 0.15)';

        if (!isPlaying) {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }
            // Draw elegant idle state - subtle baseline bars
            ctx.clearRect(0, 0, width, height);
            const barCount = 64;
            const barWidth = width / barCount - 2;
            ctx.fillStyle = primaryColorDim;
            for (let i = 0; i < barCount; i++) {
                const x = i * (barWidth + 2) + 1;
                ctx.beginPath();
                ctx.roundRect(x, height - 3, barWidth, 3, barWidth / 2);
                ctx.fill();
            }
            // Reset smoothed data
            smoothedDataRef.current.fill(0);
            return;
        }

        const draw = () => {
            if (!isPlaying) return;

            ctx.clearRect(0, 0, width, height);

            const barCount = 64;
            const barWidth = width / barCount - 2;
            const barGap = 2;
            const minDb = -70;
            const maxDb = -20;

            for (let i = 0; i < barCount; i++) {
                // Logarithmic frequency scaling for more musical response
                const dataIndex = Math.floor(Math.pow(i / barCount, 1.5) * Math.min(audioData.length, 256));
                const dbValue = audioData[dataIndex] ?? -100;

                // Normalize to 0-1
                const rawNormalized = Math.max(0, Math.min(1, (dbValue - minDb) / (maxDb - minDb)));

                // Smooth transition for elegant animation
                const smoothing = 0.3;
                smoothedDataRef.current[i] += (rawNormalized - smoothedDataRef.current[i]) * smoothing;
                const normalized = smoothedDataRef.current[i];

                // Bar dimensions
                const minBarHeight = 3;
                const maxBarHeight = height - 12;
                const barHeight = minBarHeight + normalized * maxBarHeight;

                const x = i * (barWidth + barGap) + 1;
                const y = height - barHeight - 4;

                // Draw crisp bar - solid color with opacity
                ctx.fillStyle = primaryColor;
                ctx.globalAlpha = 0.5 + normalized * 0.5;
                ctx.beginPath();
                ctx.roundRect(x, y, barWidth, barHeight, [2, 2, 0, 0]);
                ctx.fill();
                ctx.globalAlpha = 1;
            }

            // Draw progress indicator
            const cycleProgress = cycleTime % 1;
            const progressX = cycleProgress * width;

            // Progress line
            ctx.strokeStyle = primaryColor;
            ctx.globalAlpha = 0.6;
            ctx.lineWidth = 1;
            ctx.beginPath();
            ctx.moveTo(progressX, 4);
            ctx.lineTo(progressX, height - 4);
            ctx.stroke();
            ctx.globalAlpha = 1;

            // Progress dot at bottom
            ctx.fillStyle = primaryColor;
            ctx.beginPath();
            ctx.arc(progressX, height - 4, 3, 0, Math.PI * 2);
            ctx.fill();

            animationFrameRef.current = requestAnimationFrame(draw);
        };

        draw();

        return () => {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }
        };
    }, [isPlaying, audioData, cycleTime, isDark]);

    return (
        <div className="w-full h-full p-3">
            <canvas ref={canvasRef} className="w-full h-full rounded-lg" />
        </div>
    );
});

export default LiveCodingVisualization;
