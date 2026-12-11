/**
 * A board synced with a GitHub Project (v2) or a Gitea project board
 * (docs/board.md, "Projects").
 *
 * Like issues.ts, everything goes through the person's own logged-in CLI:
 * `gh api graphql` for GitHub (the `project` scope: `gh auth refresh -s
 * project`), `gt api` (or `tea api`) for Gitea 28 and newer, whose REST API
 * has project boards. Alma keeps no token.
 *
 * A board's columns stand for the options of the project's single-select
 * Status field (GitHub) or for the project's columns (Gitea), matched by
 * name. Who wins when both sides moved: `reconcileItem`.
 * server-go/internal/board/projects.go is the same, rule for rule.
 */
import { cliProblem, issueSig, type CliResult, type CliRunner, type IssueCli, type IssueProvider } from './issues';

export const PROJECT_COLUMNS = ['todo', 'doing', 'review', 'done'] as const;
export type ProjectColumn = (typeof PROJECT_COLUMNS)[number];

/** A board's project (shared in the project file): on while it is there. */
export interface ProjectLink {
    provider: IssueProvider;
    /** Lower-case host, as the board's issue remote has it. */
    host: string;
    /** The user or organization the project belongs to. */
    owner: string;
    /** Gitea: the owner/repo a repo's own project belongs to (absent: an organization's). */
    repo?: string;
    /** GitHub: the project's number; Gitea: its id. */
    number: number;
    /** The project's title when it was picked (shown only). */
    title?: string;
    /** GitHub: the single-select field the columns stand for (default Status). */
    field?: string;
    /** Option (GitHub) or column (Gitea) names by board column, over the defaults. */
    map?: Partial<Record<ProjectColumn, string>>;
    /** Items whose cards were deleted: never taken again. */
    skip?: string[];
}

/** The project item a card stands for (shared in the project file). */
export interface ItemRef {
    /** GitHub: the item's node id; Gitea: the issue's id. */
    id: string;
    /** The status the card and the item last agreed on ('' = none): which of them moved since. */
    status?: string;
    /** When the card last moved here (ISO): the later of it and the item's own move wins. */
    movedAt?: string;
    /** issueSig of the title and body the card last took from the item. */
    sig?: string;
}

export interface ProjectOption {
    id: string;
    name: string;
}

export interface RemoteItem {
    id: string;
    kind: 'issue' | 'pr' | 'draft';
    title: string;
    body: string;
    url?: string;
    /** An issue or pull request: its repo and number. */
    repo?: string;
    number?: number;
    closed?: boolean;
    /** Its status (an option or column name); absent = none. */
    status?: string;
    /** When its status was set (GitHub only). */
    statusAt?: string;
}

export interface RemoteProject {
    id: string;
    title: string;
    url?: string;
    /** GitHub: the status field's id. */
    fieldId?: string;
    options: ProjectOption[];
    /** Gitea: the column an issue added with no column of its own goes to. */
    defaultOption?: string;
    items: RemoteItem[];
    /** Every item was read (a huge project is cut at PROJECT_ITEMS_MAX). */
    complete: boolean;
}

export interface ProjectSummary {
    owner: string;
    repo?: string;
    number: number;
    title: string;
    url?: string;
    closed?: boolean;
}

export const PROJECT_ITEMS_MAX = 500;
export const PROJECT_SKIP_MAX = 500;
const PAGE = 100;
const GITEA_PAGE = 50;
export const DEFAULT_FIELD = 'Status';

/** The option names each column takes when the board names none. */
export const DEFAULT_STATUS: Record<ProjectColumn, string[]> = {
    todo: ['todo', 'to do'],
    doing: ['in progress', 'doing'],
    review: ['in review', 'review'],
    done: ['done'],
};

/** A status name as names are compared: case, spaces, dashes and underscores aside. */
export const statusNorm = (s: string | undefined) =>
    (s ?? '')
        .replace(/[\s_-]+/g, ' ')
        .trim()
        .toLowerCase();

/** The option a board column stands for: the board's own name for it, else a default; Review falls back to In progress's. */
export function optionFor(options: ProjectOption[], column: ProjectColumn, map?: ProjectLink['map']): ProjectOption | null {
    const named = map?.[column];
    if (named) return options.find(o => statusNorm(o.name) === statusNorm(named)) ?? null;
    for (const n of DEFAULT_STATUS[column]) {
        const o = options.find(x => statusNorm(x.name) === n);
        if (o) return o;
    }
    return column === 'review' ? optionFor(options, 'doing', map) : null;
}

