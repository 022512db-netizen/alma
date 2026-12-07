/**
 * The web UI's WebAssembly (desktop-native built for browsers, almapack
 * -web-only), named by its content and kept by browsers for good. Packages
 * ship only its gzipped copy, which is sent as is; a browser that takes no
 * gzip gets it unzipped on the way. The plain copy was another 42 MB in
 * every update, the wasm changing with every release (Discord: tangcuyu).
 * Sent from root, like express.static: a web dir under a dot folder
 * (~/.something/web) is not refused as a dotfile, and a failure falls
 * through to the plain file, when there is one.
 */

import fs from 'fs';
import path from 'path';
import zlib from 'zlib';
import type { NextFunction, Request, Response } from 'express';

const IMMUTABLE = 'public, max-age=31536000, immutable';

export function webWasmHandler(webDir: string) {
    return (req: Request, res: Response, next: NextFunction) => {
        const name = path.basename(req.path);
        const gz = name + '.gz';
        if (!fs.existsSync(path.join(webDir, gz))) return next();
        if (/\bgzip\b/.test(String(req.headers['accept-encoding'] ?? ''))) {
            res.sendFile(
                gz,
                {
                    root: webDir,
                    acceptRanges: false,
                    headers: { 'Content-Type': 'application/wasm', 'Content-Encoding': 'gzip', Vary: 'Accept-Encoding', 'Cache-Control': IMMUTABLE },
                },
                err => {
                    if (err && !res.headersSent) next();
                },
            );
            return;
        }
        if (fs.existsSync(path.join(webDir, name))) return next();
        res.setHeader('Content-Type', 'application/wasm');
        res.setHeader('Vary', 'Accept-Encoding');
        res.setHeader('Cache-Control', IMMUTABLE);
        const src = fs.createReadStream(path.join(webDir, gz));
        const gunzip = zlib.createGunzip();
        const fail = () => {
            src.destroy();
            if (!res.headersSent) res.status(500).end();
            else res.destroy();
        };
        src.on('error', fail);
        gunzip.on('error', fail);
        src.pipe(gunzip).pipe(res);
    };
}
