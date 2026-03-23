/**
 * Alma TUI Themes — Inspired by OpenCode's polished design
 *
 * Key design principles from OpenCode:
 * - Every component has explicit background color (not terminal default)
 * - Status bar uses colored "pill" segments with bgHex
 * - Messages use thick left border color to distinguish roles
 * - Adaptive colors for light/dark backgrounds
 */
import chalk, { type ChalkInstance } from 'chalk';

// ── Helpers ──────────────────────────────────────────────────────

/** Measure visible width of a string (strip ANSI escape codes) */
export function stripAnsi(s: string): string {
  // eslint-disable-next-line no-control-regex
  return s.replace(/\x1b\[[0-9;]*m/g, '');
}

/** Check if a character code occupies two columns (CJK, fullwidth, etc.) */
function isWide(code: number): boolean {
  return (
    // Hangul Jamo
    (code >= 0x1100 && code <= 0x115f) ||
    // CJK Radicals Supplement .. CJK Symbols and Punctuation
    (code >= 0x2e80 && code <= 0x303f) ||
    // Hiragana
    (code >= 0x3040 && code <= 0x309f) ||
    // Katakana
    (code >= 0x30a0 && code <= 0x30ff) ||
    // Hangul Compatibility Jamo
    (code >= 0x3130 && code <= 0x318f) ||
    // Enclosed CJK .. CJK Unified Ideographs
    (code >= 0x3200 && code <= 0x9fff) ||
    // Hangul Syllables
    (code >= 0xac00 && code <= 0xd7af) ||
    // CJK Compatibility Ideographs
    (code >= 0xf900 && code <= 0xfaff) ||
    // CJK Compatibility Forms
    (code >= 0xfe30 && code <= 0xfe6f) ||
    // Fullwidth Forms
    (code >= 0xff01 && code <= 0xff60) ||
    (code >= 0xffe0 && code <= 0xffe6) ||
    // CJK Unified Ideographs Extension B+
    (code >= 0x20000 && code <= 0x2fa1f) ||
    // Emoji — most emoji render as 2 columns in terminals
    (code >= 0x1f000 && code <= 0x1fbff) ||
    // Supplemental Symbols and Pictographs, Symbols Extended-A
    (code >= 0x1fa00 && code <= 0x1faff) ||
    // Regional Indicator Symbols (flags)
    (code >= 0x1f1e0 && code <= 0x1f1ff)
  );
}

export function visibleWidth(s: string): number {
  const plain = stripAnsi(s);
  let w = 0;
  for (const ch of plain) {
    w += isWide(ch.codePointAt(0)!) ? 2 : 1;
  }
  return w;
}

/** Pad a string to exact visible width with spaces, preserving ANSI */
export function padEnd(s: string, width: number): string {
  const diff = width - visibleWidth(s);
  return diff > 0 ? s + ' '.repeat(diff) : s;
}

/** Create a "pill" — colored background label like VS Code status bar segments */
export function pill(text: string, bg: string, fg: string): string {
  return chalk.bgHex(bg).hex(fg)(` ${text} `);
}

/** Fill an entire line with background color to the given width */
export function fillBg(content: string, width: number, bg: string): string {
  const vis = visibleWidth(content);
  const pad = Math.max(0, width - vis);
  return content + chalk.bgHex(bg)(' '.repeat(pad));
}

// ── Theme Interface ──────────────────────────────────────────────

export interface Theme {
  name: string;

  // Background palette (KEY difference from before!)
  bg: string;         // Main background
  bgSecondary: string; // Slightly lighter for panels
  bgDarker: string;    // Darker for status bar / overlays

  // Foreground palette
  text: string;
  subtext: string;
  overlay: string; // muted/dim foreground

  // Accent palette
  lavender: string;
  mauve: string;
  green: string;
  red: string;
  yellow: string;
  teal: string;
  blue: string;
  peach: string;

  // ── Chalk instances ──
  primary: ChalkInstance;
  secondary: ChalkInstance;
  accent: ChalkInstance;
  success: ChalkInstance;
  error: ChalkInstance;
  warning: ChalkInstance;
  info: ChalkInstance;
  dim: ChalkInstance;
  muted: ChalkInstance;
  bold: ChalkInstance;

  // ── Semantic rendering ──
  /** Thick left bar for user messages */
  userBar: (c: string) => string;
  /** Thick left bar for AI messages */
  aiBar: (c: string) => string;
  /** Tool name in muted teal */
  toolName: ChalkInstance;
  /** Border characters in overlay color */
  border: ChalkInstance;
  /** Key hint in subtext */
  keyHint: ChalkInstance;
  /** Code block border */
  codeBorder: ChalkInstance;
  /** Code language tag */
  codeLang: ChalkInstance;
  /** Thinking/reasoning text */
  thinking: ChalkInstance;
  /** Inline code */
  inlineCode: ChalkInstance;
  /** AI label (for header etc) */
  aiLabel: ChalkInstance;

  // ── Background-aware rendering ──
  /** Render a full-width line with main bg */
  bgLine: (content: string, width: number) => string;
  /** Status bar pill */
  pill: (text: string, bg: string, fg: string) => string;
  /** Fill to width with bg */
  fillBg: (content: string, width: number) => string;
}

// ── Theme Colors ─────────────────────────────────────────────────

interface ThemeColors {
  name: string;
  bg: string;
  bgSecondary: string;
  bgDarker: string;
  text: string;
  subtext: string;
  overlay: string;
  lavender: string;
  mauve: string;
  green: string;
  red: string;
  yellow: string;
  teal: string;
  blue: string;
  peach: string;
}

function createTheme(c: ThemeColors): Theme {
  return {
    ...c,

    // Chalk instances
    primary: chalk.hex(c.text),
    secondary: chalk.hex(c.subtext),
    accent: chalk.hex(c.lavender),
    success: chalk.hex(c.green),
    error: chalk.hex(c.red),
    warning: chalk.hex(c.yellow),
    info: chalk.hex(c.teal),
    dim: chalk.hex(c.overlay),
    muted: chalk.hex(c.overlay),
    bold: chalk.bold.hex(c.text),

    // Semantic
    userBar: (ch: string) => chalk.hex(c.teal)(ch),
    aiBar: (ch: string) => chalk.hex(c.mauve)(ch),
    toolName: chalk.hex(c.teal),
    border: chalk.hex(c.overlay),
    keyHint: chalk.hex(c.subtext),
    codeBorder: chalk.hex(c.overlay),
    codeLang: chalk.hex(c.blue),
    thinking: chalk.italic.hex(c.yellow),
    inlineCode: chalk.hex(c.peach),
    aiLabel: chalk.bold.hex(c.mauve),

    // Background-aware rendering
    bgLine: (content: string, width: number) => fillBg(content, width, c.bg),
    pill: (text: string, bg: string, fg: string) => chalk.bgHex(bg).hex(fg)(` ${text} `),
    fillBg: (content: string, width: number) => fillBg(content, width, c.bg),
  };
}

// ── Built-in Themes ──────────────────────────────────────────────

export const themes: Record<string, Theme> = {
  mocha: createTheme({
    name: 'Catppuccin Mocha',
    bg: '#1e1e2e',
    bgSecondary: '#313244',
    bgDarker: '#11111b',
    text: '#cdd6f4',
    subtext: '#a6adc8',
    overlay: '#585b70',
    lavender: '#b4befe',
    mauve: '#cba6f7',
    green: '#a6e3a1',
    red: '#f38ba8',
    yellow: '#f9e2af',
    teal: '#94e2d5',
    blue: '#89b4fa',
    peach: '#fab387',
  }),

  latte: createTheme({
    name: 'Catppuccin Latte',
    bg: '#eff1f5',
    bgSecondary: '#ccd0da',
    bgDarker: '#bcc0cc',
    text: '#4c4f69',
    subtext: '#6c6f85',
    overlay: '#9ca0b0',
    lavender: '#7287fd',
    mauve: '#8839ef',
    green: '#40a02b',
    red: '#d20f39',
    yellow: '#df8e1d',
    teal: '#179299',
    blue: '#1e66f5',
    peach: '#fe640b',
  }),

  tokyonight: createTheme({
    name: 'Tokyo Night',
    bg: '#1a1b26',
    bgSecondary: '#24283b',
    bgDarker: '#16161e',
    text: '#c0caf5',
    subtext: '#a9b1d6',
    overlay: '#565f89',
    lavender: '#bb9af7',
    mauve: '#c0a0f0',
    green: '#9ece6a',
    red: '#f7768e',
    yellow: '#e0af68',
    teal: '#73daca',
    blue: '#7aa2f7',
    peach: '#ff9e64',
  }),

  dracula: createTheme({
    name: 'Dracula',
    bg: '#282a36',
    bgSecondary: '#44475a',
    bgDarker: '#21222c',
    text: '#f8f8f2',
    subtext: '#bfbfbf',
    overlay: '#6272a4',
    lavender: '#bd93f9',
    mauve: '#ff79c6',
    green: '#50fa7b',
    red: '#ff5555',
    yellow: '#f1fa8c',
    teal: '#8be9fd',
    blue: '#6272a4',
    peach: '#ffb86c',
  }),
};

export const themeNames = Object.keys(themes);
export const defaultTheme = themes.mocha;
