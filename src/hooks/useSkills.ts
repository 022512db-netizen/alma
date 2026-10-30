import useSWR from 'swr';
import { useCallback, useEffect, useState } from 'react';
import { toast } from 'sonner';
import type { Skill, UpdateSkillInput } from '@/types/skill';
import { skillsApiClient } from '@/services/skillsApiClient';
import { skillsSyncClient } from '@/lib/skillsSync';

const SKILLS_KEY = '/api/skills';

export function useSkills(workspacePath?: string) {
    const swrKey = workspacePath ? [SKILLS_KEY, workspacePath] : SKILLS_KEY;
    const { data, error, isLoading, mutate } = useSWR<Skill[]>(swrKey, () => skillsApiClient.getSkills(workspacePath), {
        revalidateOnFocus: false,
    });
    const [isRefreshing, setIsRefreshing] = useState(false);

    // Setup WebSocket synchronization for skills
    useEffect(() => {
        // Initialize skills sync client
        skillsSyncClient.initialize();

        // Listen for skills changes from WebSocket
        const unsubscribeWs = skillsSyncClient.addSkillsListener(message => {
            if (message.type === 'skills_refreshed') {
                // Update SWR cache with all skills
                mutate(message.data as Skill[], false);
            } else if (message.type === 'skill_updated') {
                // Update single skill in cache
                const updatedSkill = message.data as Skill;
                mutate(current => current?.map(skill => (skill.id === updatedSkill.id ? updatedSkill : skill)), false);
            } else if (message.type === 'skill_deleted') {
                // Remove skill from cache
                const { id } = message.data as { id: string };
                mutate(current => current?.filter(skill => skill.id !== id), false);
            }
        });

        return () => {
            unsubscribeWs();
        };
    }, [mutate]);

    const updateSkill = useCallback(
        async (id: string, input: UpdateSkillInput) => {
            const updatedSkill = await skillsApiClient.updateSkill(id, input);
            mutate(current => current?.map(skill => (skill.id === id ? updatedSkill : skill)), false);
            return updatedSkill;
        },
        [mutate]
    );

    const deleteSkill = useCallback(
        async (id: string) => {
            await skillsApiClient.deleteSkill(id);
            mutate(current => current?.filter(skill => skill.id !== id), false);
        },
        [mutate]
    );

    const toggleSkill = useCallback(
        async (id: string, enabled: boolean) => {
            try {
                const updatedSkill = await skillsApiClient.updateSkill(id, { enabled });
                mutate(current => current?.map(skill => (skill.id === id ? updatedSkill : skill)), false);
                return updatedSkill;
            } catch (err) {
                // The Switch fires this fire-and-forget; without catching, a
                // stale skill id (e.g. the in-memory map was reloaded under a
                // different workspace → "Skill not found") becomes an unhandled
                // rejection (Sentry ALMA-427). Surface it and re-sync the list
                // so the stale id is corrected.
                toast.error(err instanceof Error ? err.message : 'Failed to update skill');
                void mutate();
                return undefined;
            }
        },
        [mutate]
    );

    const refreshSkills = useCallback(async () => {
        setIsRefreshing(true);
        try {
            // Run refresh and minimum delay in parallel to ensure animation is visible
            const [skills] = await Promise.all([skillsApiClient.refreshSkills(workspacePath), new Promise(resolve => setTimeout(resolve, 500))]);
            mutate(skills, false);
            return skills;
        } finally {
            setIsRefreshing(false);
        }
    }, [mutate, workspacePath]);

    const enabledSkills = data?.filter(skill => skill.enabled) ?? [];
    const bundledSkills = data?.filter(skill => skill.source === 'bundled') ?? [];
    const personalSkills = data?.filter(skill => skill.source === 'personal') ?? [];
    const claudeCodeSkills = data?.filter(skill => skill.source === 'claude-code') ?? [];
    const codexSkills = data?.filter(skill => skill.source === 'codex') ?? [];
    const agentsSkills = data?.filter(skill => skill.source === 'agents') ?? [];
    const marketplaceSkills = data?.filter(skill => skill.source === 'marketplace') ?? [];
    const projectSkills = data?.filter(skill => skill.source === 'project') ?? [];

    return {
        skills: data ?? [],
        enabledSkills,
        bundledSkills,
        personalSkills,
        claudeCodeSkills,
        codexSkills,
        agentsSkills,
        marketplaceSkills,
        projectSkills,
        isLoading,
        isRefreshing,
        error,
        mutate,
        updateSkill,
        deleteSkill,
        toggleSkill,
        refreshSkills,
    };
}

export function useSkill(id: string | undefined) {
    const { data, error, isLoading, mutate } = useSWR<Skill>(id ? `/api/skills/${id}` : null, () => (id ? skillsApiClient.getSkill(id) : Promise.reject()), {
        revalidateOnFocus: false,
    });

    return {
        skill: data,
        isLoading,
        error,
        mutate,
    };
}

export function useSkillsPath() {
    const { data, error, isLoading } = useSWR<string>('/api/skills-path', () => skillsApiClient.getSkillsPath(), {
        revalidateOnFocus: false,
    });

    return {
        skillsPath: data,
        isLoading,
        error,
    };
}