/** The board column an option stands for (the first whose option it is); null for one no column has. */
export function columnFor(options: ProjectOption[], status: string | undefined, map?: ProjectLink['map']): ProjectColumn | null {
    if (!status) return null;
    for (const c of PROJECT_COLUMNS) {
        const o = optionFor(options, c, map);
        if (o && statusNorm(o.name) === statusNorm(status)) return c;
    }
    return null;
}

export type Reconcile =
    /** Both say the same: the agreed status is the item's. */
    | { act: 'same' }
    /** The item moved: the card goes to `column`. */
    | { act: 'move'; column: ProjectColumn }
    /** The item moved to a status no column stands for: the card stays, the status is agreed. */
    | { act: 'keep' }
    /** The card moved: the item takes `option`. */
    | { act: 'push'; option: ProjectOption }
    /** The card moved to a column no option stands for: nothing to do. */
    | { act: 'hold' };

/**
 * Who wins between a card and its item. The side that moved since they last
 * agreed (`ref.status`; a card moved only once it has `movedAt`) wins;
 * when both moved (or they never agreed), the
 * later move does — the item's status time (GitHub's field value
 * updatedAt) against the card's `movedAt` — and a card never moved here
 * takes the item's. Gitea keeps no time for a column change: there a card
 * moved here wins a conflict.
 */
export function reconcileItem(
    column: ProjectColumn,
    ref: Pick<ItemRef, 'status' | 'movedAt'>,
    item: Pick<RemoteItem, 'status' | 'statusAt'>,
    options: ProjectOption[],
    map?: ProjectLink['map']
): Reconcile {
    const mine = optionFor(options, column, map);
    const theirs = item.status ?? '';
    if (mine && statusNorm(mine.name) === statusNorm(theirs)) return { act: 'same' };
    const later = (): 'remote' | 'local' => {
        if (!ref.movedAt) return 'remote';
        const at = item.statusAt ? Date.parse(item.statusAt) : NaN;
        return Number.isFinite(at) && at > Date.parse(ref.movedAt) ? 'remote' : 'local';
    };
    let who: 'remote' | 'local';
    if (ref.status === undefined) who = later();
    else {
        const remoteMoved = statusNorm(ref.status) !== statusNorm(theirs);
        // A card counts as moved only once it moved here: one put in To do for an item with no status did not.
        const localMoved = !!ref.movedAt && statusNorm(ref.status) !== statusNorm(mine?.name);
        who = remoteMoved && !localMoved ? 'remote' : localMoved && !remoteMoved ? 'local' : later();
    }
    if (who === 'remote') {
        const to = columnFor(options, theirs, map);
        return to ? { act: 'move', column: to } : { act: 'keep' };
    }
    return mine ? { act: 'push', option: mine } : { act: 'hold' };
}

/** The issue key (issues.ts issueKey) of an item that is an issue or pull request. */
export const itemKey = (host: string, i: Pick<RemoteItem, 'repo' | 'number'>) => (i.repo && i.number ? `${host.toLowerCase()}/${i.repo.toLowerCase()}#${i.number}` : undefined);

/** The issue-card key of a draft item: its card's id comes from it as an issue's does. */
export const draftKey = (itemId: string) => `item:${itemId}`;

