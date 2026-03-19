import { databaseService } from '../database-sqlite';
import {
    buildManagedAgentCatalog,
    buildManagedAgentSystemPrompt,
    createDefaultManagedAgentsSettings,
    getManagedAgentById,
    normalizeManagedAgentsSettings,
    type AgentOrchestrationSettings,
    type ManagedAgentProfile,
} from '../../src/lib/managedAgents';

type StoredSettingsShape = {
    agents?: Partial<AgentOrchestrationSettings>;
};

function getStoredSettings(): StoredSettingsShape | null {
    const settingsRow = databaseService.getSettings();
    if (!settingsRow?.settingsData) {
        return null;
    }

    try {
        return JSON.parse(settingsRow.settingsData) as StoredSettingsShape;
    } catch (error) {
        console.warn('[ManagedAgents] Failed to parse app settings:', error);
        return null;
    }
}

export function getManagedAgentsSettings(): AgentOrchestrationSettings {
    const storedSettings = getStoredSettings();
    return normalizeManagedAgentsSettings(storedSettings?.agents || createDefaultManagedAgentsSettings());
}

export function resolveManagedAgentProfile(agentId?: string): ManagedAgentProfile | null {
    if (!agentId) {
        return null;
    }

    const settings = getManagedAgentsSettings();
    if (!settings.enabled) {
        return null;
    }

    const profile = getManagedAgentById(settings, agentId);
    if (!profile || !profile.enabled) {
        return null;
    }

    return profile;
}

export function getManagedAgentSystemPrompt(agentId?: string): string {
    const profile = resolveManagedAgentProfile(agentId);
    if (!profile) {
        return '';
    }

    const settings = getManagedAgentsSettings();
    return buildManagedAgentSystemPrompt(profile, settings);
}

export function getManagedAgentCatalogPrompt(currentAgentId?: string, options?: { requireDelegationEnabled?: boolean }): string {
    const settings = getManagedAgentsSettings();
    const requireDelegationEnabled = options?.requireDelegationEnabled ?? true;
    if (!settings.enabled || (requireDelegationEnabled && !settings.allowSubagentDelegation)) {
        return '';
    }

    return buildManagedAgentCatalog(settings, currentAgentId);
}
