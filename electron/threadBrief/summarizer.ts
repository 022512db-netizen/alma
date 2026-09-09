/**
 * Thread brief — the LLM clerk of the background summary pipeline.
 *
 * One small-model call per (thread, material growth) produces the whole brief:
 * what this conversation is about, what the user is trying to do, which
 * concrete objects it names, what was settled, and — the GTD line rides along
 * here rather than paying for a second call — whether the user voiced
 * something they intend to do LATER.
 *
 * The clerk describes; it never decides. Thresholds, clustering, tagging and
 * every write to the user's own state are deterministic code in service.ts.
 */

export interface FollowUpCommitment {
    /** What the user said they will do later, in one short line. */
    what: string;
    /** The user's own words it came from — provenance, so a wrong tag is traceable. */
    quote: string;
}

export interface ThreadBrief {
    /** What this conversation is about. */
    topic: string;
    /** What the user is trying to achieve, when there is a discernible goal. */
    goal: string;
    /** Concrete named things: projects, systems, files, people, products. */
    objects: string[];
    /** What was actually settled — not what was merely discussed. */
    conclusions: string[];
    /** Set only when the user committed to a later action. */
    followUp: FollowUpCommitment | null;
}

export const EMPTY_BRIEF: ThreadBrief = { topic: '', goal: '', objects: [], conclusions: [], followUp: null };

const MAX_LIST = 8;
const MAX_TEXT = 400;

const SYSTEM_PROMPT = [
    'You summarize one conversation between a user and an AI assistant, for a background index. Be factual and specific; never invent.',
    '',
    'Return ONLY a JSON object, no prose, no code fence:',
    '{"topic": "...", "goal": "...", "objects": ["..."], "conclusions": ["..."], "followUp": {"what": "...", "quote": "..."} | null}',
    '',
    'Fields:',
    '- topic: what this conversation is about, one line. Write it in the language the user writes in.',
    '- goal: what the USER is trying to achieve. Empty string when the conversation has no discernible goal (idle chat, a one-off lookup).',
    '- objects: concrete named things the conversation is actually about — project names, systems, repos, files, products, people. Never generic nouns ("the code", "the problem", "this feature").',
    '- conclusions: what was SETTLED, not what was merely discussed. Empty array when nothing was settled.',
    '',
    "followUp is the strict one. Set it ONLY when the user themselves stated they intend to do something LATER, beyond this conversation. It must be the user's own commitment.",
    'It is NOT a follow-up when:',
    '- the assistant suggested, recommended or offered it;',
    '- it is hypothetical, conditional or an option under discussion ("we could...", "if it turns out...", "one option is...");',
    '- it is an instruction to act NOW, in this conversation ("run the tests", "fix this", "write the file") — that is this turn\'s work, not a later task;',
    '- it is a question rather than an intention.',
    "When in doubt, return null. A missed follow-up costs nothing; a wrong one puts a task on the user's list they never asked for.",
    "quote must be a short verbatim span from the user's own message that the commitment rests on.",
].join('\n');

const UPDATE_NOTE = [
    '',
    'You are UPDATING an existing brief with newer conversation. Return the merged brief describing the conversation as a whole:',
    'keep what still holds, revise what changed, add what is new, drop what was superseded.',
    'For followUp: if the earlier commitment was since carried out or dropped, return null; if the user voiced a new one, return that.',
].join('\n');

function cleanText(v: unknown, max = MAX_TEXT): string {
    return typeof v === 'string' ? v.trim().slice(0, max) : '';
}

function cleanList(v: unknown): string[] {
    if (!Array.isArray(v)) return [];
    return v
        .filter((s): s is string => typeof s === 'string' && s.trim().length > 0)
        .map(s => s.trim().slice(0, MAX_TEXT))
        .slice(0, MAX_LIST);
}

export function parseBrief(raw: string | null | undefined): ThreadBrief | null {
    if (!raw) return null;
    const cleaned = raw.replace(/^```(?:json)?\s*|\s*```$/g, '').trim();
    const match = cleaned.match(/\{[\s\S]*\}/);
    if (!match) return null;
    let parsed: Record<string, unknown>;
    try {
        parsed = JSON.parse(match[0]) as Record<string, unknown>;
    } catch {
        return null;
    }
    const fu = parsed.followUp as Record<string, unknown> | null | undefined;
    const what = cleanText(fu?.what, 200);
    const quote = cleanText(fu?.quote, 300);
    const brief: ThreadBrief = {
        topic: cleanText(parsed.topic),
        goal: cleanText(parsed.goal),
        objects: cleanList(parsed.objects),
        conclusions: cleanList(parsed.conclusions),
        // A follow-up without its provenance quote is not usable — we would be
        // unable to show the user why their thread got tagged.
        followUp: what && quote ? { what, quote } : null,
    };
    if (!brief.topic) return null;
    return brief;
}

/** Render a stored brief back into the compact form the update prompt takes. */
export function renderBriefForUpdate(brief: ThreadBrief): string {
    const lines = [`topic: ${brief.topic}`];
    if (brief.goal) lines.push(`goal: ${brief.goal}`);
    if (brief.objects.length) lines.push(`objects: ${brief.objects.join(', ')}`);
    if (brief.conclusions.length) lines.push(`conclusions:\n${brief.conclusions.map(c => `- ${c}`).join('\n')}`);
    if (brief.followUp) lines.push(`followUp: ${brief.followUp.what}`);
    return lines.join('\n');
}

export function buildBriefPrompt(material: string, previous: ThreadBrief | null): { system: string; prompt: string } {
    if (!previous) return { system: SYSTEM_PROMPT, prompt: `Conversation:\n${material}` };
    return {
        system: SYSTEM_PROMPT + UPDATE_NOTE,
        prompt: `Existing brief:\n${renderBriefForUpdate(previous)}\n\n---\n\nThe conversation, including what is new:\n${material}`,
    };
}
