// Golden generator for the Go port of croner (package croner).
//
// Run from the repo root after `pnpm install` so that `croner` resolves:
//   node server-go/internal/cron/croner/testdata/gen.mjs > server-go/internal/cron/croner/testdata/golden.json
//
// Each case constructs the job exactly as electron/services/cronService.ts
// does — new Cron(pattern, { protect: true, timezone }, fn) — so a thrown
// constructor error (invalid pattern, invalid timezone) is recorded as `err`.
// Otherwise, from each start instant, nextRun() is chained RUNS times and
// the results are recorded as ISO strings (null when croner returns null).
// `sys` is the process time zone (process.env.TZ) the case ran under; it
// matters when `tz` is "" (croner's local mode) and for once-patterns.
import { Cron } from 'croner';

const RUNS = 4;
const out = { croner: '10.0.1', runs: RUNS, cases: [] };

function setSys(tz) {
    process.env.TZ = tz;
}

function construct(p, tz) {
    const opts = { protect: true };
    if (tz) opts.timezone = tz;
    const job = new Cron(p, opts, () => {});
    return job;
}

function record(p, tz, sys, starts, runs = RUNS) {
    setSys(sys);
    const c = { p, tz, sys };
    let job;
    try {
        job = construct(p, tz);
    } catch (e) {
        c.err = e instanceof Error ? e.message : String(e);
        out.cases.push(c);
        return;
    }
    try {
        c.from = [];
        for (const s of starts) {
            const seq = [];
            let d = new Date(s);
            for (let i = 0; i < runs; i++) {
                let n;
                try {
                    n = job.nextRun(d);
                } catch (e) {
                    seq.push('throw:' + (e instanceof Error ? e.message : String(e)));
                    break;
                }
                if (!n) {
                    seq.push(null);
                    break;
                }
                seq.push(n.toISOString());
                d = n;
            }
            c.from.push({ at: s, next: seq });
        }
    } finally {
        job.stop();
    }
    out.cases.push(c);
}

