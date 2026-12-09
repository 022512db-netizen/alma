/**
 * WAV handling for cloud speech: providers answer with a WAV whose header
 * may carry streaming placeholders (a 0 or 0xFFFFFFFF data size), or with
 * raw 16-bit PCM. Everything leaves here as a plain 44-byte-header WAV the
 * desktop decoder, AVAudioPlayer, MediaPlayer and ffmpeg all read.
 */

export interface PcmAudio {
    audioFormat: number; // 1 = PCM, 3 = IEEE float
    channels: number;
    sampleRate: number;
    bitsPerSample: number;
    data: Buffer;
}

/** A WAV file's format and sample data; throws when it is not a RIFF/WAVE. */
export function parseWav(buf: Buffer): PcmAudio {
    if (buf.length < 12 || buf.toString('ascii', 0, 4) !== 'RIFF' || buf.toString('ascii', 8, 12) !== 'WAVE') {
        throw new Error('not a WAV file');
    }
    let fmt: Omit<PcmAudio, 'data'> | null = null;
    let off = 12;
    while (off + 8 <= buf.length) {
        const id = buf.toString('ascii', off, off + 4);
        let size = buf.readUInt32LE(off + 4);
        const start = off + 8;
        if (id === 'data') {
            // A streamed header leaves the size at 0 or 0xFFFFFFFF: the data
            // is the rest of the file.
            if (size === 0 || size === 0xffffffff || start + size > buf.length) size = buf.length - start;
            if (!fmt) throw new Error('WAV data before fmt');
            const frame = (fmt.channels * fmt.bitsPerSample) / 8 || 1;
            size -= size % frame;
            return { ...fmt, data: buf.subarray(start, start + size) };
        }
        if (id === 'fmt ' && start + 16 <= buf.length) {
            fmt = {
                audioFormat: buf.readUInt16LE(start),
                channels: buf.readUInt16LE(start + 2),
                sampleRate: buf.readUInt32LE(start + 4),
                bitsPerSample: buf.readUInt16LE(start + 14),
            };
        }
        off = start + size + (size % 2);
    }
    throw new Error('WAV has no data chunk');
}

/** A canonical WAV around sample data. */
export function encodeWav(a: PcmAudio): Buffer {
    const blockAlign = (a.channels * a.bitsPerSample) / 8;
    const out = Buffer.alloc(44 + a.data.length);
    out.write('RIFF', 0, 'ascii');
    out.writeUInt32LE(36 + a.data.length, 4);
    out.write('WAVE', 8, 'ascii');
    out.write('fmt ', 12, 'ascii');
    out.writeUInt32LE(16, 16);
    out.writeUInt16LE(a.audioFormat, 20);
    out.writeUInt16LE(a.channels, 22);
    out.writeUInt32LE(a.sampleRate, 24);
    out.writeUInt32LE(a.sampleRate * blockAlign, 28);
    out.writeUInt16LE(blockAlign, 32);
    out.writeUInt16LE(a.bitsPerSample, 34);
    out.write('data', 36, 'ascii');
    out.writeUInt32LE(a.data.length, 40);
    a.data.copy(out, 44);
    return out;
}

/** 16-bit little-endian PCM as a WAV. */
export function pcm16ToWav(pcm: Buffer, sampleRate: number, channels = 1): Buffer {
    const even = pcm.length % 2 === 0 ? pcm : pcm.subarray(0, pcm.length - 1);
    return encodeWav({ audioFormat: 1, channels, sampleRate, bitsPerSample: 16, data: even });
}

/** A provider's WAV with its header made exact. */
export function normalizeWav(buf: Buffer): Buffer {
    return encodeWav(parseWav(buf));
}

/** WAVs of one format, one after another, as one WAV. */
export function concatWavs(wavs: Buffer[]): Buffer {
    if (wavs.length === 1) return normalizeWav(wavs[0]);
    const parts = wavs.map(parseWav);
    const first = parts[0];
    for (const p of parts) {
        if (p.sampleRate !== first.sampleRate || p.channels !== first.channels || p.bitsPerSample !== first.bitsPerSample || p.audioFormat !== first.audioFormat) {
            throw new Error('WAV parts differ in format');
        }
    }
    return encodeWav({ ...first, data: Buffer.concat(parts.map(p => p.data)) });
}

/** 16-bit PCM of any rate and channel count as mono at rate `to` (channels averaged, linear interpolation). */
export function pcm16Mono(pcm: Buffer, rate: number, channels: number, to: number): Buffer {
    const frames = Math.floor(pcm.length / (2 * channels));
    const mono = new Float64Array(frames);
    for (let f = 0; f < frames; f++) {
        let sum = 0;
        for (let c = 0; c < channels; c++) sum += pcm.readInt16LE((f * channels + c) * 2);
        mono[f] = sum / channels;
    }
    if (rate === to) {
        const out = Buffer.alloc(frames * 2);
        for (let f = 0; f < frames; f++) out.writeInt16LE(Math.round(mono[f]), f * 2);
        return out;
    }
    const n = Math.floor((frames * to) / rate);
    const out = Buffer.alloc(n * 2);
    for (let k = 0; k < n; k++) {
        const pos = (k * rate) / to;
        const a = Math.floor(pos);
        const b = Math.min(a + 1, frames - 1);
        const v = mono[a] + (mono[b] - mono[a]) * (pos - a);
        out.writeInt16LE(Math.max(-32768, Math.min(32767, Math.round(v))), k * 2);
    }
    return out;
}
