/**
 * electron-builder `afterPack` hook: drop payload the app can never load.
 *
 * The packaged app is ~1.65 GB, and every byte of it is copied into app.asar,
 * hashed for the .blockmap, signed, uploaded to Apple for notarization and
 * shipped to users. A large slice of that is prebuilt binaries for OTHER
 * platforms: `onnxruntime-node` alone carries ~180 MB of linux/win32/x64
 * natives that a darwin-arm64 build never requires, and `better-sqlite3`
 * ships the sqlite amalgamation sources it only needs at build time.
 *
 * v0.4.232 wall clock was 56 min; packaging was 11.7 min on the arm64 runner
 * and 20.6 min on the x64 one, largely because of this tree.
 *
 * Everything pruned here is addressed by path at runtime
 * (`onnxruntime-node/bin/napi-v3/<platform>/<arch>/…`), so removing the
 * other platforms' directories cannot break a running app.
 */

const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');

// builder-util's Arch enum
const ARCH_NAME = { 0: 'ia32', 1: 'x64', 2: 'armv7l', 3: 'arm64', 4: 'universal' };

function dirSize(dir) {
    let total = 0;
    let entries;
    try {
        entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
        return 0;
    }
    for (const entry of entries) {
        const full = path.join(dir, entry.name);
        try {
            if (entry.isDirectory()) total += dirSize(full);
            else if (entry.isFile()) total += fs.statSync(full).size;
        } catch {
            /* raced or unreadable: it is going away anyway */
        }
    }
    return total;
}

function remove(root, target) {
    const resolved = path.resolve(target);
    const rootResolved = path.resolve(root) + path.sep;
    if (!resolved.startsWith(rootResolved)) {
        throw new Error(`after-pack: refusing to delete outside node_modules: ${resolved}`);
    }
    const stat = fs.statSync(resolved, { throwIfNoEntry: false });
    const freed = stat?.isFile() ? stat.size : dirSize(resolved);
    fs.rmSync(resolved, { recursive: true, force: true });
    return freed;
}

function listDir(dir) {
    try {
        return fs.readdirSync(dir, { withFileTypes: true }).filter(entry => entry.isDirectory()).map(entry => entry.name);
    } catch {
        return [];
    }
}

// A package named for one platform and CPU: `@esbuild/darwin-x64`,
// `sqlite-vec-linux-arm64`, `@img/sharp-libvips-darwin-arm64`,
// `@rollup/rollup-linux-x64-gnu`.
const PLATFORM_PACKAGE = /(?:^|-)(darwin|linux|win32)-(x64|arm64|ia32|armv7l)(?:-|$)/;

/** Package dirs under any node_modules in `root` built for another platform or CPU. */
function findForeignPackages(root, platform, arch) {
    const found = [];
    const foreign = name => {
        const m = PLATFORM_PACKAGE.exec(name);
        if (!m) return false;
        if (m[1] !== platform) return true;
        return arch !== 'universal' && m[2] !== arch;
    };
    const walkModules = modulesDir => {
        for (const name of listDir(modulesDir)) {
            if (name.startsWith('.')) continue;
            const pkgDirs = name.startsWith('@')
                ? listDir(path.join(modulesDir, name)).map(sub => [`${name}/${sub}`, path.join(modulesDir, name, sub)])
                : [[name, path.join(modulesDir, name)]];
            for (const [pkgName, pkgDir] of pkgDirs) {
                const base = pkgName.includes('/') ? pkgName.split('/')[1] : pkgName;
                if (foreign(base)) found.push(pkgDir);
                else walkModules(path.join(pkgDir, 'node_modules'));
            }
        }
    };
    walkModules(root);
    return found;
}

const LIPO_ARCH = { x64: 'x86_64', arm64: 'arm64' };

function nodeFiles(dir, out = []) {
    let entries;
    try {
        entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
        return out;
    }
    for (const entry of entries) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) nodeFiles(full, out);
        else if (entry.isFile() && entry.name.endsWith('.node')) out.push(full);
    }
    return out;
}