/** A board's `projectSync` as a project file has it; undefined when it is not one. */
export function projectLinkFrom(v: unknown): ProjectLink | undefined {
    if (!v || typeof v !== 'object' || Array.isArray(v)) return undefined;
    const o = v as Record<string, unknown>;
    if (o.provider !== 'github' && o.provider !== 'gitea') return undefined;
    if (typeof o.host !== 'string' || !o.host.trim() || /\s/.test(o.host)) return undefined;
    if (typeof o.owner !== 'string' || !/^[^/\s]+$/.test(o.owner)) return undefined;
    if (typeof o.number !== 'number' || !Number.isInteger(o.number) || o.number <= 0) return undefined;
    const link: ProjectLink = { provider: o.provider, host: o.host.toLowerCase(), owner: o.owner, number: o.number };
    if (o.provider === 'gitea' && typeof o.repo === 'string' && /^[^/\s]+\/[^/\s]+$/.test(o.repo)) link.repo = o.repo;
    if (typeof o.title === 'string' && o.title.trim()) link.title = o.title.trim().slice(0, 200);
    if (o.provider === 'github' && typeof o.field === 'string' && o.field.trim()) link.field = o.field.trim().slice(0, 100);
    if (o.map && typeof o.map === 'object' && !Array.isArray(o.map)) {
        const m = o.map as Record<string, unknown>;
        const map: Partial<Record<ProjectColumn, string>> = {};
        for (const c of PROJECT_COLUMNS) if (typeof m[c] === 'string' && (m[c] as string).trim()) map[c] = (m[c] as string).trim().slice(0, 100);
        if (Object.keys(map).length) link.map = map;
    }
    if (Array.isArray(o.skip)) {
        const skip = [...new Set(o.skip.filter((s): s is string => typeof s === 'string' && !!s && s.length <= 200))].sort().slice(-PROJECT_SKIP_MAX);
        if (skip.length) link.skip = skip;
    }
    return link;
}

/** A card's `item` as a project file has it; undefined when it is not one. */
export function itemRefFrom(v: unknown): ItemRef | undefined {
    if (!v || typeof v !== 'object' || Array.isArray(v)) return undefined;
    const o = v as Record<string, unknown>;
    if (typeof o.id !== 'string' || !o.id || o.id.length > 200) return undefined;
    const ref: ItemRef = { id: o.id };
    if (typeof o.status === 'string') ref.status = o.status.slice(0, 100);
    if (typeof o.movedAt === 'string' && Number.isFinite(Date.parse(o.movedAt))) ref.movedAt = o.movedAt;
    if (typeof o.sig === 'string' && o.sig) ref.sig = o.sig;
    return ref;
}

/**
 * A project as a person names it: its number (the repo owner's), owner/number,
 * owner/repo/number (a Gitea repo's own project), or its address on GitHub
 * (…/orgs|users/<owner>/projects/<n>) or Gitea (…/<owner>/-/projects/<n>,
 * …/<owner>/<repo>/projects/<n>). null for anything else.
 */
export function parseProjectRef(raw: string): { owner?: string; repo?: string; number: number } | null {
    const s = raw.trim().replace(/[?].*$/, '').replace(/\/+$/, '');
    const num = (x: string) => {
        const n = Number(x);
        return Number.isInteger(n) && n > 0 ? n : null;
    };
    let m = /^https?:\/\/[^/]+(?:\/.*)?\/(?:orgs|users)\/([^/\s]+)\/projects\/(\d+)(?:\/views\/\d+)?$/i.exec(s);
    if (m) return num(m[2]) ? { owner: m[1], number: num(m[2])! } : null;
    m = /^https?:\/\/[^/]+(?:\/.*)?\/([^/\s]+)\/-\/projects\/(\d+)$/i.exec(s);
    if (m) return num(m[2]) ? { owner: m[1], number: num(m[2])! } : null;
    m = /^https?:\/\/[^/]+(?:\/.*)?\/([^/\s]+)\/([^/\s]+)\/projects\/(\d+)$/i.exec(s);
    if (m) return num(m[3]) ? { owner: m[1], repo: `${m[1]}/${m[2]}`, number: num(m[3])! } : null;
    m = /^(?:([^/\s:]+)\/)?(?:([^/\s:]+)\/)?#?(\d+)$/.exec(s);
    if (!m || !num(m[3])) return null;
    if (m[2]) return { owner: m[1], repo: `${m[1]}/${m[2]}`, number: num(m[3])! };
    return m[1] ? { owner: m[1], number: num(m[3])! } : { number: num(m[3])! };
}

/** Two links naming the same project. */
export const sameProject = (a: ProjectLink | undefined, b: ProjectLink | undefined) =>
    !!a && !!b && a.provider === b.provider && a.host === b.host && a.owner.toLowerCase() === b.owner.toLowerCase() && a.number === b.number && (a.repo ?? '').toLowerCase() === (b.repo ?? '').toLowerCase();

/** An item's text as its card takes it. */
export const itemSig = (title: string, body: string) => issueSig(title, body);

// ── The CLIs ────────────────────────────────────────────────────

