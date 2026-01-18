declare module '@strudel/core' {
    export interface Hap {
        whole: { begin: number; end: number };
        part: { begin: number; end: number };
        value: unknown;
    }

    export interface Pattern {
        queryArc: (start: number, end: number) => Hap[];
        withCps: (cps: number) => Pattern;
        scheduler: (
            output: unknown,
            lookahead?: number
        ) => {
            start: () => void;
            stop: () => void;
            now: () => number;
        };
        stack: (other: Pattern) => Pattern;
        cat: (other: Pattern) => Pattern;
        note: () => Pattern;
        s: (synth: string) => Pattern;
        lpf: (freq: number) => Pattern;
        hpf: (freq: number) => Pattern;
        gain: (vol: number) => Pattern;
        decay: (time: number) => Pattern;
        pan: (pos: number) => Pattern;
        speed: (n: number) => Pattern;
        fast: (n: number) => Pattern;
        slow: (n: number) => Pattern;
        rev: () => Pattern;
        sometimes: (fn: (p: Pattern) => Pattern) => Pattern;
    }

    export function reify(thing: unknown): Pattern;
}

declare module '@strudel/webaudio' {
    export function webaudioOutput(config: { audioContext: AudioContext; destination: AudioNode }): unknown;
}

declare module '@strudel/mini' {
    export function mini(input: string): import('@strudel/core').Pattern;
    export function miniAllStrings(): void;
}

declare module '@strudel/transpiler' {
    export function transpiler(code: string): string;
    export function evaluate(code: string): Promise<{ pattern: import('@strudel/core').Pattern }>;
}

declare module '@strudel/tonal' {
    export function scale(name: string): string[];
    export function chord(name: string): string[];
}

declare module '@strudel/web' {
    export function initStrudel(options?: { prebake?: () => Promise<unknown> }): Promise<void>;
    export function evaluate(code: string): Promise<{ pattern: import('@strudel/core').Pattern }>;
    export function hush(): void;
}
