// The contributors wall's credits (credits.mjs, ported from yetone/magpie)
// and the page cli.mjs writes. Every subject here is one from Alma's own
// history, word for word unless it says otherwise.
import test from "node:test";
import assert from "node:assert/strict";
import { parse, platformCredits, credit, wall, renderWall, checkedX, avatar, slug, anchors, what } from "./credits.mjs";
import { backfill, same, page } from "./cli.mjs";

const commit = (subject, body = "", extra = {}) => ({ hash: "aaaaaaa", subject, body, author: "yetone", email: "me@example.com", ...extra });
const names = (subject, body, opts) => credit([commit(subject, body)], opts)[0].map((p) => `${p.name}/${p.via.join("+")}`);

test("a reporter in a (Platform: name) bracket is credited, with where", () => {
  assert.deepEqual(names("fix(screen): Windows behind its lock screen tells the phone so — the lock screen's curtain is drawn on the user's own desktop, so it captured while every tap was silently dropped (Discord: sukkk)"), ["sukkk/Discord"]);
  assert.deepEqual(names("feat(android): the trackpad's right edge scrolls — a strip mirroring the computer's scrollbar (scroll_info/scroll_to) or a trackpad edge, as on iOS (Discord: 羡鱼)"), ["羡鱼/Discord"]);
});

test("several names after one platform are each credited; an issue beside them is a ref, not a person", () => {
  assert.deepEqual(platformCredits("x (Discord: Kano, tangcuyu)").names.map((n) => n.name), ["Kano", "tangcuyu"]);
  const p = platformCredits("fix(vision): one unrelated 400 no longer leaves a model blind until restart (Discord: cheer, alma-releases#68)");
  assert.deepEqual(p.names.map((n) => n.name), ["cheer"]);
  assert.deepEqual(p.refs.map((r) => `${r.repo}#${r.n}`), ["yetone/alma-releases#68"]);
});

test("what follows a semicolon after the bracket is not a credit unless it names a platform", () => {
  assert.deepEqual(names("fix(android): the remote desktop's trackpad comes in mouse mode whoever draws the pointer, as on iOS — a Linux (Wayland) computer never said pointer {phone: true}, so the pad never showed (Discord: 羡鱼); grim's shots say they leave the cursor out"), ["羡鱼/Discord"]);
});

test("a commit's scope is not a person", () => {
  assert.equal(parse("fix(win98): the title bar keeps its gradient (Discord: Been)").names.some((n) => /win98/i.test(n.name)), false);
  assert.deepEqual(names("fix(win98): the title bar keeps its gradient (Discord: Been)"), ["Been/Discord"]);
});

test("words and sentences in a bracket are not people", () => {
  assert.deepEqual(platformCredits("(Discord: on windows the menu is gone)").names, []);
  assert.deepEqual(platformCredits('(X: "it never loads")').names, []);
});

test("a backfill line credits its commit's reporter, and a malformed one is left out", () => {
  const b = backfill("# comment\nda9127c77 RaymondLey2 on X\nnot a line\n");
  assert.deepEqual([...b.entries()], [["da9127c77", ["Reported by RaymondLey2 on X."]]]);
  assert.deepEqual(names("fix(desktop-native): the composer keeps its draft", b.get("da9127c77").join("\n")), ["RaymondLey2/X"]);
});

test("the maintainer and agents are not credited, and no one's email is given", () => {
  const per = credit([commit("fix(herdr): a chat card says it only while the agent works (Discord: sukkk)", "", { author: "yetone" }), commit("0.4.1269", "", { author: "Alma", email: "alma@example.com" })]);
  assert.deepEqual(per[1], []);
  assert.equal(JSON.stringify(per).includes("@"), false);
});

test("the exclusion list leaves a person out", () => {
  assert.deepEqual(names("fix(server): x (Discord: dalek)", "", { exclude: ["dalek"] }), []);
});

test("an X name links to its account and shows its picture only when it was checked", () => {
  const x = checkedX("# header\nXezn_w 1234/abcd_normal.jpg\n!bad\n");
  assert.deepEqual([...x.keys()], ["xezn_w"]);
  const commits = [
    commit("fix(herdr): x (X: @Xezn_w)", "", { v: "0.4.1152" }),
    commit("fix(herdr): y (X: someone_else)", "", { v: "0.4.1153" }),
  ];
  const data = { people: wall(commits, { checkedX: x }) };
  const html = renderWall(data, "en");
  assert.match(html, /href="https:\/\/x\.com\/Xezn_w"/);
  assert.match(html, /pbs\.twimg\.com\/profile_images\/1234\/abcd_normal\.jpg/);
  assert.doesNotMatch(html, /x\.com\/someone_else/);
  assert.match(html, /someone_else/);
});

test("a release line links to the alma-releases tag", () => {
  const data = { people: wall([commit("fix(screen): the phone is told (Discord: sukkk)", "", { v: "0.4.1200" })]) };
  assert.match(renderWall(data, "en"), /href="https:\/\/github\.com\/yetone\/alma-releases\/releases\/tag\/v0\.4\.1200"><code>v0\.4\.1200<\/code>/);
});

test("what a line says is the subject without its type, scope or credit", () => {
  const t = what("fix(screen): Windows behind its lock screen tells the phone so (Discord: sukkk)");
  assert.doesNotMatch(t, /fix|Discord/);
  assert.match(t, /Windows behind its lock screen/);
});

test("pictures come from GitHub first, then a checked X account, else none", () => {
  assert.match(avatar({ github: "octocat", xpic: "1/a_normal.jpg" }), /avatars\.githubusercontent\.com\/octocat/);
  assert.match(avatar({ xpic: "1/a_normal.jpg" }, 64), /1\/a_bigger\.jpg$/);
  assert.equal(avatar({ name: "羡鱼" }), "");
});

test("each row has its own id, and the page's ids are never taken", () => {
  assert.equal(slug("Xezn_w"), "xezn_w");
  assert.deepEqual(anchors([{ name: "list" }, { name: "A b" }, { name: "a-b" }]), ["list-2", "a-b-2", "a-b"]);
});

test("same-person lines join names under the first", () => {
  assert.deepEqual(same("ferock ferock4669\n# x\nlone\n"), { ferock: "ferock", ferock4669: "ferock" });
});

test("the page is written in each language, with the wall's style and no finder", () => {
  const data = { people: wall([commit("fix(screen): the phone is told (Discord: sukkk)", "", { v: "0.4.1200" })]), commits: 1 };
  for (const lang of ["en", "zh"]) {
    const md = page(data, lang);
    assert.match(md, /^---\ntitle: /);
    assert.match(md, /<div class="cw-page" v-pre>/);
    assert.match(md, /<style>[\s\S]*\.cw-page \.cw-av/);
    assert.doesNotMatch(md, /cw-find/);
    assert.doesNotMatch(md, /@[\w.-]+\.\w+/);
  }
});

test("a bracket naming only an issue is dropped from what a line says", () => {
  assert.equal(what("fix(herdr): on Windows a pi pane's start and --session are read from pi's own process under the shell, not the shell's (GitHub: alma-releases#568)"), "on Windows a pi pane's start and --session are read from pi's own process under the shell, not the shell's");
});
