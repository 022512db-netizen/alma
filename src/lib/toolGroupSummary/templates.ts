import type { GroupKey, SummaryDecision, SummaryStatus, TranslateFn } from './types';

const K = 'toolGroupSummary';

const GROUP_KEY: Record<GroupKey, string> = {
    read: `${K}.group.read`,
    search: `${K}.group.search`,
    research: `${K}.group.research`,
    modify: `${K}.group.modify`,
    command: `${K}.group.command`,
    diagnostics: `${K}.group.diagnostics`,
    plan: `${K}.group.plan`,
    collab: `${K}.group.collab`,
    external: `${K}.group.external`,
    other: `${K}.group.other`,
};

const GROUP_NO_TOPIC_KEY: Record<GroupKey, string> = {
    read: `${K}.groupNoTopic.read`,
    search: `${K}.groupNoTopic.search`,
    research: `${K}.groupNoTopic.research`,
    modify: `${K}.groupNoTopic.modify`,
    command: `${K}.groupNoTopic.command`,
    diagnostics: `${K}.groupNoTopic.diagnostics`,
    plan: `${K}.groupNoTopic.plan`,
    collab: `${K}.groupNoTopic.collab`,
    external: `${K}.groupNoTopic.external`,
    other: `${K}.groupNoTopic.other`,
};

const GROUP_VERB_KEY: Record<GroupKey, string> = {
    read: `${K}.groupVerb.read`,
    search: `${K}.groupVerb.search`,
    research: `${K}.groupVerb.research`,
    modify: `${K}.groupVerb.modify`,
    command: `${K}.groupVerb.command`,
    diagnostics: `${K}.groupVerb.diagnostics`,
    plan: `${K}.groupVerb.plan`,
    collab: `${K}.groupVerb.collab`,
    external: `${K}.groupVerb.external`,
    other: `${K}.groupVerb.other`,
};

/** Join verb + object (spacing handled by the i18n template). */
function compose(t: TranslateFn, verb: string, object?: string): string {
    if (!object) return verb;
    return t(`${K}.compose`, { verb, object });
}

function groupText(t: TranslateFn, group: GroupKey, topic?: string): string {
    return topic ? t(GROUP_KEY[group], { topic }) : t(GROUP_NO_TOPIC_KEY[group]);
}

interface RenderedBase {
    text: string;
    /** Whether a "running…" prefix may decorate this text. */
    decorable: boolean;
}

function renderBase(t: TranslateFn, decision: SummaryDecision): RenderedBase {
    switch (decision.kind) {
        case 'waiting':
            if (decision.category === 'user_question') return { text: t(`${K}.waitingAnswer`), decorable: false };
            if (decision.object) return { text: t(`${K}.waiting`, { object: decision.object }), decorable: false };
            return { text: t(`${K}.waitingPlan`), decorable: false };
        case 'single':
            return {
                text: decision.object ? compose(t, t(decision.actionKey), decision.object) : t(decision.noObjectKey),
                decorable: true,
            };
        case 'group':
            return { text: groupText(t, decision.group, decision.topic), decorable: true };
        case 'multiStage':
            return {
                text: t(`${K}.multiStage`, {
                    verb1: t(GROUP_VERB_KEY[decision.groups[0]]),
                    verb2: t(GROUP_VERB_KEY[decision.groups[1] ?? decision.groups[0]]),
                    topic: decision.topic,
                }),
                decorable: true,
            };
        case 'categoryCount':
            return { text: t(`${K}.categoryCount`, { count: decision.count }), decorable: false };
        default:
            return { text: t(`${K}.fallback`), decorable: false };
    }
}

/** Render a decision to display text, adding a "running…" prefix when live. */
export function renderTemplate(t: TranslateFn, decision: SummaryDecision, status: SummaryStatus): string {
    const { text, decorable } = renderBase(t, decision);
    if (status === 'running' && decorable) return t(`${K}.running`, { text });
    return text;
}
