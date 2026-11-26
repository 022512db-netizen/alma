import * as fs from 'fs';
import * as path from 'path';
import { app } from '../../headless/electron-shim';

/** Folder holding mlx_tts_worker.py, requirements and voices (bundled as resources/tts/mlx). */
export function mlxResourceDir(): string | null {
    const candidates = [
        process.resourcesPath ? path.join(process.resourcesPath, 'tts', 'mlx') : '',
        path.join(app.getAppPath(), 'electron', 'tts', 'mlx'),
        path.join(app.getAppPath(), '..', 'electron', 'tts', 'mlx'),
    ].filter(Boolean);
    return candidates.find(p => fs.existsSync(path.join(p, 'mlx_tts_worker.py'))) ?? null;
}
