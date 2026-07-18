// Vitest stand-in for the `electron` package. The real electron/index.js
// resolves the app binary's path and THROWS when the binary was never
// downloaded (CI installs with --ignore-scripts), which killed every test
// suite whose import chain merely touches `electron`. Unit tests never use
// Electron APIs at import time, so an empty export set — where every named
// import (BrowserWindow, session, app, ...) is undefined — reproduces
// exactly what a local dev run sees, minus the binary lookup.
// Tests that need behavior mock it themselves via vi.mock('electron', ...).
module.exports = {};
