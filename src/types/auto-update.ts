export type AutoUpdateStatus =
    | 'idle'
    | 'checking'
    | 'update-available'
    | 'update-not-available'
    | 'downloading'
    | 'update-downloaded'
    | 'error'
    | 'unsupported';

export interface AutoUpdateStatusPayload {
    status: AutoUpdateStatus;
    version?: string;
    detail?: string;
    triggeredByUser?: boolean;
    percent?: number;
    transferred?: number;
    total?: number;
    // Bytes/sec reported by electron-updater's ProgressInfo. Used to render
    // download speed and ETA. May be 0 on the first event or for differential
    // downloads where the rate isn't yet known.
    bytesPerSecond?: number;
    // Full package size captured from UpdateInfo.files[0].size at
    // `update-available` time. Persists across `downloading` events so the UI
    // can show total size before the first `download-progress` event fires
    // (which can be late or missing for differential downloads).
    totalSize?: number;
    // True once we've observed that `progress.total` is meaningfully smaller
    // than the full package size — i.e., electron-updater is doing a
    // differential download and only the changed blocks will transfer.
    incremental?: boolean;
}

export type ManualUpdateResult =
    | { status: 'unsupported'; message?: string }
    | { status: 'update-available'; version?: string }
    | { status: 'update-downloaded'; version?: string }
    | { status: 'update-not-available' }
    | { status: 'error'; message?: string };

export interface AppInfo {
    name: string;
    version: string;
    autoUpdateSupported: boolean;
    autoUpdateStatus: AutoUpdateStatusPayload;
}

export interface UpdateInfoPayload {
    version: string;
    releaseNotes: string | null;
    releaseDate: string;
}
