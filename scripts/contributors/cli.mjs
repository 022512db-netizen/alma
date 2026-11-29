#!/usr/bin/env node
// Alma's contributors wall: the people yetone/alma's history credits
// (credits.mjs), written into the docs.
//
//   node scripts/contributors/cli.mjs
//
// reads every released commit (a commit goes out in the first v* tag at or
// after it) and writes
//   - scripts/contributors/contributors.json: the people, and what was read
//     from GitHub (issue authors, X accounts) so a run without a token keeps
//     them;
//   - website/docs-src/contributors.md and website/docs-src/zh/contributors.md:
//     the wall in each language.
// The docs are built from those files, without git, so run this and commit
// its output whenever the wall should catch up (each release does).
//
// Beside what the commits themselves say, contributors-credits.txt names
// the reporter of a fix whose commit doesn't ("<sha> <name> on <platform>"),
// each line tied to a real commit and the public thread the report came
// from. The issue and PR authors a subject's "(#N)" names are asked of
// GitHub with GH_TOKEN, GITHUB_TOKEN or `gh auth token`. An X credit links
// to x.com, with its picture, only when the handle is in contributors-x.txt.
// Names in contributors-exclude.txt are never given; contributors-same.txt
// joins the names one account is credited under. No email is ever written.
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync, renameSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { credit, commitRefs, logins, wall, renderWall, checkedX, refKey } from "./credits.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..", "..");
const warn = (m) => process.stderr.write(`contributors: ${m}\n`);

const SEP = "\x1f", END = "\x1e";
export function log(args, cwd = root) {
  const out = execFileSync("git", ["log", `--format=%H${SEP}%P${SEP}%an${SEP}%ae${SEP}%s${SEP}%(trailers:key=Co-authored-by,valueonly,separator=%x1d)${SEP}%D${SEP}%ct${SEP}%b${END}`, ...args], { cwd, encoding: "utf8", maxBuffer: 1 << 30 });
  return out.split(END).map((r) => r.replace(/^\n/, "")).filter(Boolean).map((r) => {
    const [sha, parents, author, email, subject, co, refs, time, body] = r.split(SEP);
    return {
      sha, author, email, subject, body: body || "", time: Number(time) || 0,
      parents: parents.trim() ? parents.trim().split(" ").length : 0,
      // the address only tells an agent from a person; it is never written out
      coauthors: (co || "").split("\x1d").map((s) => s.trim()).filter(Boolean).map((s) => {
        const m = s.match(/^(.*?)\s*<([^>]*)>$/);
        return m ? { name: m[1].trim(), email: m[2].trim() } : { name: s, email: "" };
      }),
      tags: (refs || "").split(", ").map((s) => s.replace(/^tag: /, "")).filter((t) => /^v\d+\.\d+\.\d+$/.test(t)),
    };
  });
}

