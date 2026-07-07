import { memo } from 'react';
import type { AssistantEndResource } from '../../../electron/database-schema';
import { EndResourceCard } from './EndResourceCard';

interface EndResourceCardsProps {
    resources: AssistantEndResource[];
    /** Workspace root used to tag file cards as project/temp/global. */
    workspacePath?: string | null;
}

export const EndResourceCards = memo(function EndResourceCards({ resources, workspacePath = null }: EndResourceCardsProps) {
    if (!resources?.length) return null;
    return (
        // Compact auto-fit grid: as many ~16rem columns as the message width allows,
        // collapsing to a single full-width column when narrow (container-driven, so it
        // adapts even when the sidebar/artifact panel squeezes the chat column).
        <div className="mt-4 grid grid-cols-[repeat(auto-fit,minmax(16rem,1fr))] gap-2">
            {resources.map((resource, idx) => {
                const key = resource.path ?? resource.target ?? `resource-${idx}`;
                return <EndResourceCard key={`${key}-${idx}`} resource={resource} workspacePath={workspacePath} />;
            })}
        </div>
    );
});
