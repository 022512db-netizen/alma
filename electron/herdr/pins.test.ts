import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { HerdrPins } from './pins';

const tmp = () => path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-pins-')), 'sub', 'pinned-tabs.json');

describe('HerdrPins', () => {
    it('keeps pins in the order they were pinned, across restarts', () => {
        const file = tmp();
        const a = new HerdrPins(file);
        expect(a.list()).toEqual([]);
        expect(a.set('t2', true)).toEqual(['t2']);
        expect(a.set('t1', true)).toEqual(['t2', 't1']);
        // Pinned again keeps its place.
        expect(a.set('t2', true)).toEqual(['t2', 't1']);
        expect(a.set('t3', true)).toEqual(['t2', 't1', 't3']);
        expect(a.set('t1', false)).toEqual(['t2', 't3']);
        expect(a.set('nope', false)).toEqual(['t2', 't3']);
        expect(new HerdrPins(file).list()).toEqual(['t2', 't3']);
        expect(JSON.parse(fs.readFileSync(file, 'utf8'))).toEqual(['t2', 't3']);
    });

    it('replaces the whole list, strings only and each once', () => {
        const file = tmp();
        const a = new HerdrPins(file);
        a.set('t1', true);
        expect(a.setAll(['t3', 1, 't1', '', 't3', null])).toEqual(['t3', 't1']);
        expect(new HerdrPins(file).list()).toEqual(['t3', 't1']);
        expect(a.setAll([])).toEqual([]);
        expect(new HerdrPins(file).list()).toEqual([]);
    });

    it('starts empty on a broken or odd file', () => {
        const file = tmp();
        fs.mkdirSync(path.dirname(file), { recursive: true });
        fs.writeFileSync(file, '{not json');
        expect(new HerdrPins(file).list()).toEqual([]);
        fs.writeFileSync(file, JSON.stringify({ tabs: ['t1'] }));
        expect(new HerdrPins(file).list()).toEqual([]);
        fs.writeFileSync(file, JSON.stringify(['t1', 2, 't1']));
        expect(new HerdrPins(file).list()).toEqual(['t1']);
    });

    it('takes the list the Go server wrote without writing it again', () => {
        const file = tmp();
        const a = new HerdrPins(file);
        a.set('t1', true);
        a.replace(['t9', 't8']);
        expect(a.list()).toEqual(['t9', 't8']);
        expect(new HerdrPins(file).list()).toEqual(['t1']);
    });
});
