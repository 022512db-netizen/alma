import { memo } from 'react';
import type { AssistantEndResource } from '../../../electron/database-schema';
import { EndResourceCard } from './EndResourceCard';

interface EndResourceCardsProps {
    resources: AssistantEndResource[];
}

export const EndResourceCards = memo(function EndResourceCards({ resources }: EndResourceCardsProps) {
    if (!resources?.length) return null;
    return (
        <div className="mt-4 flex flex-col gap-2">
            {resources.map((resource, idx) => {
                const key = resource.path ?? resource.target ?? `resource-${idx}`;
                return <EndResourceCard key={`${key}-${idx}`} resource={resource} />;
            })}
        </div>
    );
});
