/**
 * G243: one relevance search per turn.
 *
 * Go builds a turn's dynamic context (G212) and asks this process for the
 * past activity relevant to the typed input; prepareTurnRequest then runs
 * the same search for its own copy. The search is cut off at 350ms, so the
 * two could disagree: Go's ask meets a cold local model and gets nothing,
 * loading it, and the ask after it finds the model warm and an answer. The
 * turn contexts then differ and the whole turn stays in Node. Go's ask now
 * leaves its search here and prepareTurnRequest takes that one, so both
 * copies carry the same text (what a single search would have found).
 */
export class RelevantHandoff {
    private searches = new Map<string, { answer: Promise<string | null>; at: number }>();

    constructor(
        private readonly ttlMs = 30_000,
        private readonly now: () => number = () => Date.now()
    ) {}

    /** Go's ask: keeps the search for the turn that follows it. */
    put(userInput: string, answer: Promise<string | null>): Promise<string | null> {
        this.sweep();
        this.searches.set(userInput, { answer, at: this.now() });
        return answer;
    }

    /** prepareTurnRequest's: the search Go asked for this input, once (undefined: none). */
    take(userInput: string): Promise<string | null> | undefined {
        this.sweep();
        const s = this.searches.get(userInput);
        if (!s) return undefined;
        this.searches.delete(userInput);
        return s.answer;
    }

    private sweep(): void {
        const cutoff = this.now() - this.ttlMs;
        for (const [k, v] of this.searches) if (v.at < cutoff) this.searches.delete(k);
    }
}
