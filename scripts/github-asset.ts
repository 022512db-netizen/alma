import * as https from 'https';

// github.com/<owner>/<repo>/releases/download/<tag>/<name> sometimes answers
// every request with a 504 for minutes or hours, for some repos only, while
// the REST API still serves the same asset. The download scripts retry the
// web URL first, then switch to the API.

const RELEASE_URL = /^https:\/\/github\.com\/([^/]+)\/([^/]+)\/releases\/download\/([^/]+)\/([^/?#]+)$/;

/** Request options for urlStr: the API needs a User-Agent, Accept: octet-stream
 *  for the asset's bytes, and takes CI's token (ALMA_DL_TOKEN) so the
 *  runners' shared IPs don't run into the anonymous rate limit. Other hosts,
 *  the CDN a redirect leads to included, get nothing. */
export function githubRequestOptions(urlStr: string): https.RequestOptions {
    if (new URL(urlStr).hostname !== 'api.github.com') return {};
    const headers: Record<string, string> = { 'user-agent': 'alma-build', accept: 'application/octet-stream' };
    const token = process.env.ALMA_DL_TOKEN;
    if (token) headers.authorization = `Bearer ${token}`;
    return { headers };
}

function getJson(urlStr: string): Promise<{ assets?: { name: string; url: string }[] }> {
    const opts = githubRequestOptions(urlStr);
    opts.headers = { ...opts.headers, accept: 'application/vnd.github+json' };
    return new Promise((resolve, reject) => {
        https
            .get(urlStr, opts, res => {
                let body = '';
                res.setEncoding('utf8');
                res.on('data', c => (body += c));
                res.on('end', () => {
                    if (res.statusCode !== 200) return reject(new Error(`${urlStr}: ${res.statusCode}`));
                    try {
                        resolve(JSON.parse(body));
                    } catch (e) {
                        reject(e);
                    }
                });
            })
            .on('error', reject);
    });
}

/** The API URL of the asset a github.com release-download URL names, or null
 *  when url is not one or the release has no such asset. */
export async function githubApiAssetUrl(url: string): Promise<string | null> {
    const m = RELEASE_URL.exec(url);
    if (!m) return null;
    const [, owner, repo, tag, name] = m;
    const release = await getJson(`https://api.github.com/repos/${owner}/${repo}/releases/tags/${tag}`);
    return release.assets?.find(a => a.name === decodeURIComponent(name))?.url ?? null;
}

/** Runs download(url) up to `attempts` times, waiting longer each time; from
 *  the third attempt on, a github.com release URL is swapped for the API's. */
export async function downloadWithRetry(url: string, download: (url: string) => Promise<void>, attempts = 8): Promise<void> {
    let src = url;
    for (let attempt = 1; ; attempt++) {
        try {
            await download(src);
            return;
        } catch (err) {
            if (attempt >= attempts) throw err;
            console.warn(`Download failed (attempt ${attempt}/${attempts}): ${err instanceof Error ? err.message : err} — retrying...`);
            if (attempt >= 2 && src === url) {
                const alt = await githubApiAssetUrl(url).catch(() => null);
                if (alt) {
                    console.warn(`Switching to the GitHub API for ${url}`);
                    src = alt;
                }
            }
            await new Promise(resolve => setTimeout(resolve, Math.min(attempt * 5000, 30000)));
        }
    }
}
