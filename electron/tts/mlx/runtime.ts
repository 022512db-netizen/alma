/**
 * Wires the MLX engines into Read Aloud: one worker per engine (started on
 * demand, one running at a time), the router that picks and falls back, and
 * the long-text path that reads sentence by sentence.
 *
 * `electron/tts/sherpa/engine.ts` owns the public speech API and hands its own
 * sherpa synthesis in here as the fallback, so this module never imports it.
 */

import * as fs from 'fs';
import * as path from 'path';
import { databaseService } from '../../database-sqlite';
import { parseStoredSettings } from '../../services/storedSettings';
import { SpeechRouter, type MlxBackend, type RoutedSynth } from '../speech-router';
import { splitSpeechSentences } from '../sherpa/text-clean';
import {
    MLX_ENGINE_IDS,
    MLX_ENGINES,
    engineInstalled,
    engineModelDir,
    mlxHfHome,
    mlxVenvDir,
    preferredEngine,
    qwen3Paths,
    venvPython,
    type MlxEngineId,
    type SpeechEngineId,
} from './engines';
import { MlxWorkerClient, type SynthResult, type WorkerLaunch } from './worker-client';
import { concatClips } from './audio';
import { mlxResourceDir } from './resources';
import { installEngine, installState, proxyEnvFromSettings } from './install';
import type { EventEmitter } from 'events';

/** The engine the user picked (or the default), clamped to what this Mac can run. */
export function configuredEngine(): SpeechEngineId {
    let setting: unknown;
    try {
        setting = parseStoredSettings(databaseService.getSettings()).tts?.engine;
    } catch {
        setting = undefined;
    }
    return preferredEngine(setting);
}

function workerLaunch(id: MlxEngineId): WorkerLaunch {
    const res = mlxResourceDir();
    if (!res) throw new Error('speech worker script is missing from the app bundle');
    const modelDir = engineModelDir(id);
    if (!modelDir) throw new Error(`${id} model is not installed`);
    const python = id === 'qwen3' ? qwen3Paths().python : venvPython(mlxVenvDir());
    const args = [path.join(res, 'mlx_tts_worker.py'), '--engine', id, '--model-dir', modelDir];
    if (id !== 'qwen3') {
        const wav = path.join(res, 'voices', 'zh-female.wav');
        const text = fs.readFileSync(path.join(res, 'voices', 'zh-female.txt'), 'utf-8').trim();
        args.push('--ref-audio', wav, '--ref-text', text);
    }
    return {
        command: python,
        args,
        env: {
            ...process.env,
            HF_HOME: mlxHfHome(),
            // Everything is downloaded at install time; never reach the network mid-sentence.
            HF_HUB_OFFLINE: '1',
            PYTHONUNBUFFERED: '1',
            PYTHONNOUSERSITE: '1',
        },
    };
}

export interface SpeechRuntime {
    router: SpeechRouter;
    /** The MLX engine that would read right now, or null (sherpa). */
    activeEngine(): MlxEngineId | null;
    /** Synthesize cleaned text, sentence by sentence through the router. */
    synthesize(clean: string): Promise<RoutedSynth>;
    prewarm(): void;
    /**
     * The chosen engine isn't on disk yet: fetch it in the background (the
     * standard voice reads meanwhile). A failed attempt waits an hour.
     */
    autoInstall(): void;
    /** Stop a worker (after its engine is removed or reinstalled). */
    stop(id: MlxEngineId): void;
    running(id: MlxEngineId): boolean;
}

/** Settings → Network proxy as env for installs. */
export function installEnv(): NodeJS.ProcessEnv {
    try {
        return proxyEnvFromSettings(parseStoredSettings(databaseService.getSettings()).network?.proxy);
    } catch {
        return proxyEnvFromSettings(undefined);
    }
}

export function createSpeechRuntime(sherpa: (clean: string) => Promise<SynthResult>, events: EventEmitter): SpeechRuntime {
    const workers = new Map<MlxEngineId, MlxWorkerClient>();
    const worker = (id: MlxEngineId) => {
        let w = workers.get(id);
        if (!w) {
            w = new MlxWorkerClient({ launch: () => workerLaunch(id) });
            workers.set(id, w);
        }
        return w;
    };

    const backends = Object.fromEntries(
        MLX_ENGINE_IDS.map(id => {
            const b: MlxBackend = {
                installed: () => engineInstalled(id),
                running: () => workers.get(id)?.running === true,
                start: () => worker(id).start(),
                synth: text => worker(id).synth(text),
            };
            return [id, b];
        })
    ) as Record<MlxEngineId, MlxBackend>;

    // Only the chosen engine keeps a model in memory.
    let lastPreferred: SpeechEngineId | null = null;
    const preferred = () => {
        const id = configuredEngine();
        if (id !== lastPreferred) {
            for (const [wid, w] of workers) if (wid !== id) w.stop();
            lastPreferred = id;
        }
        return id;
    };

    const router = new SpeechRouter({
        preferred,
        backends,
        sherpa,
        onFallback: (engine, reason) => console.warn(`[tts] ${engine} unavailable, reading with the standard voice: ${reason}`),
    });

    let autoFailedAt = 0;
    const autoInstall = () => {
        const id = configuredEngine();
        if (id === 'sherpa' || !MLX_ENGINES[id].installable) return;
        if (engineInstalled(id) || installState(id)) return;
        if (Date.now() - autoFailedAt < 60 * 60_000) return;
        console.log(`[tts] installing ${id} for Read Aloud in the background`);
        installEngine(id, installEnv(), events).catch(err => {
            autoFailedAt = Date.now();
            console.warn(`[tts] ${id} install failed:`, err instanceof Error ? err.message : err);
        });
    };
    events.on('engine-ready', ({ engine }: { engine: MlxEngineId }) => router.reset(engine));

    return {
        router,
        autoInstall,
        activeEngine: () => router.activeMlxEngine(),
        prewarm: () => router.prewarm(),
        stop: id => {
            workers.get(id)?.stop();
            router.reset(id);
        },
        running: id => workers.get(id)?.running === true,
        async synthesize(clean) {
            // The models read best a sentence at a time (and CosyVoice caps its input length).
            const parts = splitSpeechSentences(clean);
            if (parts.length <= 1) return router.synth(parts[0] ?? clean);
            const clips: RoutedSynth[] = [];
            for (const part of parts) clips.push(await router.synth(part));
            return { ...concatClips(clips), engine: clips[0].engine };
        },
    };
}
