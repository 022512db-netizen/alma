import { describe, it, expect, beforeEach } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { databaseService, type DatabaseService } from '../database-sqlite';
import {
    activeSeeds,
    cancelCrystallization,
    confirmFormal,
    countContours,
    createBundle,
    createSeed,
    editChecklistField,
    normalizeTerm,
    recordTermOccurrences,
    scanSeedsForTurn,
    scanSeedsSemantically,
    setSlot,
    setType,
    termId,
    validateCrystal,
    THRESHOLDS,
} from './service';
import { validateChecklist } from './checklists';
import { normalizeConfig, relatedCrystals, DEFAULT_CONFIG } from './service';

describe('crystal config', () => {
    it('clamps junk and keeps defaults', () => {
        const c = normalizeConfig({ contour: { count: 'x', turns: -5, spread: 999 }, dormantDays: 0 });
        expect(c.contour.count).toBe(DEFAULT_CONFIG.contour.count);
        expect(c.contour.turns).toBe(2);
        expect(c.contour.spread).toBe(50);
        expect(c.dormantDays).toBe(1);
        expect(c.passiveEnabled).toBe(true);
    });

    it('a nucleus can never be easier to reach than a contour', () => {
        const c = normalizeConfig({ contour: { count: 20, turns: 10, spread: 4 }, nucleus: { count: 3, turns: 3, spread: 1 } });
        expect(c.nucleus.count).toBe(20);
        expect(c.nucleus.turns).toBe(10);
        expect(c.nucleus.spread).toBe(4);
    });

    it('switches are explicit-off only', () => {
        expect(normalizeConfig({}).passiveEnabled).toBe(true);
        expect(normalizeConfig({ passiveEnabled: false }).passiveEnabled).toBe(false);
        expect(normalizeConfig({ semanticScanEnabled: false }).semanticScanEnabled).toBe(false);
    });
});

/**
 * 结晶 lifecycle invariants, against the real DB:
 * - Before nucleus: terms only, no crystal rows, contour stays anonymous.
 * - Dispersion gates (same-turn repeats count once; spread required).
 * - Nucleation assigns a candidate id and back-fills sources.
 * - Seeds occupy at most 3 hard slots; slots_full is a real error.
 * - The validator is mechanical; confirm re-validates server-side and is the
 *   only path to formal; the id survives the upgrade.
 */

// service.ts works against the exported singleton, so the tests do too:
// each case re-points the singleton at a fresh temp database.
let db: DatabaseService;
const noop = () => {};

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-crystal-etest-'));
    (databaseService as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await databaseService.initialize();
    db = databaseService;
});

const occ = (n: number, opts?: { thread?: string; day?: string }) => ({
    threadId: opts?.thread ?? `th${n % 2}`,
    anchorId: `anchor-${n}`,
    day: opts?.day ?? `2026-08-${String(10 + (n % 5)).padStart(2, '0')}`,
});

describe('normalizeTerm', () => {
    it('rejects generics, numbers, and out-of-range lengths', () => {
        expect(normalizeTerm('这个')).toBeNull();
        expect(normalizeTerm('thing')).toBeNull();
        expect(normalizeTerm('42')).toBeNull();
        expect(normalizeTerm('倒')).toBeNull();
        expect(normalizeTerm('“倒后镜”')).toBe('倒后镜');
        expect(normalizeTerm('  Alma  ')).toBe('alma');
    });
});

describe('passive path', () => {
    it('same-turn repeats count once; latent below contour gate', () => {
        recordTermOccurrences(['倒后镜', '倒后镜', '倒后镜'], occ(1), noop);
        const row = db.crystalGetTerm(termId('倒后镜'))!;
        expect(row.count).toBe(1);
        expect(row.status).toBe('latent');
        expect(db.crystalList()).toHaveLength(0);
    });

    it('contour then nucleus by dispersion; nucleus back-fills sources', () => {
        const events: string[] = [];
        const broadcast = (t: string) => events.push(t);
        for (let i = 1; i <= THRESHOLDS.nucleus.count; i++) {
            recordTermOccurrences(['结晶'], occ(i), broadcast);
        }
        const row = db.crystalGetTerm(termId('结晶'))!;
        expect(row.status).toBe('nucleus');
        expect(events).toContain('crystal_contour_changed');
        expect(events).toContain('crystal_nucleus_formed');
        const crystal = db.crystalGet(row.crystal_id!)!;
        expect(crystal.origin).toBe('nucleus');
        expect(crystal.stage).toBe('candidate');
        expect(crystal.name).toBe('结晶');
        // Retroactive sources: every recorded occurrence became a material.
        expect(db.crystalListMaterials(crystal.id).length).toBe(THRESHOLDS.nucleus.count);
    });

    it('no spread → no contour (dispersion gate, not raw count)', () => {
        for (let i = 1; i <= 6; i++) {
            recordTermOccurrences(['单线词'], { threadId: 'th-only', anchorId: `a${i}`, day: '2026-08-20' }, noop);
        }
        expect(db.crystalGetTerm(termId('单线词'))!.status).toBe('latent');
        expect(countContours()).toBe(0);
    });
});