/**
 * Within one package, the native addons that are only for another CPU while
 * the package also has one for `want`: `prebuilds/darwin-arm64/` beside
 * `prebuilds/darwin-x64/`, jazz-midi's `macosa64/` beside `macos64/`, or the
 * `bin/darwin-arm64-<abi>/` a host-CPU install leaves behind a cross rebuild.
 * The loader picks by CPU, so these are never opened. A package whose only
 * addon is for the wrong CPU is kept, for the build's arch check to catch.
 */
function strayAddons(files, archsOf, want) {
    const archs = new Map(files.map(f => [f, archsOf(f)]));
    if (![...archs.values()].some(a => a.includes(want))) return [];
    return files.filter(f => {
        const a = archs.get(f);
        return a.length > 0 && !a.includes(want);
    });
}

const lipoArchs = file => {
    try {
        return execFileSync('lipo', ['-archs', file], { encoding: 'utf8' }).trim().split(/\s+/);
    } catch {
        return [];
    }
};

function packageDirs(modulesDir) {
    return listDir(modulesDir)
        .filter(name => !name.startsWith('.'))
        .flatMap(name =>
            name.startsWith('@') ? listDir(path.join(modulesDir, name)).map(sub => path.join(modulesDir, name, sub)) : [path.join(modulesDir, name)]
        );
}

async function afterPack(context) {
    if (process.env.ALMA_SKIP_AFTERPACK) return;
    const platform = context.electronPlatformName; // darwin | win32 | linux
    const arch = ARCH_NAME[context.arch] ?? 'unknown';

    const resourcesDir =
        platform === 'darwin'
            ? path.join(context.appOutDir, `${context.packager.appInfo.productFilename}.app`, 'Contents', 'Resources')
            : path.join(context.appOutDir, 'resources');

    const unpackedModules = path.join(resourcesDir, 'app.asar.unpacked', 'node_modules');
    if (!fs.existsSync(unpackedModules)) return;

    let freed = 0;
    const notes = [];

    // onnxruntime-node/bin/napi-v3/<platform>/<arch>/{libonnxruntime*,onnxruntime_binding.node}
    const ortBin = path.join(unpackedModules, 'onnxruntime-node', 'bin', 'napi-v3');
    for (const other of listDir(ortBin)) {
        if (other === platform) continue;
        freed += remove(unpackedModules, path.join(ortBin, other));
        notes.push(`onnxruntime-node/${other}`);
    }
    if (arch !== 'universal') {
        for (const other of listDir(path.join(ortBin, platform))) {
            if (other === arch) continue;
            freed += remove(unpackedModules, path.join(ortBin, platform, other));
            notes.push(`onnxruntime-node/${platform}/${other}`);
        }
    }

    // Per-platform optional packages (sherpa-onnx-darwin-arm64, @img/sharp-darwin-x64,
    // @esbuild/darwin-arm64, ...). pnpm normally installs only the host's, but
    // the mac x64 release is cross-built on an arm64 runner with both CPUs
    // installed (the arm64 ones run the build itself), so the x64 app would
    // otherwise carry a second, unloadable copy of each.
    for (const dir of findForeignPackages(unpackedModules, platform, arch)) {
        freed += remove(unpackedModules, dir);
        notes.push(path.relative(unpackedModules, dir));
    }

    // Other-CPU addons inside packages that also carry this CPU's.
    if (platform === 'darwin' && LIPO_ARCH[arch]) {
        for (const pkg of packageDirs(unpackedModules)) {
            for (const file of strayAddons(nodeFiles(pkg), lipoArchs, LIPO_ARCH[arch])) {
                freed += remove(unpackedModules, file);
                notes.push(path.relative(unpackedModules, file));
            }
        }
    }

    // better-sqlite3 vendors the sqlite sources to compile against; the runtime
    // only needs build/Release/*.node and its prebuilt bin/.
    const sqliteDeps = path.join(unpackedModules, 'better-sqlite3', 'deps');
    if (fs.existsSync(sqliteDeps)) {
        freed += remove(unpackedModules, sqliteDeps);
        notes.push('better-sqlite3/deps');
    }

    if (freed > 0) {
        console.log(`  • pruned payload  freed=${(freed / 1e6).toFixed(1)} MB for ${platform}/${arch}` + ` (${notes.join(', ')})`);
    }
}

module.exports = afterPack;
module.exports.default = afterPack;
module.exports.findForeignPackages = findForeignPackages;
module.exports.strayAddons = strayAddons;
