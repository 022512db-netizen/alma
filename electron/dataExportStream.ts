/**
 * The bytes of JSON.stringify(items.map(toJson), null, 2), produced one item
 * at a time so a backup's threads.json never sits in memory whole: the
 * caller builds each item (a thread and its messages) only when the stream
 * asks for the next chunk.
 */
export function* threadsJsonChunks<T>(items: readonly T[], toJson: (item: T) => unknown): Generator<Buffer> {
    if (items.length === 0) {
        yield Buffer.from('[]');
        return;
    }
    for (let i = 0; i < items.length; i++) {
        // An item's own indentation moves one level in; newlines inside JSON
        // strings are escaped, so every literal newline is structural.
        const body = (JSON.stringify(toJson(items[i]), null, 2) ?? 'null').replace(/\n/g, '\n  ');
        yield Buffer.from((i === 0 ? '[\n  ' : ',\n  ') + body);
    }
    yield Buffer.from('\n]');
}