const READ_QUERY = `query($owner: String!, $number: Int!, $field: String!, $after: String, $items: Boolean!) {
  repositoryOwner(login: $owner) {
    ... on ProjectV2Owner {
      projectV2(number: $number) {
        id title url closed
        field(name: $field) { __typename ... on ProjectV2SingleSelectField { id name options { id name } } }
        items(first: ${PAGE}, after: $after) @include(if: $items) {
          pageInfo { hasNextPage endCursor }
          nodes {
            id type isArchived
            fieldValueByName(name: $field) { ... on ProjectV2ItemFieldSingleSelectValue { name optionId updatedAt } }
            content {
              __typename
              ... on DraftIssue { title body }
              ... on Issue { number title body url state repository { nameWithOwner } }
              ... on PullRequest { number title body url state repository { nameWithOwner } }
            }
          }
        }
      }
    }
  }
}`;

const LIST_QUERY = `query($owner: String!) {
  repositoryOwner(login: $owner) {
    ... on ProjectV2Owner {
      projectsV2(first: 50, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes { number title url closed } }
    }
  }
}`;

const MOVE_MUTATION = `mutation($project: ID!, $item: ID!, $field: ID!, $option: String!) {
  updateProjectV2ItemFieldValue(input: {projectId: $project, itemId: $item, fieldId: $field, value: {singleSelectOptionId: $option}}) { projectV2Item { id } }
}`;

const CONTENT_QUERY = `query($url: URI!) { resource(url: $url) { __typename ... on Issue { id } ... on PullRequest { id } } }`;

const ADD_MUTATION = `mutation($project: ID!, $content: ID!) { addProjectV2ItemById(input: {projectId: $project, contentId: $content}) { item { id } } }`;

const DRAFT_MUTATION = `mutation($project: ID!, $title: String!, $body: String) { addProjectV2DraftIssue(input: {projectId: $project, title: $title, body: $body}) { projectItem { id } } }`;

const ghHost = (host: string) => host.replace(/:\d+$/, '');

/** What went wrong with a project call, said with the command that fixes it. */
export function projectProblem(cli: 'gh' | 'gt' | 'tea', link: Pick<ProjectLink, 'host' | 'owner' | 'number'>, verb: string, r: CliResult): string {
    const text = `${r.stderr}\n${r.stdout}`;
    if (!r.missing && !r.timedOut) {
        if (cli === 'gh' && /INSUFFICIENT_SCOPES|required scopes|read:project/i.test(text)) {
            const host = ghHost(link.host);
            return `\`gh\` may not use GitHub Projects yet: run \`gh auth refresh -s project${host === 'github.com' ? '' : ` --hostname ${host}`}\``;
        }
        if (cli === 'gh' && /could not resolve to a projectv2/i.test(text)) return `${link.owner} has no GitHub project ${link.number}`;
        if (cli === 'gh' && /could not resolve to a (user|organization|repositoryowner)|repositoryOwner.*null/i.test(text)) return `${link.host} has no user or organization ${link.owner}`;
        if (cli !== 'gh' && /\b404\b|not found/i.test(text)) return `${link.host} has no project ${link.number} for ${link.owner} (project boards need Gitea 28 or newer)`;
    }
    return cliProblem(cli, link.host, verb, r);
}

type GraphQLAnswer = { data?: Record<string, unknown>; errors?: { type?: string; message?: string }[] };

const obj = (v: unknown): Record<string, unknown> | null => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null);
const strOf = (v: unknown) => (typeof v === 'string' ? v : '');

/** A board's project through `gh api graphql` (GitHub) or `gt api` / `tea api` (Gitea); every call answers its result or an error to show. */
export class ProjectCli {
    constructor(
        private readonly run: CliRunner,
        private readonly issues: IssueCli
    ) {}

    private async graphql(link: Pick<ProjectLink, 'host' | 'owner' | 'number'>, verb: string, vars: [string, string][], cwd?: string): Promise<{ data: Record<string, unknown> } | { error: string }> {
        const args = ['api', 'graphql', '--hostname', ghHost(link.host)];
        for (const [k, v] of vars) args.push(k === 'query' || !/^(number|items)$/.test(k) ? '-f' : '-F', `${k}=${v}`);
        const r = await this.run('gh', args, { cwd });
        let answer: GraphQLAnswer | null = null;
        try {
            answer = JSON.parse(r.stdout.trim() || 'null') as GraphQLAnswer;
        } catch {
            answer = null;
        }
        if (r.missing || r.code !== 0 || answer?.errors?.length) {
            const said = answer?.errors?.map(e => `${e.type ?? ''} ${e.message ?? ''}`).join('\n') ?? '';
            return { error: projectProblem('gh', link, verb, { ...r, stderr: `${r.stderr}\n${said}`, code: r.code || 1 }) };
        }
        const data = obj(answer?.data);
        if (!data) return { error: `\`gh ${verb}\` answered something that is not JSON` };
        return { data };
    }

