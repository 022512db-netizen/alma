import { describe, expect, it } from 'vitest';
import {
    REFERENCE_DRAG_MIME,
    isReferenceDrag,
    readReferenceDragData,
    referenceDragKind,
    referenceDragUri,
    setReferenceDragData,
    threadDragProps,
} from './dragDrop';

function fakeDataTransfer(): DataTransfer {
    const store = new Map<string, string>();
    return {
        effectAllowed: 'uninitialized',
        get types() {
            return Array.from(store.keys());
        },
        // Browsers lowercase custom types; mirror that so the uri marker proves it survives.
        setData: (type: string, value: string) => void store.set(type.toLowerCase(), value),
        getData: (type: string) => store.get(type) ?? '',
    } as unknown as DataTransfer;
}

describe('reference drag payload', () => {
    it('round-trips a thread token and mirrors it as inline text', () => {
        const dt = fakeDataTransfer();
        threadDragProps('t1', 'Fix PR [rate] limits').onDragStart({ dataTransfer: dt });
        expect(isReferenceDrag(dt)).toBe(true);
        expect(readReferenceDragData(dt)).toEqual({ uri: 'alma://thread/t1', kind: 'thread', label: 'Fix PR rate limits' });
        expect(dt.getData('text/plain')).toBe('@[Fix PR rate limits](alma://thread/t1)');
        expect(referenceDragKind(dt)).toBe('thread');
    });

    it('exposes the kind through the type list alone, and only known kinds', () => {
        const dt = fakeDataTransfer();
        setReferenceDragData(dt, { uri: 'alma://file/x', kind: 'file', label: 'x' });
        expect(referenceDragKind(dt)).toBe('file');
        const odd = fakeDataTransfer();
        odd.setData(`${REFERENCE_DRAG_MIME}-kind-bogus`, '1');
        expect(referenceDragKind(odd)).toBeNull();
        expect(referenceDragKind(null)).toBeNull();
    });

    it('exposes the uri through the type list alone, case intact', () => {
        const dt = fakeDataTransfer();
        setReferenceDragData(dt, { uri: 'alma://thread/MixedCase-1', kind: 'thread', label: 'x' });
        expect(referenceDragUri(dt)).toBe('alma://thread/MixedCase-1');
        const odd = fakeDataTransfer();
        odd.setData(`${REFERENCE_DRAG_MIME}-uri-zz`, '1');
        expect(referenceDragUri(odd)).toBeNull();
        expect(referenceDragUri(null)).toBeNull();
    });

    it('ignores drags that are not ours', () => {
        const dt = fakeDataTransfer();
        dt.setData('text/plain', 'msg-id');
        expect(isReferenceDrag(dt)).toBe(false);
        expect(readReferenceDragData(dt)).toBeNull();
    });

    it('rejects a payload whose uri is not an alma reference', () => {
        const dt = fakeDataTransfer();
        dt.setData(REFERENCE_DRAG_MIME, JSON.stringify({ uri: 'https://x', kind: 'thread', label: 'x' }));
        expect(readReferenceDragData(dt)).toBeNull();
        const broken = fakeDataTransfer();
        broken.setData(REFERENCE_DRAG_MIME, '{not json');
        expect(readReferenceDragData(broken)).toBeNull();
    });

    it('takes the kind from the uri, not the payload', () => {
        const dt = fakeDataTransfer();
        setReferenceDragData(dt, { uri: 'alma://thread/t2', kind: 'file', label: 'x' });
        expect(readReferenceDragData(dt)?.kind).toBe('thread');
    });
});