describe('seeds and slots', () => {
    it('3 hard slots; 4th seed refuses with slots_full; unslot frees', () => {
        createSeed('方向甲', {});
        createSeed('方向乙', {});
        const c = createSeed('方向丙', {});
        expect(activeSeeds().map(s => s.slot)).toEqual([1, 2, 3]);
        expect(() => createSeed('方向丁', {})).toThrowError(/slots_full/);
        setSlot(c.id, null); // 收回背包
        expect(db.crystalGet(c.id)!.dormant).toBe(1);
        const d = createSeed('方向丁', {});
        expect(d.slot).toBe(3);
    });

    it('slotted-seed lexical scan attaches material once per turn', () => {
        const seed = createSeed('小飞机', { threadId: 't1' });
        scanSeedsForTurn('今天又聊到了小飞机的进展', { threadId: 't1', anchorId: 'a1', day: '2026-08-20' }, noop);
        scanSeedsForTurn('今天又聊到了小飞机的进展', { threadId: 't1', anchorId: 'a1', day: '2026-08-20' }, noop);
        scanSeedsForTurn('这条不相关', { threadId: 't1', anchorId: 'a2', day: '2026-08-20' }, noop);
        expect(db.crystalListMaterials(seed.id)).toHaveLength(1);
    });

    it('lexical scan returns the seeds it missed (semantic pass candidates)', () => {
        const hit = createSeed('小飞机', { threadId: 't1' });
        const miss = createSeed('别的方向', { threadId: 't1' });
        const missed = scanSeedsForTurn('小飞机今天怎么样', { threadId: 't1', anchorId: 'a1', day: '2026-08-20' }, noop);
        expect(missed.map(s => s.id)).toEqual([miss.id]);
        expect(db.crystalListMaterials(hit.id)).toHaveLength(1);
        expect(db.crystalListMaterials(miss.id)).toHaveLength(0);
    });

    it('semantic pass is a no-op when no embedding model is loaded (never downloads)', async () => {
        const seed = createSeed('观察方向', { threadId: 't1' });
        await scanSeedsSemantically([seed], '一段完全不含关键词的正常句子内容', { threadId: 't1', anchorId: 'a9', day: '2026-08-20' }, noop);
        expect(db.crystalListMaterials(seed.id)).toHaveLength(0);
    });

    it('dormant seeds are never scanned', () => {
        const seed = createSeed('休眠方向', { threadId: 't1' });
        setSlot(seed.id, null); // → backpack
        const missed = scanSeedsForTurn('休眠方向又被提到了', { threadId: 't1', anchorId: 'a1', day: '2026-08-20' }, noop);
        expect(missed).toHaveLength(0);
        expect(db.crystalListMaterials(seed.id)).toHaveLength(0);
    });

    it('bundle keeps pointers only and can found a seed', () => {
        const bundle = createBundle('t1', ['a1', 'a2'], '观察束');
        const seed = createSeed('从束建种', { bundleIds: [bundle.id] });
        const materials = db.crystalListMaterials(seed.id);
        expect(materials).toHaveLength(1);
        expect(JSON.parse(materials[0].ref).bundleId).toBe(bundle.id);
    });
});

describe('maturation gate', () => {
    it('validator is mechanical; confirm refuses until every field has value+source; id survives', () => {
        const seed = createSeed('测试对象', {});
        setType(seed.id, 'concept');
        expect(validateCrystal(seed.id).ready).toBe(false);
        expect(() => confirmFormal(seed.id)).toThrowError(/checklist incomplete/);

        for (const field of ['definition', 'includes', 'excludes', 'examples', 'source']) {
            editChecklistField(seed.id, field, { value: `${field} 内容`, sources: ['turn:a1'] });
        }
        expect(validateCrystal(seed.id).ready).toBe(true);

        // conflict flag blocks
        editChecklistField(seed.id, 'source', { conflict: true });
        expect(() => confirmFormal(seed.id)).toThrowError(/checklist incomplete/);
        editChecklistField(seed.id, 'source', { conflict: false });

        const formal = confirmFormal(seed.id);
        expect(formal.id).toBe(seed.id); // 原地升级
        expect(formal.stage).toBe('formal');
        expect(formal.slot).toBeNull(); // 槽位自动释放
        expect(activeSeeds()).toHaveLength(0);
    });

    it('cancel: nucleus → backpack, no re-nag without new material', () => {
        for (let i = 1; i <= THRESHOLDS.nucleus.count; i++) recordTermOccurrences(['取消词'], occ(i), noop);
        const crystal = db.crystalGet(db.crystalGetTerm(termId('取消词'))!.crystal_id!)!;
        const after = cancelCrystallization(crystal.id);
        expect(after.dormant).toBe(1);
        expect(after.notified).toBe(1);
        // Its term reappearing wakes it and re-allows reminders.
        const events: string[] = [];
        recordTermOccurrences(['取消词'], occ(99, { thread: 'th9', day: '2026-08-21' }), t => events.push(t));
        const woken = db.crystalGet(crystal.id)!;
        expect(woken.dormant).toBe(0);
        expect(woken.notified).toBe(0);
        expect(events).toContain('crystal_woken');
    });

    it('related crystals are a computed material overlap, not a claim', () => {
        const a = createSeed('甲', { threadId: 't1', anchorIds: ['x1', 'x2'] });
        const b = createSeed('乙', { threadId: 't1', anchorIds: ['x2', 'x3'] });
        const c = createSeed('丙', { threadId: 't1', anchorIds: ['z9'] });
        const relA = relatedCrystals(a.id);
        expect(relA.map(r => r.id)).toEqual([b.id]);
        expect(relA[0].shared).toBe(1);
        expect(relatedCrystals(c.id)).toEqual([]);
    });

    it('validateChecklist rejects missing type outright', () => {
        expect(validateChecklist(null, {}).ready).toBe(false);
        expect(validateChecklist(null, {}).missing).toContain('type');
    });
});