    private async gitea(
        link: Pick<ProjectLink, 'host' | 'owner' | 'number'>,
        endpoint: string,
        fields: [string, number][],
        cwd?: string,
        post = fields.length > 0
    ): Promise<{ data: unknown; cli: 'gt' | 'tea' } | { error: string }> {
        const cli = await this.issues.giteaCli(cwd);
        const args = cli === 'gt' ? ['api', '--host', `https://${link.host}`] : ['api'];
        if (post) args.push('-X', 'POST');
        for (const [k, v] of fields) args.push('-F', `${k}=${v}`);
        args.push(endpoint);
        const r = await this.run(cli, args, { cwd });
        if (r.missing || r.code !== 0) return { error: projectProblem(cli, link, 'api', r) };
        const text = r.stdout.trim();
        if (!text) return { data: null, cli };
        try {
            return { data: JSON.parse(text), cli };
        } catch {
            return { error: `\`${cli} api\` answered something that is not JSON` };
        }
    }

    /** The owner's projects (GitHub), or the repo's and the organization's (Gitea). */
    async list(r: { provider: IssueProvider; host: string; repo: string }, owner: string, cwd?: string): Promise<{ projects: ProjectSummary[] } | { error: string }> {
        const link = { host: r.host, owner, number: 0 };
        if (r.provider === 'github') {
            const got = await this.graphql(link, 'api graphql', [['query', LIST_QUERY], ['owner', owner]], cwd);
            if ('error' in got) return got;
            const nodes = obj(obj(obj(got.data.repositoryOwner)?.projectsV2))?.nodes;
            const projects: ProjectSummary[] = [];
            for (const n of Array.isArray(nodes) ? nodes : []) {
                const o = obj(n);
                if (!o || typeof o.number !== 'number') continue;
                projects.push({ owner, number: o.number, title: strOf(o.title), ...(strOf(o.url) ? { url: strOf(o.url) } : {}), ...(o.closed === true ? { closed: true } : {}) });
            }
            return { projects };
        }
        const projects: ProjectSummary[] = [];
        const take = (data: unknown, repo?: string) => {
            for (const p of Array.isArray(data) ? data : []) {
                const o = obj(p);
                if (!o || typeof o.id !== 'number') continue;
                const closed = o.state === 'closed' || o.is_closed === true;
                projects.push({ owner, ...(repo ? { repo } : {}), number: o.id, title: strOf(o.title), ...(strOf(o.html_url) ? { url: strOf(o.html_url) } : {}), ...(closed ? { closed: true } : {}) });
            }
        };
        const repo = r.repo.split('/')[0].toLowerCase() === owner.toLowerCase() ? r.repo : undefined;
        if (repo) {
            const got = await this.gitea(link, `repos/${repo}/projects?state=open&limit=${GITEA_PAGE}`, [], cwd);
            if ('error' in got) return got;
            take(got.data, repo);
        }
        // A user is no organization: its projects are not the board's to sync.
        const org = await this.gitea(link, `orgs/${owner}/projects?state=open&limit=${GITEA_PAGE}`, [], cwd);
        if ('error' in org) {
            if (!repo || !/has no project/.test(org.error)) return org;
        } else take(org.data);
        return { projects };
    }

    /** The project with its options and (unless `items` is false) its items. */
    async read(link: ProjectLink, cwd?: string, items = true): Promise<{ project: RemoteProject } | { error: string }> {
        return link.provider === 'github' ? this.readGitHub(link, cwd, items) : this.readGitea(link, cwd, items);
    }

