// Dev/testing escape hatch: point userData somewhere else so a second copy
// (e.g. an agent-driven worktree build) can run beside the primary instance
// without sharing its database or fighting over the single-instance lock.
//
// This MUST be the first import of main.ts: several services (database,
// settings, ...) resolve app.getPath('userData') at module-import time, so a
// later setPath would leave them pointed at the real profile — the exact
// data-sharing hazard this override exists to prevent.
import { app } from 'electron';

if (!app.isPackaged && process.env.ALMA_USER_DATA_DIR) {
    app.setPath('userData', process.env.ALMA_USER_DATA_DIR);
    console.log(`[DevUserData] userData overridden to ${process.env.ALMA_USER_DATA_DIR}`);
}
