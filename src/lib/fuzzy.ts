// Lightweight fuzzy matching utilities without external deps
// Returns a score between 0 and 1 (higher is better)
export function fuzzyScore(haystack: string, needle: string): number {
    if (!needle) return 0;
    if (!haystack) return 0;
    const h = haystack.toLowerCase();
    const n = needle.toLowerCase();

    // Prefer fast substring matches
    const idx = h.indexOf(n);
    if (idx !== -1) {
        // Reward earlier match and exact contiguous sequence
        const contiguous = 1;
        const early = 1 - Math.min(idx / Math.max(1, h.length - n.length), 1);
        // Normalize: contiguous(1) + early(0..1)
        return 0.75 + 0.25 * early * contiguous;
    }

    // Sequential fuzzy match with bonuses for word starts and adjacency
    let score = 0;
    let hIdx = 0;
    let prevMatchIdx = -2; // to detect adjacency
    for (let i = 0; i < n.length; i++) {
        const ch = n[i];
        const found = h.indexOf(ch, hIdx);
        if (found === -1) return 0; // no match

        // Base match
        let s = 1;
        // Adjacency bonus
        if (found === prevMatchIdx + 1) s += 1.2;
        // Word start / boundary bonus
        const boundary = found === 0 || /[^a-z0-9]/.test(h[found - 1]);
        if (boundary) s += 1.5;
        // Earlier positions are slightly better
        const positionBias = 1 - found / Math.max(1, h.length);
        s += 0.5 * positionBias;

        score += s;
        prevMatchIdx = found;
        hIdx = found + 1;
    }

    // Normalize by theoretical max per char (~1 + 1.2 + 1.5 + 0.5 = 4.2)
    const maxPerChar = 4.2;
    const normalized = Math.min(1, score / (n.length * maxPerChar));
    return normalized;
}

export function combinedFuzzyScore(target: { title?: string; content?: string; updatedAt?: string }, query: string): number {
    if (!query.trim()) return 0;
    const titleScore = fuzzyScore(target.title || '', query);
    const contentScore = fuzzyScore(target.content || '', query);
    // Weight title higher than content
    let score = titleScore * 1.0 + contentScore * 0.6;

    // Small recency nudge (last 30 days ≈ +0.05 at most)
    if (target.updatedAt) {
        const days = Math.max(0, (Date.now() - new Date(target.updatedAt).getTime()) / (1000 * 60 * 60 * 24));
        const recencyBoost = Math.max(0, 1 - Math.min(days / 30, 1)) * 0.05;
        score += recencyBoost;
    }

    return score;
}
