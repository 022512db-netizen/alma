/**
 * Pulse — Elegant, living activity indicators
 *
 * Two styles:
 *   "breathe" — A soft pulsing dot that gently fades in and out,
 *               like a heartbeat. Used for message streaming.
 *   "orbit"   — A graceful arc that sweeps around a point,
 *               with colour shifting. Used for tool execution.
 *
 * Both animate via a single interval, rendering at ~12 fps
 * for smooth motion without burning CPU.
 */
import React, { useState, useEffect, useRef } from 'react';
import { Text } from 'ink';

interface PulseProps {
  /** Hex colour (or array of hex colours to cycle through) */
  color?: string | string[];
  /** Animation style */
  style?: 'breathe' | 'orbit';
  /** Label to show beside the indicator */
  label?: string;
}

// ── Animation frames ──────────────────────────────────────────

// Breathe: a dot that expands and contracts, like inhaling/exhaling
// Uses varying-weight Unicode dots for a size-shift illusion
const BREATHE_FRAMES = [
  { char: '·', opacity: 0.3 },
  { char: '·', opacity: 0.5 },
  { char: '•', opacity: 0.7 },
  { char: '•', opacity: 0.85 },
  { char: '●', opacity: 1.0 },
  { char: '●', opacity: 1.0 },
  { char: '●', opacity: 0.85 },
  { char: '•', opacity: 0.7 },
  { char: '•', opacity: 0.5 },
  { char: '·', opacity: 0.3 },
  { char: '·', opacity: 0.2 },
  { char: '·', opacity: 0.2 },
];

// Orbit: a graceful arc sweeping around — feels weightless and fluid
const ORBIT_FRAMES = [
  '◜',
  '◠',
  '◝',
  '◞',
  '◡',
  '◟',
];

// ── Colour interpolation ────────────────────────────────────────

function hexToRgb(hex: string): [number, number, number] {
  const h = hex.replace('#', '');
  return [
    parseInt(h.slice(0, 2), 16),
    parseInt(h.slice(2, 4), 16),
    parseInt(h.slice(4, 6), 16),
  ];
}

function rgbToAnsi(r: number, g: number, b: number): string {
  return `\x1b[38;2;${r};${g};${b}m`;
}

function lerpColor(a: string, b: string, t: number): string {
  const [ar, ag, ab] = hexToRgb(a);
  const [br, bg, bb] = hexToRgb(b);
  const r = Math.round(ar + (br - ar) * t);
  const g = Math.round(ag + (bg - ag) * t);
  const bl = Math.round(ab + (bb - ab) * t);
  return rgbToAnsi(r, g, bl);
}

function applyOpacity(hex: string, opacity: number, bgHex = '#1e1e2e'): string {
  const [fr, fg, fb] = hexToRgb(hex);
  const [br, bg, bb] = hexToRgb(bgHex);
  const r = Math.round(br + (fr - br) * opacity);
  const g = Math.round(bg + (fg - bg) * opacity);
  const b = Math.round(bb + (fb - bb) * opacity);
  return rgbToAnsi(r, g, b);
}

const RESET = '\x1b[0m';

// ── Component ───────────────────────────────────────────────────

export const Pulse: React.FC<PulseProps> = ({
  color = '#cba6f7',
  style = 'breathe',
  label,
}) => {
  const [frame, setFrame] = useState(0);
  const timerRef = useRef<ReturnType<typeof setInterval>>();

  const colors = Array.isArray(color) ? color : [color];
  const fps = style === 'breathe' ? 8 : 10;

  useEffect(() => {
    timerRef.current = setInterval(() => {
      setFrame((f) => f + 1);
    }, 1000 / fps);
    return () => {
      if (timerRef.current) clearInterval(timerRef.current);
    };
  }, [fps]);

  if (style === 'breathe') {
    const totalFrames = BREATHE_FRAMES.length;
    const idx = frame % totalFrames;
    const { char, opacity } = BREATHE_FRAMES[idx];

    // Colour cycling: slowly drift between provided colours
    const colorCycleSpeed = 0.02;
    const t = (Math.sin(frame * colorCycleSpeed * Math.PI * 2) + 1) / 2;
    const baseColor = colors.length > 1
      ? (() => {
          const segment = t * (colors.length - 1);
          const i = Math.floor(segment);
          const frac = segment - i;
          const c1 = colors[Math.min(i, colors.length - 1)];
          const c2 = colors[Math.min(i + 1, colors.length - 1)];
          // Return hex for opacity blending
          const [r1, g1, b1] = hexToRgb(c1);
          const [r2, g2, b2] = hexToRgb(c2);
          const r = Math.round(r1 + (r2 - r1) * frac);
          const g = Math.round(g1 + (g2 - g1) * frac);
          const b = Math.round(b1 + (b2 - b1) * frac);
          return `#${r.toString(16).padStart(2, '0')}${g.toString(16).padStart(2, '0')}${b.toString(16).padStart(2, '0')}`;
        })()
      : colors[0];

    const ansiColor = applyOpacity(baseColor, opacity);
    const rendered = `${ansiColor}${char}${RESET}`;

    return <Text>{label ? `${rendered} ${label}` : rendered}</Text>;
  }

  // Orbit style
  const totalFrames = ORBIT_FRAMES.length;
  const idx = frame % totalFrames;
  const char = ORBIT_FRAMES[idx];

  // Smooth colour transition across orbit
  const t = idx / totalFrames;
  const colorIdx = t * (colors.length - 1);
  const ci = Math.floor(colorIdx);
  const cf = colorIdx - ci;
  const c1 = colors[Math.min(ci, colors.length - 1)];
  const c2 = colors[Math.min(ci + 1, colors.length - 1)];
  const ansiColor = colors.length > 1 ? lerpColor(c1, c2, cf) : lerpColor(colors[0], colors[0], 0);
  const rendered = `${ansiColor}${char}${RESET}`;

  return <Text>{label ? `${rendered} ${label}` : rendered}</Text>;
};