    private async readGitHub(link: ProjectLink, cwd: string | undefined, items: boolean): Promise<{ project: RemoteProject } | { error: string }> {
        const field = link.field || DEFAULT_FIELD;
        let project: RemoteProject | null = null;
        let after = '';
        for (;;) {
            const vars: [string, string][] = [
                ['query', READ_QUERY],
                ['owner', link.owner],
                ['number', String(link.number)],
                ['field', field],
                ['items', String(items)],
            ];
            if (after) vars.push(['after', after]);
            const got = await this.graphql(link, 'api graphql', vars, cwd);
            if ('error' in got) return got;
            const owner = obj(got.data.repositoryOwner);
            if (!owner) return { error: `${link.host} has no user or organization ${link.owner}` };
            const p = obj(owner.projectV2);
            if (!p) return { error: `${link.owner} has no GitHub project ${link.number}` };
            if (!project) {
                const f = obj(p.field);
                if (!f) return { error: `GitHub project ${link.owner}/${link.number} has no field "${field}"` };
                if (f.__typename !== 'ProjectV2SingleSelectField') return { error: `field "${field}" of GitHub project ${link.owner}/${link.number} is not a single-select field` };
                const options: ProjectOption[] = [];
                for (const o of Array.isArray(f.options) ? f.options : []) {
                    const x = obj(o);
                    if (x && strOf(x.id)) options.push({ id: strOf(x.id), name: strOf(x.name) });
                }
                project = { id: strOf(p.id), title: strOf(p.title), ...(strOf(p.url) ? { url: strOf(p.url) } : {}), fieldId: strOf(f.id), options, items: [], complete: true };
            }
            if (!items) return { project };
            const conn = obj(p.items);
            for (const n of Array.isArray(conn?.nodes) ? (conn!.nodes as unknown[]) : []) {
                const it = githubItem(n);
                if (it) project.items.push(it);
            }
            const page = obj(conn?.pageInfo);
            if (page?.hasNextPage !== true || !strOf(page.endCursor)) return { project };
            if (project.items.length >= PROJECT_ITEMS_MAX) {
                project.complete = false;
                return { project };
            }
            after = strOf(page.endCursor);
        }
    }

    private prefix(link: ProjectLink): string {
        return `${link.repo ? `repos/${link.repo}` : `orgs/${link.owner}`}/projects/${link.number}`;
    }

    private async readGitea(link: ProjectLink, cwd: string | undefined, items: boolean): Promise<{ project: RemoteProject } | { error: string }> {
        const base = this.prefix(link);
        const meta = await this.gitea(link, base, [], cwd);
        if ('error' in meta) return meta;
        const p = obj(meta.data);
        if (!p) return { error: `\`${meta.cli} api\` answered something that is not a project` };
        const cols = await this.gitea(link, `${base}/columns?limit=${GITEA_PAGE}`, [], cwd);
        if ('error' in cols) return cols;
        const options: ProjectOption[] = [];
        let defaultOption: string | undefined;
        for (const c of Array.isArray(cols.data) ? cols.data : []) {
            const o = obj(c);
            if (!o || typeof o.id !== 'number') continue;
            options.push({ id: String(o.id), name: strOf(o.title) });
            if (o.default === true) defaultOption = String(o.id);
        }
        const project: RemoteProject = { id: String(p.id ?? link.number), title: strOf(p.title), ...(strOf(p.html_url) ? { url: strOf(p.html_url) } : {}), options, ...(defaultOption ? { defaultOption } : {}), items: [], complete: true };
        if (!items) return { project };
        for (const col of options) {
            for (let page = 1; ; page++) {
                const got = await this.gitea(link, `${base}/columns/${col.id}/issues?page=${page}&limit=${GITEA_PAGE}`, [], cwd);
                if ('error' in got) return got;
                const list = Array.isArray(got.data) ? got.data : [];
                for (const x of list) {
                    const it = giteaItem(x, col.name);
                    if (it) project.items.push(it);
                }
                if (list.length < GITEA_PAGE) break;
                if (project.items.length >= PROJECT_ITEMS_MAX) {
                    project.complete = false;
                    return { project };
                }
            }
        }
        return { project };
    }

    /** Sets an item's status to `option`. */
    async move(link: ProjectLink, project: RemoteProject, itemId: string, option: ProjectOption, cwd?: string): Promise<{ ok: true } | { error: string }> {
        if (link.provider === 'github') {
            const got = await this.graphql(
                link,
                'api graphql',
                [
                    ['query', MOVE_MUTATION],
                    ['project', project.id],
                    ['item', itemId],
                    ['field', project.fieldId ?? ''],
                    ['option', option.id],
                ],
                cwd
            );
            return 'error' in got ? got : { ok: true };
        }
        const got = await this.gitea(link, `${this.prefix(link)}/issues/${itemId}/move`, [['column_id', Number(option.id)]], cwd);
        return 'error' in got ? got : { ok: true };
    }

