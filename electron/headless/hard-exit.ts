/**
 * How alma-server leaves. A plain process.exit() runs the C++ static
 * destructors of every native library the process loaded (ONNX Runtime,
 * libvips, skia, better-sqlite3, node-pty), and one of them throws from
 * inside exit(): __cxa_finalize_ranges → std::terminate → SIGABRT, a crash
 * report each time the server stops (Discord: Sloan, 24 reports in 4 days,
 * all in node::Environment::Exit). It ends with SIGKILL instead, which skips
 * the destructors; nothing of ours lives in them (SQLite commits are on
 * disk). Only on macOS, where the desktop app's supervisor stops or restarts
 * the server whatever its status; a Linux server under systemd or Docker
 * keeps its exit status (Restart=on-failure reads a SIGKILL as a failure).
 */
export function hardExit(code: number): never {
    if (process.platform === 'darwin') {
        try {
            process.kill(process.pid, 'SIGKILL');
        } catch {
            // fall through to a normal exit
        }
    }
    process.exit(code);
}
