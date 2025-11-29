let planModeActive = false;
let planModeSince: string | null = null;

export function enterPlanMode(): { active: boolean; since: string } {
    planModeActive = true;
    planModeSince = planModeSince ?? new Date().toISOString();
    return { active: planModeActive, since: planModeSince };
}

export function exitPlanMode(): { active: boolean; since: string | null } {
    planModeActive = false;
    const last = planModeSince;
    planModeSince = null;
    return { active: planModeActive, since: last };
}

export function getPlanModeState(): { active: boolean; since: string | null } {
    return { active: planModeActive, since: planModeSince };
}