    /**
     * Adds an issue (by its address) or, with none, a draft to the project, at
     * `option` when there is one: the new item's id. Gitea has no drafts.
     */
    async add(
        link: ProjectLink,
        project: RemoteProject,
        what: { url?: string; repo?: string; number?: number; title: string; body: string },
        option: ProjectOption | null,
        cwd?: string
    ): Promise<{ id: string } | { error: string }> {
        if (link.provider === 'github') {
            let id: string;
            if (what.url) {
                const content = await this.graphql(link, 'api graphql', [['query', CONTENT_QUERY], ['url', what.url]], cwd);
                if ('error' in content) return content;
                const node = strOf(obj(content.data.resource)?.id);
                if (!node) return { error: `${what.url} is not an issue or pull request GitHub knows` };
                const added = await this.graphql(link, 'api graphql', [['query', ADD_MUTATION], ['project', project.id], ['content', node]], cwd);
                if ('error' in added) return added;
                id = strOf(obj(obj(added.data.addProjectV2ItemById)?.item)?.id);
            } else {
                const added = await this.graphql(link, 'api graphql', [['query', DRAFT_MUTATION], ['project', project.id], ['title', what.title], ['body', what.body]], cwd);
                if ('error' in added) return added;
                id = strOf(obj(obj(added.data.addProjectV2DraftIssue)?.projectItem)?.id);
            }
            if (!id) return { error: '`gh api graphql` added the item but did not say its id' };
            if (option) {
                const moved = await this.move(link, project, id, option, cwd);
                if ('error' in moved) return moved;
            }
            return { id };
        }
        if (!what.repo || !what.number) return { error: 'a Gitea project takes issues only: open an issue for the card first' };
        const issue = await this.gitea(link, `repos/${what.repo}/issues/${what.number}`, [], cwd);
        if ('error' in issue) return issue;
        const id = obj(issue.data)?.id;
        if (typeof id !== 'number') return { error: `\`${issue.cli} api\` did not say the id of issue #${what.number}` };
        const column = option?.id ?? project.defaultOption ?? project.options[0]?.id;
        if (!column) return { error: `Gitea project ${link.number} has no columns` };
        // Adds it to the project if it is not there yet, then puts it in the column.
        const added = await this.gitea(link, `${this.prefix(link)}/columns/${column}/issues/${id}`, [], cwd, true);
        return 'error' in added ? added : { id: String(id) };
    }
}

function githubItem(n: unknown): RemoteItem | null {
    const o = obj(n);
    if (!o || o.isArchived === true || !strOf(o.id)) return null;
    const c = obj(o.content);
    if (!c) return null;
    const v = obj(o.fieldValueByName);
    const status = v && strOf(v.name) ? { status: strOf(v.name), ...(strOf(v.updatedAt) ? { statusAt: strOf(v.updatedAt) } : {}) } : {};
    if (c.__typename === 'DraftIssue') return { id: strOf(o.id), kind: 'draft', title: strOf(c.title), body: strOf(c.body), ...status };
    if (c.__typename !== 'Issue' && c.__typename !== 'PullRequest') return null;
    const repo = strOf(obj(c.repository)?.nameWithOwner);
    if (typeof c.number !== 'number' || !repo) return null;
    return {
        id: strOf(o.id),
        kind: c.__typename === 'Issue' ? 'issue' : 'pr',
        title: strOf(c.title),
        body: strOf(c.body),
        url: strOf(c.url),
        repo,
        number: c.number,
        ...(strOf(c.state) && strOf(c.state) !== 'OPEN' ? { closed: true } : {}),
        ...status,
    };
}

function giteaItem(x: unknown, column: string): RemoteItem | null {
    const o = obj(x);
    if (!o || typeof o.id !== 'number' || typeof o.number !== 'number') return null;
    const repo = strOf(obj(o.repository)?.full_name);
    if (!repo) return null;
    return {
        id: String(o.id),
        kind: o.pull_request ? 'pr' : 'issue',
        title: strOf(o.title),
        body: strOf(o.body),
        url: strOf(o.html_url),
        repo,
        number: o.number,
        ...(o.state === 'closed' ? { closed: true } : {}),
        status: column,
    };
}
