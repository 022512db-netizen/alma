import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { bundledVoice, resolveReferenceVoice, saveReferenceAudio, voiceArgs, voiceKey } from './voice';

const resDir = path.join(__dirname);

describe('CosyVoice reference voice', () => {
    let dir: string;
    beforeEach(() => {
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'mlx-voice-'));
    });
    afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

    it('defaults to the bundled clip with its transcript (zero-shot)', () => {
        const v = resolveReferenceVoice(resDir, undefined);
        expect(v).toEqual(bundledVoice(resDir));
        expect(v.custom).toBe(false);
        expect(v.text).toBeTruthy();
        expect(fs.existsSync(v.audioPath)).toBe(true);
        expect(voiceArgs(v)).toEqual(['--ref-audio', v.audioPath, '--ref-text', v.text]);
    });

    it('custom clip with transcript → zero-shot; without → cross-lingual (no --ref-text)', () => {
        const clip = path.join(dir, 'me.wav');
        fs.writeFileSync(clip, 'RIFF');
        const zeroShot = resolveReferenceVoice(resDir, { refAudioPath: clip, refText: '  今天天气不错。 ' });
        expect(zeroShot).toEqual({ audioPath: clip, text: '今天天气不错。', custom: true });
        expect(voiceArgs(zeroShot)).toEqual(['--ref-audio', clip, '--ref-text', '今天天气不错。']);

        const crossLingual = resolveReferenceVoice(resDir, { refAudioPath: clip, refText: '   ' });
        expect(crossLingual).toEqual({ audioPath: clip, text: null, custom: true });
        expect(voiceArgs(crossLingual)).toEqual(['--ref-audio', clip]);
        expect(voiceKey(crossLingual)).not.toBe(voiceKey(zeroShot));
    });

    it('a custom clip that disappeared falls back to the bundled voice', () => {
        expect(resolveReferenceVoice(resDir, { refAudioPath: path.join(dir, 'gone.wav'), refText: 'x' }).custom).toBe(false);
    });

    it('stores uploads by content hash and keeps only the latest one', () => {
        const a = saveReferenceAudio('Voice A.WAV', Buffer.from('aaaa'), dir);
        expect(path.basename(a)).toMatch(/^custom-[0-9a-f]{12}\.wav$/);
        const b = saveReferenceAudio('b.mp3', Buffer.from('bbbb'), dir);
        expect(fs.existsSync(a)).toBe(false);
        expect(fs.readdirSync(dir)).toEqual([path.basename(b)]);
        expect(saveReferenceAudio('again.mp3', Buffer.from('bbbb'), dir)).toBe(b);
    });

    it('rejects unsupported, empty and oversized files', () => {
        expect(() => saveReferenceAudio('x.exe', Buffer.from('MZ'), dir)).toThrow('unsupported');
        expect(() => saveReferenceAudio('x.m4a', Buffer.from('....'), dir)).toThrow('unsupported');
        expect(() => saveReferenceAudio('x.wav', Buffer.alloc(0), dir)).toThrow('empty');
        expect(() => saveReferenceAudio('x.wav', Buffer.alloc(31 * 1024 * 1024), dir)).toThrow('too large');
        expect(fs.readdirSync(dir)).toEqual([]);
    });
});