const lines = (file) => {
  try { return readFileSync(join(here, file), "utf8").split("\n").map((l) => l.replace(/#.*/, "").trim()).filter(Boolean); } catch { return []; }
};

// contributors-credits.txt: sha → the "Reported by …" sentences to read
// beside that commit's body
export function backfill(text) {
  const out = new Map();
  for (const l of String(text || "").split("\n").map((x) => x.replace(/#.*/, "").trim()).filter(Boolean)) {
    const m = l.match(/^([0-9a-f]{7,40})\s+(\S.*?)\s+on\s+(X|Discord|GitHub|V2EX|Telegram|WeChat)$/i);
    if (!m) { warn(`contributors-credits.txt: "${l}" is not "<sha> <name> on <platform>"; left out`); continue; }
    const k = m[1].toLowerCase();
    out.set(k, [...(out.get(k) || []), `Reported by ${m[2]} on ${m[3]}.`]);
  }
  return out;
}

export function same(text) {
  const out = {};
  for (const l of String(text || "").split("\n")) {
    const names = l.replace(/#.*/, "").trim().split(/\s+/).filter(Boolean);
    if (names.length < 2) continue;
    for (const n of names) if (!Object.hasOwn(out, n.toLowerCase())) out[n.toLowerCase()] = names[0];
  }
  return out;
}

function token() {
  if (process.env.GH_TOKEN) return process.env.GH_TOKEN;
  if (process.env.GITHUB_TOKEN) return process.env.GITHUB_TOKEN;
  try { return execFileSync("gh", ["auth", "token"], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim(); } catch { return ""; }
}

async function graphql(tok, query) {
  const res = await fetch("https://api.github.com/graphql", {
    method: "POST",
    headers: { Authorization: `bearer ${tok}`, "Content-Type": "application/json", "User-Agent": "alma-contributors" },
    body: JSON.stringify({ query }),
    signal: AbortSignal.timeout(30000),
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const body = await res.json();
  if (!body || !body.data) throw new Error(JSON.stringify((body && body.errors) || body).slice(0, 300));
  return body.data;
}

// "repo#n" → login (a bot's with "[bot]"), "" for none; refs not answered
// are left out, and asked again next run
async function authors(refs, known, tok) {
  const got = { ...known };
  const want = new Map();
  for (const r of refs) if (!(refKey(r) in got)) want.set(refKey(r), r);
  if (!want.size) return got;
  if (!tok) { warn(`no GitHub token: ${want.size} issue authors left out`); return got; }
  const byRepo = new Map();
  for (const r of want.values()) (byRepo.get(r.repo) || byRepo.set(r.repo, []).get(r.repo)).push(r.n);
  for (const [repo, ns] of byRepo) {
    const [owner, name] = repo.split("/");
    for (let i = 0; i < ns.length; i += 100) {
      const chunk = ns.slice(i, i + 100);
      const who = "author { login __typename }";
      const q = `query { repository(owner: ${JSON.stringify(owner)}, name: ${JSON.stringify(name)}) { ${chunk.map((n) => `i${n}: issueOrPullRequest(number: ${n}) { ... on Issue { ${who} } ... on PullRequest { ${who} } }`).join(" ")} } }`;
      try {
        const data = (await graphql(tok, q)).repository;
        for (const n of chunk) {
          const item = data[`i${n}`];
          if (item === undefined) continue;
          const a = item && item.author;
          got[`${repo}#${n}`] = a ? (a.__typename === "Bot" ? `${a.login}[bot]` : a.login) : "";
        }
      } catch (e) {
        // a number that is no issue here fails the whole query: ask one by one
        for (const n of chunk) {
          try {
            const data = (await graphql(tok, `query { repository(owner: ${JSON.stringify(owner)}, name: ${JSON.stringify(name)}) { i: issueOrPullRequest(number: ${n}) { ... on Issue { ${who} } ... on PullRequest { ${who} } } } }`)).repository;
            const a = data.i && data.i.author;
            got[`${repo}#${n}`] = a ? (a.__typename === "Bot" ? `${a.login}[bot]` : a.login) : "";
          } catch { got[`${repo}#${n}`] = ""; }
        }
      }
    }
  }
  return got;
}

const X_LINK = /^https?:\/\/(?:www\.|mobile\.)?(?:x|twitter)\.com\/@?([A-Za-z0-9_]{1,15})\/?(?:[?#].*)?$/i;

// GitHub login → the X handle(s) its public profile names
async function xAccounts(users, known, tok) {
  const got = {};
  const list = [...new Set(users.filter((l) => /^[A-Za-z0-9-]{1,39}$/.test(l)))];
  if (!list.length) return got;
  if (!tok) { for (const l of list) if (known[l]) got[l] = known[l]; return got; }
  for (let i = 0; i < list.length; i += 100) {
    const chunk = list.slice(i, i + 100);
    try {
      const data = await graphql(tok, `query { ${chunk.map((l, j) => `u${j}: user(login: ${JSON.stringify(l)}) { login twitterUsername socialAccounts(first: 20) { nodes { url } } }`).join(" ")} }`);
      chunk.forEach((l, j) => {
        const u = data[`u${j}`];
        if (!u || String(u.login).toLowerCase() !== l.toLowerCase()) return;
        const hs = [];
        for (const h of [u.twitterUsername, ...((u.socialAccounts && u.socialAccounts.nodes) || []).map((n) => (String(n && n.url).match(X_LINK) || [])[1])]) {
          if (h && !hs.some((k) => k.toLowerCase() === String(h).toLowerCase())) hs.push(String(h));
        }
        if (hs.length) got[l] = hs.length === 1 ? hs[0] : hs;
      });
    } catch (e) {
      warn(`X accounts not read (${e.message})`);
      for (const l of chunk) if (known[l]) got[l] = known[l];
    }
  }
  return got;
}

const PAGE = {
  en: {
    title: "Contributors",
    intro: "Alma is shaped by the people who use it. Everyone here reported a bug, asked for a feature or sent code that went into a release, on X, Discord or GitHub. Each line is the change it led to, with the release it shipped in.",
    how: "Tell us what's wrong or what you'd like, on [X](https://x.com/magpie_router), [Discord](https://discord.gg/h5brCvjVDM) or [GitHub](https://github.com/yetone/alma-releases/issues). When it ships, you're on this wall.",
  },
  zh: {
    title: "贡献者",
    intro: "Alma 是用它的人一起做出来的。这里的每个人都在 X、Discord 或 GitHub 上报过 bug、提过需求或送过代码，并且已经做进了发布的版本。每一行是因此而来的改动，以及它上线的版本。",
    how: "有问题或想法，可以在 [X](https://x.com/magpie_router)、[Discord](https://discord.gg/h5brCvjVDM) 或 [GitHub](https://github.com/yetone/alma-releases/issues) 告诉我们。做出来上线后，你就会出现在这面墙上。",
  },
};

// The wall's look, on VitePress's own colours: the docs have no theme
// folder, and these rules only reach this page's list
const STYLE = `.cw-page .table-wrap { overflow-x: auto; border: 1px solid var(--vp-c-divider); border-radius: 12px; margin: 24px 0 20px; }
.cw-page table.cw { display: table; width: 100%; table-layout: fixed; border-collapse: collapse; margin: 0; }
.cw-page .cw .cw-c1 { width: 13em; }
@media (max-width: 600px) { .cw-page .cw .cw-c1 { width: 9.5em; } }
.cw-page .cw-part { content-visibility: auto; contain-intrinsic-size: auto var(--h, 4000px); }
@media (max-width: 600px) { .cw-page .cw-part { contain-intrinsic-size: auto calc(var(--h, 4000px) * 1.9); } }
.cw-page .cw tr { background: transparent; border-top: 0; scroll-margin-top: 90px; }
.cw-page .cw th, .cw-page .cw td { border: 0; border-bottom: 1px solid var(--vp-c-divider); padding: 10px 14px; vertical-align: top; white-space: normal; overflow-wrap: anywhere; font-size: 14px; line-height: 1.6; }
.cw-page .cw th { font-size: 13px; font-weight: 500; color: var(--vp-c-text-2); background: var(--vp-c-bg-soft); }
.cw-page .cw-part:last-child .cw tr:last-child td { border-bottom: 0; }
.cw-page .cw ul { margin: 0; padding: 0; list-style: none; }
.cw-page .cw li { margin: 0 0 4px; }
.cw-page .cw li + li { margin-top: 0; }
.cw-page .cw li a { text-decoration: none; margin-right: 6px; }
.cw-page .cw li code { font-size: 12px; color: var(--vp-c-text-3); background: none; padding: 0; }
.cw-page .cw li a:hover code { color: var(--vp-c-brand-1); }
.cw-page .cw details { margin: 4px 0 0; padding: 0; border: 0; background: none; }
.cw-page .cw details summary { cursor: pointer; color: var(--vp-c-text-2); font-size: 13px; }
.cw-page .cw details ul { margin-top: 4px; }
.cw-page .cw-via { color: var(--vp-c-text-3); font-size: 12px; font-weight: 400; }
.cw-page .cw-who { display: flex; align-items: flex-start; gap: 8px; min-width: 0; }
.cw-page .cw-who > div { min-width: 0; line-height: 1.4; }
.cw-page .cw-who b { font-weight: 600; }
.cw-page .cw-who a { color: var(--vp-c-text-1); text-decoration: none; }
.cw-page .cw-who a:hover { color: var(--vp-c-brand-1); }
.cw-page .cw-av { flex: none; width: 24px; height: 24px; border-radius: 50%; background: var(--vp-c-bg-soft); box-shadow: inset 0 0 0 1px var(--vp-c-divider); display: inline-grid; place-items: center; font-size: 11px; font-weight: 600; color: var(--vp-c-text-3); object-fit: cover; margin: 0; }
.cw-page img.cw-av { box-shadow: 0 0 0 1px var(--vp-c-divider); }
.cw-page .cw tr:target > td { background: var(--vp-c-bg-soft); }`;

export function page(data, lang) {
  const w = PAGE[lang];
  // the finder needs a script the docs don't have; the list is whole
  const table = renderWall(data, lang).replace(/^<div class="cw-find"[^]*?<\/div>/, "");
  return `---
title: ${w.title}
outline: false
aside: false
---

<!-- Written by scripts/contributors/cli.mjs; edit that, not this file. -->

# ${w.title}

${w.intro}

${w.how}

<div class="cw-page" v-pre>

${table}

</div>

<style>
${STYLE}
</style>
`;
}

async function main() {
  const jsonFile = join(here, "contributors.json");
  let before = {};
  try { before = JSON.parse(readFileSync(jsonFile, "utf8")); } catch {}
  const commits = log(["--topo-order", "--reverse", "--decorate-refs=refs/tags/v*", "HEAD"]);
  let pending = [];
  for (const c of commits) {
    pending.push(c);
    if (c.tags.length) {
      const v = c.tags.map((t) => t.slice(1)).sort((a, b) => a.localeCompare(b, "en", { numeric: true }))[0];
      for (const p of pending) p.v = v;
      pending = [];
    }
  }
  const extra = backfill(readFileSync(join(here, "contributors-credits.txt"), "utf8"));
  for (const [k, said] of extra) {
    const c = commits.find((x) => x.sha.startsWith(k));
    if (!c) { warn(`contributors-credits.txt: no commit ${k}; left out`); continue; }
    c.body = `${c.body}\n\n${said.join("\n\n")}`;
  }
  const released = commits.filter((c) => c.v && c.parents < 2);
  const tok = token();
  const issueAuthors = await authors(released.flatMap(commitRefs), before.issueAuthors || {}, tok);
  const exclude = lines("contributors-exclude.txt");
  const sm = same(lines("contributors-same.txt").join("\n"));
  const credited = logins(credit(released, { issueAuthors, exclude, same: sm }));
  const x = await xAccounts(credited, before.xAccounts || {}, tok);
  const checked = checkedX(lines("contributors-x.txt").join("\n"));
  const times = {};
  for (const c of commits) for (const t of c.tags) if (!(t.slice(1) in times)) times[t.slice(1)] = c.time;
  const people = wall(released, { issueAuthors, exclude, xAccounts: x, checkedX: checked, times, same: sm });
  const data = { head: commits.length ? commits.at(-1).sha : "", issueAuthors, xAccounts: x, people };
  const put = (file, text) => { writeFileSync(file + ".tmp", text); renameSync(file + ".tmp", file); };
  put(jsonFile, JSON.stringify(data, null, 1) + "\n");
  put(join(root, "website", "docs-src", "contributors.md"), page(data, "en"));
  put(join(root, "website", "docs-src", "zh", "contributors.md"), page(data, "zh"));
  warn(`${people.length} people over ${released.length} released commits`);
}

if (import.meta.url === pathToFileURL(process.argv[1] || "").href) {
  main().catch((e) => { warn(e.stack || e.message); process.exit(1); });
}
