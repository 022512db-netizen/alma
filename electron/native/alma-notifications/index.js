// Loader for the native addon. Uses node-gyp-build's path resolver so the
// .node file is picked up regardless of build/Release/Debug layout, and so
// the same code works under electron-rebuild (which compiles into prebuilds).
//
// On non-darwin we don't even attempt to load — the addon target is `none`
// in binding.gyp, so there's no .node to find. Callers must gate themselves
// on `process.platform === 'darwin'`.

const path = require('path');

if (process.platform !== 'darwin') {
    throw new Error('alma-notifications native module is macOS-only');
}

const native = require('node-gyp-build')(__dirname);

// Asset paths exported so the TS wrapper can read templates without having
// to know the addon's location. After electron-builder packages the app,
// __dirname here resolves into app.asar.unpacked (because we mark this
// directory as unpacked in electron-builder config), so fs.readFileSync
// continues to work.
native.assetsDir = path.join(__dirname, 'assets');
native.toastTemplatePath = path.join(__dirname, 'assets', 'toast.html');

module.exports = native;
