#!/usr/bin/env npx tsx

/**
 * Verify a published (or about-to-be-published) release: every file a
 * `latest*.yml` feed advertises must actually exist, with the size the feed
 * claims.
 *
 * Two modes:
 *
 *   Remote (default) — check the public update host, i.e. exactly what the
 *   website and the in-app updater will hit:
 *
 *     pnpm verify:release
 *     pnpm verify:release -- --version 0.4.231
 *
 *   Local — check a staged `dist-electron/` before uploading, so a publish job
 *   cannot advertise a file it never produced:
 *
 *     pnpm verify:release -- --local-dir dist-electron
 *
 * Exits 1 on any failure, so it can gate a workflow step.
 */

import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { parseReleaseFeed, summarize, verifyLocalArtifacts, verifyRemoteArtifacts, type ArtifactCheckResult, type ReleaseFeed } from '../electron/release-feed';

interface Options {
    baseUrl: string;
    feeds: string[];
    localDir: string | null;
    expectedVersion: string | null;
    timeoutMs: number;
    concurrency: number;
}

const DEFAULT_FEEDS = ['latest.yml', 'latest-mac.yml', 'latest-linux.yml'];
const DEFAULT_BASE_URL = 'https://updates.alma.now';

function parseArgs(argv: string[]): Options {
    const options: Options = {
        baseUrl: DEFAULT_BASE_URL,
        feeds: DEFAULT_FEEDS,
        localDir: null,
        expectedVersion: null,
        timeoutMs: 15_000,
        concurrency: 4,
    };

    for (let i = 0; i < argv.length; i++) {
        const arg = argv[i];
        const value = () => {
            const next = argv[++i];
            if (next === undefined) throw new Error(`${arg} needs a value`);
            return next;
        };
        switch (arg) {
            case '--base':
                options.baseUrl = value();
                break;
            case '--feeds':
                options.feeds = value()
                    .split(',')
                    .map(feed => feed.trim())
                    .filter(Boolean);
                break;
            case '--local-dir':
                options.localDir = value();
                break;
            case '--version':
                options.expectedVersion = value().replace(/^v/, '');
                break;
            case '--timeout':
                options.timeoutMs = Number(value());
                break;
            case '--concurrency':
                options.concurrency = Number(value());
                break;
            case '-h':
            case '--help':
                console.log(
                    [
                        'Usage: pnpm verify:release [options]',
                        '',
                        '  --base <url>        Update host (default ' + DEFAULT_BASE_URL + ')',
                        '  --feeds <list>      Comma-separated feed files (default ' + DEFAULT_FEEDS.join(',') + ')',
                        '  --local-dir <dir>   Verify files in a staged build dir instead of the network',
                        '  --version <v>       Fail unless every feed reports this version',
                        '  --timeout <ms>      Per-request timeout (default 15000)',
                        '  --concurrency <n>   Parallel checks (default 4)',
                        '',
                        'Exit code 1 means at least one promised file is missing or the wrong size.',
                    ].join('\n')
                );
                process.exit(0);
                break;
            default:
                throw new Error(`unknown argument: ${arg}`);
        }
    }

    return options;
}

function stagedSizes(dir: string): Map<string, number> {
    const sizes = new Map<string, number>();
    for (const name of readdirSync(dir)) {
        const path = join(dir, name);
        const stat = statSync(path);
        if (stat.isFile()) sizes.set(name, stat.size);
    }
    return sizes;
}

function formatBytes(bytes: number | null): string {
    if (bytes === null) return '?';
    return `${bytes.toLocaleString('en-US')} B`;
}

function printResults(feedName: string, feed: ReleaseFeed, results: ArtifactCheckResult[], versionOk: boolean): void {
    const versionText = feed.version ?? 'unknown';
    console.log(`\n${feedName}  (version ${versionText}${versionOk ? '' : '  ← UNEXPECTED'})`);
    for (const result of results) {
        const mark = result.ok ? '✓' : '✗';
        const detail = result.ok ? formatBytes(result.size) : result.problem;
        console.log(`  ${mark} ${result.url}  ${detail}`);
    }
}

async function main(): Promise<number> {
    let options: Options;
    try {
        options = parseArgs(process.argv.slice(2));
    } catch (error) {
        console.error(error instanceof Error ? error.message : String(error));
        return 1;
    }

    const feeds = options.feeds;
    const failures: string[] = [];
    let checked = 0;

    for (const feedName of feeds) {
        let text: string;
        try {
            if (options.localDir) {
                text = readFileSync(join(options.localDir, feedName), 'utf-8');
            } else {
                const response = await fetch(`${options.baseUrl.replace(/\/+$/, '')}/${feedName}`, {
                    signal: AbortSignal.timeout(options.timeoutMs),
                });
                if (!response.ok) {
                    failures.push(`${feedName}: HTTP ${response.status} from ${options.baseUrl}`);
                    console.log(`\n${feedName}  ✗ HTTP ${response.status}`);
                    continue;
                }
                text = await response.text();
            }
        } catch (error) {
            // A missing feed is not a failure by itself: mac/linux feeds only
            // exist once that platform has published for the first time.
            const message = error instanceof Error ? error.message : String(error);
            console.log(`\n${feedName}  skipped (${message})`);
            continue;
        }

        const feed = parseReleaseFeed(text);
        const versionOk = options.expectedVersion === null || feed.version === options.expectedVersion;
        if (!versionOk) {
            failures.push(`${feedName}: reports version ${feed.version ?? 'unknown'}, expected ${options.expectedVersion}`);
        }

        const results = options.localDir
            ? verifyLocalArtifacts(feed, stagedSizes(options.localDir))
            : await verifyRemoteArtifacts(feed, {
                  baseUrl: options.baseUrl,
                  timeoutMs: options.timeoutMs,
                  concurrency: options.concurrency,
              });

        checked += results.length;
        printResults(feedName, feed, results, versionOk);

        const summary = summarize(results);
        for (const failure of summary.failures) {
            failures.push(`${feedName}: ${failure.url} — ${failure.problem}`);
        }
        if (feed.artifacts.length === 0) {
            failures.push(`${feedName}: feed lists no artifacts`);
        }
    }

    console.log(
        `\n${checked} artifact(s) checked against ${options.localDir ?? options.baseUrl}: ` +
            (failures.length === 0 ? 'all present and the right size ✓' : `${failures.length} problem(s) ✗`)
    );
    for (const failure of failures) console.error(`  - ${failure}`);
    return failures.length === 0 ? 0 : 1;
}

main()
    .then(code => process.exit(code))
    .catch(error => {
        console.error(error instanceof Error ? error.stack : String(error));
        process.exit(1);
    });
