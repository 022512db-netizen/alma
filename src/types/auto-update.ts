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