// ---------------------------------------------------------------- patterns
const broad = [
    // used by Alma tests
    '0 9 * * 1', '0 0 1 1 *', '0 3 * * *',
    // basics
    '* * * * *', '*/5 * * * *', '0 * * * *', '15,45 * * * *', '0 0 * * *', '0 12 * * MON-FRI',
    '30 8 * * 1-5', '0 0 1 * *', '0 0 15 * *', '0 0 31 * *', '0 0 30 * *', '0 0 29 2 *', '0 0 28 2 *',
    '0 0 1 */3 *', '0 0 1 1,7 *', '5-10 * * * *', '0-59/20 * * * *', '10-50/15 * * * *', '0 1-23/2 * * *',
    '0 0 */5 * *', '0 0 1-10/3 * *', '0 0 * * 0', '0 0 * * 7', '0 0 * * 0,7', '0 0 * * 5-7', '0 0 * * 6-7',
    '0 0 * * */2', '0 0 * * 1-5/2', '0 0 * * SUN', '0 0 * * sun', '0 0 * * Mon,Wed,Fri', '0 0 * * MON-SUN',
    '0 0 * * FRI-SUN', '0 0 1 JAN *', '0 0 1 jan-mar *', '0 0 1 Dec *', '0 0 1 JAN,JUL *', '0 0 1 feb-apr/2 *',
    // dom/dow combinations (OR by default)
    '0 0 13 * 5', '0 0 1,15 * 1', '0 0 1-7 * 1', '0 0 * 2 1', '0 0 29 2 1',
    // L / W / # / ?
    '0 0 L * *', '0 23 L * *', '0 0 L 2 *', '0 0 LW * *', '0 0 lw * *', '0 0 15W * *', '0 0 1W * *',
    '0 0 31W * *', '0 0 30W * *', '0 0 1W,15W * *', '0 0 5,L * *', '0 0 L * 5', '0 0 * * 5L', '0 0 * * FRIL',
    '0 0 * * 5l', '0 0 * * 1#1', '0 0 * * MON#2', '0 0 * * 0#5', '0 0 * * 1#1,5#3', '0 0 * * 1#', '0 0 * * 1-5#2',
    '0 0 * * 1-5L', '0 0 * * */2#1', '0 0 ? * MON', '0 0 1 * ?', '0 0 ? * ?', '0 0 ? * *', '0 0 * * ?', '? ? ? ? ?',
    '0 0 1 * +MON', '0 0 1-7 * +1', '0 0 13 * +5', '0 0 L * +5', '0 0 15W * 1',
    // seconds (6 fields) and year (7 fields)
    '*/10 * * * * *', '30 * * * * *', '0 */2 * * * *', '15,45 30 * * * *', '0 0 12 * * *', '0 0 0 1 1 *',
    '0 0 0 1 1 * 2027', '0 0 0 * * * 2028', '0 0 12 1 * * 2026-2030', '0 0 12 1 1 * 2026-2034/3',
    '0 0 0 29 2 * 2028,2032', '0 0 0 1 1 * 2025', '0 0 0 1 1 * *', '0 0 0 1 1 * ?', '0 0 0 L 2 ? 2100',
    '0 0 0 1 1 * 9999', '0 0 0 1 1 * 2026-9999/1000',
    // nicknames
    '@yearly', '@annually', '@monthly', '@weekly', '@daily', '@midnight', '@hourly', ' @daily ', '@DAILY', '@Hourly',
    // odd but accepted
    '5*-10 * * * *', '*/5* * * * *', '0 0 1,1,1 * *', '1,* * * * *', '0 0 * * 1,*', '  0   0  *  *  *  ',
    '0\t0\t*\t*\t*', '0 0 0 * * 0 *', '00 09 * * 01', '0 0 1-31 * *', '0 0 * 1-12 *',
    '0 0 30 2 *', '0 0 31 4,6,9,11 *', '0 0 31 2 1', '0 0 1 1 * 2020',
];

// DST-sensitive patterns, run in every zone. (Zones whose rules changed in
// recent tzdata releases, e.g. America/Havana in 2026, are left out: Node's
// ICU and the OS zoneinfo Go reads may disagree on them.)
const dst = [
    '*/15 * * * *', '30 1 * * *', '30 2 * * *', '0 2 * * *', '45 2 * * *', '15 3 * * *', '0 * * * *',
    '0 0 * * *', '59 23 * * *', '*/20 * * * * *', '0 1,2,3 * * *', '30 0 * * *', '0 0 1 * *', '@hourly',
    '0 9 * * 1', '0 3 * * *',
];

const zones = [
    'UTC', 'America/New_York', 'Europe/London', 'Australia/Lord_Howe', 'Asia/Kolkata', 'Pacific/Chatham',
    'America/Sao_Paulo', 'Asia/Kathmandu', 'Asia/Tokyo', 'America/Santiago',
];

// Transition instants (UTC) per zone; starts are taken around them.
const transitions = {
    UTC: ['2026-03-08T07:00:00Z'],
    'America/New_York': ['2026-03-08T07:00:00Z', '2026-11-01T06:00:00Z'],
    'Europe/London': ['2026-03-29T01:00:00Z', '2026-10-25T01:00:00Z'],
    'Australia/Lord_Howe': ['2026-04-04T15:00:00Z', '2026-10-03T15:30:00Z'],
    'Asia/Kolkata': ['2026-03-08T07:00:00Z'],
    'Pacific/Chatham': ['2026-04-04T14:00:00Z', '2026-09-26T14:00:00Z'],
    'America/Sao_Paulo': ['2018-11-04T03:00:00Z', '2019-02-17T02:00:00Z'],
    'Asia/Kathmandu': ['1986-01-01T00:00:00Z'],
    'Asia/Tokyo': ['2026-09-12T16:04:27Z'],
    'America/Santiago': ['2026-04-05T03:00:00Z', '2026-09-06T04:00:00Z'],
};

