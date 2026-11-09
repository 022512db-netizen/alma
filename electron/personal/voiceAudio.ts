/**
 * Audio for voice capsules (electron/personal/voiceNote.ts): the bytes every client can
 * play, plus their duration and waveform.
 *
 * Every client plays AAC in .m4a (iOS cannot play Ogg at all), so anything
 * else is converted when a converter is at hand: `afconvert` ships with
 * macOS, `ffmpeg` elsewhere if installed. Without one, WAV and MP3 are kept
 * as they are (all clients play them) and so is anything else, unanalysed.
 */

import { execFile } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { promisify } from 'util';
import { voiceMediaType, wavInfo, type PcmInfo } from './voiceNote';

const run = promisify(execFile);
const TIMEOUT_MS = 60_000;

export interface PreparedVoice extends PcmInfo {
    bytes: Buffer;
    /** File extension with its dot: `.m4a`, `.wav`, `.mp3`… */
    ext: string;
    mediaType: string;
}

type Converter = (input: string, output: string, kind: 'wav' | 'm4a') => Promise<void>;

async function afconvert(input: string, output: string, kind: 'wav' | 'm4a'): Promise<void> {
    const args = kind === 'wav' ? ['-f', 'WAVE', '-d', 'LEI16@16000', '-c', '1'] : ['-f', 'm4af', '-d', 'aac', '-b', '48000', '-c', '1'];
    await run('/usr/bin/afconvert', [...args, input, output], { timeout: TIMEOUT_MS, windowsHide: true });
}

async function ffmpeg(input: string, output: string, kind: 'wav' | 'm4a'): Promise<void> {
    const args = kind === 'wav' ? ['-ac', '1', '-ar', '16000', '-c:a', 'pcm_s16le'] : ['-ac', '1', '-c:a', 'aac', '-b:a', '48k', '-movflags', '+faststart'];
    await run('ffmpeg', ['-y', '-loglevel', 'error', '-i', input, ...args, output], { timeout: TIMEOUT_MS, windowsHide: true });
}

function converters(): Converter[] {
    const list: Converter[] = [];
    if (process.platform === 'darwin' && fs.existsSync('/usr/bin/afconvert')) list.push(afconvert);
    list.push(ffmpeg);
    return list;
}

/** The first converter that turns `input` into a non-empty `kind` file; its bytes, or null. */
async function convert(input: string, dir: string, kind: 'wav' | 'm4a'): Promise<Buffer | null> {
    for (const [i, c] of converters().entries()) {
        const output = path.join(dir, `out-${kind}-${i}.${kind}`);
        try {
            await c(input, output, kind);
            const bytes = await fs.promises.readFile(output);
            if (bytes.length > 0) return bytes;
        } catch {
            // next converter
        }
    }
    return null;
}

/** `bytes` (named `fileName`, for its type) as a playable voice note. Never throws for bad audio: it degrades. */
export async function prepareVoiceAudio(bytes: Buffer, fileName: string): Promise<PreparedVoice> {
    const mediaType = voiceMediaType(fileName);
    const ext = path.extname(fileName).toLowerCase() || '.bin';
    const isWav = mediaType === 'audio/wav';
    const dir = await fs.promises.mkdtemp(path.join(os.tmpdir(), 'alma-voice-'));
    try {
        const input = path.join(dir, `in${ext}`);
        await fs.promises.writeFile(input, bytes);
        const info = (isWav ? wavInfo(bytes) : null) ?? wavInfo((await convert(input, dir, 'wav')) ?? Buffer.alloc(0)) ?? { durationMs: 0, waveform: [] };
        if (mediaType === 'audio/mp4' || mediaType === 'audio/mpeg') return { bytes, ext: mediaType === 'audio/mp4' ? '.m4a' : '.mp3', mediaType, ...info };
        const m4a = await convert(input, dir, 'm4a');
        if (m4a) return { bytes: m4a, ext: '.m4a', mediaType: 'audio/mp4', ...info };
        return { bytes, ext, mediaType: isWav ? 'audio/wav' : mediaType, ...info };
    } finally {
        await fs.promises.rm(dir, { recursive: true, force: true }).catch(() => {});
    }
}
