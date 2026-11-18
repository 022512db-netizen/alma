import { describe, expect, it } from 'vitest';
import { compileIgnoreGlob, compileIgnoreGlobs } from './snapshotIgnore';

function ignores(pattern: string, path: string): boolean {
    const re = compileIgnoreGlob(pattern);
    return re !== null && re.test(path);
}

describe('compileIgnoreGlob', () => {
    it('matches a slash-free pattern by name at any depth', () => {
        expect(ignores('*.log', 'debug.log')).toBe(true);
        expect(ignores('*.log', 'logs/app/debug.log')).toBe(true);
        expect(ignores('*.log', 'debug.log.txt')).toBe(false);
        expect(ignores('secret', 'a/secret')).toBe(true);
        expect(ignores('secret', 'a/secret/key.pem')).toBe(true);
        expect(ignores('secret', 'a/secrets')).toBe(false);
        expect(ignores('data/', 'src/data')).toBe(true);
    });
    it('anchors a pattern with a slash to the workspace root', () => {
        expect(ignores('data/raw', 'data/raw')).toBe(true);
        expect(ignores('data/raw', 'data/raw/x.csv')).toBe(true);
        expect(ignores('data/raw', 'src/data/raw')).toBe(false);
        expect(ignores('/models', 'models/a.bin')).toBe(true);
        expect(ignores('/models', 'src/models')).toBe(false);
    });
    it('treats dir/** as the folder itself and everything under it', () => {
        expect(ignores('datasets/**', 'datasets')).toBe(true);
        expect(ignores('datasets/**', 'datasets/a/b.parquet')).toBe(true);
        expect(ignores('datasets/**', 'src/datasets')).toBe(false);
    });
    it('reads ** as any number of segments and * as one', () => {
        expect(ignores('**/fixtures', 'fixtures')).toBe(true);
        expect(ignores('**/fixtures', 'a/b/fixtures/x.json')).toBe(true);
        expect(ignores('a/**/b', 'a/b')).toBe(true);
        expect(ignores('a/**/b', 'a/x/y/b')).toBe(true);
        expect(ignores('a/*/b', 'a/x/b')).toBe(true);
        expect(ignores('a/*/b', 'a/x/y/b')).toBe(false);
        expect(ignores('file?.txt', 'file1.txt')).toBe(true);
        expect(ignores('*.[ch]', 'src/main.c')).toBe(true);
        expect(ignores('*.[ch]', 'src/main.go')).toBe(false);
        expect(ignores('a.b', 'aXb')).toBe(false);
    });
    it('skips what is not a pattern', () => {
        expect(compileIgnoreGlob('')).toBeNull();
        expect(compileIgnoreGlob('   ')).toBeNull();
        expect(compileIgnoreGlob('# note')).toBeNull();
        expect(compileIgnoreGlob('!keep.log')).toBeNull();
        expect(compileIgnoreGlob('/')).toBeNull();
        expect(compileIgnoreGlob(42)).toBeNull();
        expect(compileIgnoreGlobs('*.log')).toEqual([]);
        expect(compileIgnoreGlobs(['*.log', 7, '', 'tmp'])).toHaveLength(2);
    });
});