const broadStarts = ['2024-02-28T12:34:56.789Z', '2025-12-31T23:59:59Z', '2027-07-15T03:00:00Z'];

function around(iso) {
    const t = Date.parse(iso);
    return [new Date(t - 2.5 * 3600e3).toISOString(), new Date(t - 26 * 3600e3 + 1234).toISOString()];
}

for (const p of broad) {
    record(p, 'UTC', 'UTC', broadStarts);
    record(p, 'America/New_York', 'UTC', broadStarts.slice(0, 2));
}
for (const tz of zones) {
    const starts = transitions[tz].flatMap(around);
    for (const p of dst) record(p, tz, 'UTC', starts);
}
// Local mode (no timezone option): the process zone decides.
for (const sys of ['America/New_York', 'Australia/Lord_Howe', 'Europe/London', 'America/Sao_Paulo']) {
    const starts = transitions[sys].flatMap(around);
    for (const p of dst) record(p, '', sys, starts);
}
// A few broad patterns in local mode too.
for (const p of ['0 9 * * 1', '0 0 L * *', '0 0 * * 5L', '@weekly', '0 0 0 1 1 * 2027']) {
    record(p, '', 'Asia/Tokyo', broadStarts);
}

// Once-patterns: a string containing ':' after index 0 is a one-shot date.
const once = [
    '2030-01-01T10:00:00', '2030-01-01T10:00:00Z', '2030-06-15T12:30:00+02:00', '2030-06-15T12:30:00-05:30',
    '2030-01-01T10:00:00.250Z', '2030-01-01T10:00', '2030-01-01 10:00:00', '2030-01-01T10:00:00.5',
    '2026-03-08T02:30:00', '2026-11-01T01:30:00', '2020-01-01T00:00:00Z', 'garbage:', 'x:y', '10:00',
    '2030-13-01T10:00:00', '2030-02-30T10:00:00', '2030-01-01T24:00:00', '2030-01-01T25:00:00',
    '+002030-01-01T10:00:00', '2030-01-01t10:00:00', '2030-01-01T10:00:00z', '2030-01-01T10:00:00+0200',
    '2030-01-01T10:00:60', '2030-1-1T10:00:00', '2030-01-01T10:00:00 ', ' 2030-01-01T10:00:00',
];
const onceStarts = ['2026-01-01T00:00:00Z', '2030-01-01T09:59:59.999Z', '2030-06-15T10:29:59.500Z'];
for (const p of once) {
    record(p, 'UTC', 'UTC', onceStarts);
    record(p, 'America/New_York', 'UTC', onceStarts);
    record(p, '', 'America/New_York', onceStarts);
    record(p, 'Nope/Zone', 'UTC', onceStarts);
}

