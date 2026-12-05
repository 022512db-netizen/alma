import type { AppSettings } from '../../shared/types';

type StoredSettings = Partial<AppSettings> & {
    computerUseStrictApproval?: boolean;
    computerUseActionLogging?: boolean;
};

/** Database settings are a JSON row, not the settings object itself. */
export function parseStoredSettings(row: { settingsData: string } | undefined): StoredSettings {
    if (!row) return {};
    const value: unknown = JSON.parse(row.settingsData);
    if (!value || typeof value !== 'object' || Array.isArray(value)) {
        throw new Error('Stored settings must be a JSON object');
    }
    return value as StoredSettings;
}
