// Order of the threads listed under one project in the project sidebar:
// favorited (starred) threads first, then the rest, each part newest first.
// A star pins a thread to the top of its own project, not of the whole list
// (Discord request). The no-project group and the flat list keep their own
// order; only real project groups go through this.

type ProjectThreadLike = {
    id: string;
    updatedAt: string;
    isFavorited?: boolean | null;
};

export function sortProjectThreads<T extends ProjectThreadLike>(threads: T[]): T[] {
    return [...threads].sort((a, b) => {
        const favDiff = (b.isFavorited ? 1 : 0) - (a.isFavorited ? 1 : 0);
        if (favDiff !== 0) return favDiff;
        const timeDiff = new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime();
        if (timeDiff !== 0) return timeDiff;
        return a.id.localeCompare(b.id);
    });
}