// Rejections (and some edge acceptances) — checked for message parity.
const invalid = [
    '', ' ', 'garbage', '* * * *', '* * * * * * * *', '60 * * * *', '* 24 * * *', '* * 0 * *', '* * 32 * *',
    '* * * 0 *', '* * * 13 *', '* * * * 8', '* * * * -1', '5-1 * * * *', '*/0 * * * *', '*/61 * * * *',
    '*/60 * * * *', '0 0 */32 * *', '0 0 * * */8', '0 0 * * */7', '1-2-3 * * * *', '1/2 * * * *', '/2 * * * *',
    '1-5/0 * * * *', 'a-5/2 * * * *', '1-5/2/3 * * * *', '-5 * * * *', '5- * * * *', '1, * * * *', ',1 * * * *',
    '* * * * MON-', 'L * * * *', '0 0 L-2 * *', '0 0 W * *', '0 0 1-5W * *', '0 0 */2W * *', '0 0 1W-5 * *',
    '0 0 0W * *', '0 0 32W * *', '0 0 * * 1W', '0 0 * * 1#6', '0 0 * * 1#0', '0 0 * * 1#-1', '0 0 * * 1#2L',
    '0 0 * * L', '0 0 * * #2', '0 0 1#2 * *', '0 0 * JAN#2 *', '0 0 * * +', '0 0 * * ++1', '0 0 * * 1+',
    '0 0 * * MONDAY', '0 0 1 JANUARY *', '0 0 * * mon-xyz', '@reboot', '@REBOOT', '@foo', '@ daily', '@daily 1',
    '0 0 0 1 1 * 0', '0 0 0 1 1 * 10000', '0 0 0 1 1 * */2', '0 0 0 1 1 * 2030-2020', '0 0 0 1 1 * 1-99999',
    '* * * * * 1e3', '0x10 * * * *', '1.5 * * * *', '0 0 * * 0-8', '0 0 ? * 8', '?/5 * * * *', '*/5? * * * *',
    '99999999999999999999 * * * *', '999999999999999999999 * * * *', '0 0 31 2 *', '* * * * * * x',
    '0 0 1 1 * 2020-', 'é * * * *', ' 0 0 * * *', '0　 0 * * *', '0 0 * * 1#1#2', '0 0 * * 1-3#2-3',
    '0 0 * * 7#1', '0 0 * * SUN-7', '0 0 * * MON-SUN#1', '0 0 * * 0-sun', '0 0 */1 * *', '0 0 1-31/31 * *',
    '0 0 1-31/32 * *', '0 0 LW,1 * *', '0 0 L,LW * *', '0 0 L * * *', '0 0 0 L,W * *',
];
for (const p of invalid) record(p, 'UTC', 'UTC', ['2026-01-01T00:00:00Z']);

// Time zone acceptance.
const tzs = [
    'Foo/Bar', 'america/new_york', 'AMERICA/NEW_YORK', 'UTC', 'utc', 'GMT', 'Etc/GMT+5', 'etc/gmt-14', 'US/Eastern',
    'Asia/Calcutta', 'EST', 'EST5EDT', '+05:30', '-08:00', '+0530', 'Local', 'local', 'Europe/Kyiv',
    'America/Argentina/Buenos_Aires', 'america/port-au-prince', 'America/Port_au_Prince', 'Z', 'Etc/UTC',
    'Asia/Ho_Chi_Minh', 'asia/ho_chi_minh', 'America/Indiana/Indianapolis', 'UCT', 'Zulu', 'posixrules',
];
for (const tz of tzs) {
    record('0 9 * * 1', tz, 'UTC', ['2026-01-01T00:00:00Z']);
    record('0 0 * * * *', tz, 'UTC', ['2026-01-01T00:00:00Z'], 2);
}
// Invalid pattern takes precedence over invalid timezone.
record('61 * * * *', 'Foo/Bar', 'UTC', ['2026-01-01T00:00:00Z']);

// Stack-depth calibration: croner's CronDate.recurse recurses once per
// month (or so) it skips, so a pattern that never matches overflows V8's
// stack when started far enough from the year-3000 cutoff. For each probe
// pattern, record the latest start year (Jan 1, UTC) whose nextRun throws
// "Maximum call stack size exceeded"; the Go test measures the recursion
// depth of that search. Each probe is run twice (cold and warm JIT).
out.calib = [];
for (const p of ['0 0 31 4,6,9,11 *', '0 0 31 2,4,6,9,11 *', '0 0 31 4 *']) {
    for (const round of [1, 2]) {
        const job = new Cron(p, { timezone: 'UTC' });
        let year = null;
        for (let y = 2999; y >= 1970; y--) {
            try {
                job.nextRun(new Date(Date.UTC(y, 0, 1)));
            } catch (e) {
                year = y;
                break;
            }
        }
        out.calib.push({ p, round, year });
    }
}

process.stdout.write(JSON.stringify(out) + '\n');
