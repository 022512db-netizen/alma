#!/usr/bin/env node
/**
 * Give Streamdown a cross-mount render cache for markdown blocks.
 *
 * Streamdown parses every markdown block (remark → rehype → JSX) inside the
 * render of its `Block` component, and memoises only within a mount. Alma
 * unmounts a thread's message cards on every thread switch, so coming back to
 * a thread re-parses every visible message from scratch — for a 60k-char
 * reply that is a ~400 ms synchronous long task (dev build, M-series Mac),
 * and while that message is still streaming the interruptible transition
 * render restarts on every delta, ~3 s of a saturated main thread. This is
 * the "switching threads gets laggy after 10+ turns, worse while streaming"
 * report from Discord.
 *
 * The patch wraps Streamdown's block renderer (`ge` in the minified chunk) in
 * an LRU keyed by (plugins, components, block source): a block seen once
 * renders from the cache on every later mount, so re-entering a thread costs
 * reconciliation only. The rendered React element tree is immutable and safe
 * to hand to React again. Two policies keep the cache honest:
 *   - a budget on cached source characters (LRU eviction), and
 *   - the still-growing tail block of a streaming reply produces a new,
 *     longer source every frame; an entry whose key is a strict prefix of the
 *     entry being inserted is evicted, so the stream's churn occupies one slot
 *     instead of flushing everything else out.
 *
 * A second patch fixes the mount that the cache alone cannot: in streaming
 * mode Streamdown starts from `useState([])` and moves to the parsed blocks
 * inside a transition. Mounting a card whose reply is already long — entering
 * a thread mid-stream — has to mount every block inside that transition, and
 * the next smoother commit (24 ms later) restarts it, so with a few hundred
 * blocks it never lands: the reply stays blank and the renderer sits at 30 fps
 * until the stream ends (measured: two threads streaming, switch into one →
 * 31 fps, ~1.8 s of long tasks per 4 s, `.streaming-response` empty).
 * Seeding the state with the parsed blocks makes the first paint the ordinary
 * synchronous mount; later deltas still transition, each adding one block.
 *
 * Runs from postinstall (before electron-rebuild). Idempotent. HARD-FAILS if
 * the anchors are missing and not already patched, so a streamdown upgrade
 * can never silently drop the cache — whoever bumps the dependency must
 * re-verify the render path and update the anchors below.
 */
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';

const require = createRequire(import.meta.url);
const distDir = dirname(require.resolve('streamdown').replace(/\\/g, '/'));

const MARKER = '__almaBlockCache';

// The block renderer: build the processor, parse, hand the hast to the JSX runtime.
const RENDER = 'kt=new fe,ge=e=>{let t=Po(e),n=e.children||"";return No(t.runSync(t.parse(n),n),e)},';
const RENDER_CACHED =
    'kt=new fe,ge=e=>{let t=Po(e),n=e.children||"";' +
    `let k=${MARKER}Key(e,n);if(k!==null){let h=${MARKER}.get(k);if(h!==void 0)return ${MARKER}.delete(k),${MARKER}.set(k,h),h}` +
    `let r=No(t.runSync(t.parse(n),n),e);if(k!==null)${MARKER}Store(k,r);return r},`;

// The module-level declarations the renderer sits in; the cache is declared right before them.
const DECLS = 'var yt=[],wt={allowDangerousHtml:true},se=new WeakMap,fe=class{';
const CACHE_DECLS =
    `var ${MARKER}=new Map,${MARKER}Chars=0,${MARKER}MaxChars=1500000,${MARKER}MinChars=16,${MARKER}Recent=[],${MARKER}RecentMax=8,` +
    `${MARKER}Ids=new WeakMap,${MARKER}NextId=1,${MARKER}ComponentsKeys=new WeakMap,` +
    // Stable identity for a component function/object without holding it strongly.
    `${MARKER}IdOf=e=>{if(e===null||typeof e!="object"&&typeof e!="function")return String(e);let t=${MARKER}Ids.get(e);return t||(t=${MARKER}NextId++,${MARKER}Ids.set(e,t)),t},` +
    // Streamdown merges a fresh components object per mount; key it by content so
    // mounts of the same message share entries.
    `${MARKER}ComponentsKey=e=>{if(!e)return "";let t=${MARKER}ComponentsKeys.get(e);if(t!==void 0)return t;let n=Object.keys(e),o="";for(let s=0;s<n.length;s+=1)o+=n[s]+"="+${MARKER}IdOf(e[n[s]])+";";return ${MARKER}ComponentsKeys.set(e,o),o},` +
    // Plugins (kt.generateCacheKey: names + options), components, then the block source
    // after a NUL so a growing tail block's key is a strict prefix of its successors.
    `${MARKER}Key=(e,n)=>typeof n!="string"||n.length<${MARKER}MinChars?null:kt.generateCacheKey(e)+"|"+${MARKER}ComponentsKey(e.components)+"\\0"+n,` +
    `${MARKER}Drop=k=>{if(${MARKER}.delete(k))${MARKER}Chars-=k.length},` +
    `${MARKER}Store=(k,r)=>{let e=${MARKER}Recent;for(let t=e.length-1;t>=0;t-=1){let n=e[t];k.length>n.length&&k.startsWith(n)&&(${MARKER}Drop(n),e.splice(t,1))}` +
    `e.push(k);e.length>${MARKER}RecentMax&&e.shift();${MARKER}.set(k,r),${MARKER}Chars+=k.length;` +
    `for(let t of ${MARKER}.keys()){if(${MARKER}Chars<=${MARKER}MaxChars)break;${MARKER}Drop(t)}};`;

// Streaming mode's initial state: empty, then the parsed blocks via a transition.
const INITIAL_STATE = '[v,T]=useState([]),M=useMemo(()=>p(typeof e=="string"?e:""),[e,p])';
const INITIAL_STATE_SEEDED = 'M=useMemo(()=>p(typeof e=="string"?e:""),[e,p]),[v,T]=useState(M)';

const chunks = readdirSync(distDir).filter(name => /^chunk-.*\.js$/.test(name));
const target = chunks.map(name => join(distDir, name)).find(file => readFileSync(file, 'utf8').includes('ge=e=>{let t=Po(e)'));

if (!target) {
    console.error(
        `[patch-streamdown-block-cache] could not find Streamdown's block renderer in ${distDir}.\n` +
            'The streamdown package changed — re-verify the render path and update this script (see the header for why this must not be skipped).'
    );
    process.exit(1);
}

const source = readFileSync(target, 'utf8');

if (source.includes(RENDER_CACHED) && source.includes(CACHE_DECLS + DECLS) && source.includes(INITIAL_STATE_SEEDED)) {
    console.log('[patch-streamdown-block-cache] already patched:', target);
    process.exit(0);
}

for (const [label, anchor] of [
    ['block renderer', RENDER],
    ['module declarations', DECLS],
    ['streaming initial state', INITIAL_STATE],
]) {
    const occurrences = source.split(anchor).length - 1;
    if (occurrences !== 1) {
        console.error(
            `[patch-streamdown-block-cache] expected exactly 1 occurrence of the ${label} anchor in ${target}, found ${occurrences}.\n` +
                'The streamdown package changed — re-verify the render path and update this script (see the header for why this must not be skipped).'
        );
        process.exit(1);
    }
}

writeFileSync(target, source.replace(RENDER, RENDER_CACHED).replace(DECLS, CACHE_DECLS + DECLS).replace(INITIAL_STATE, INITIAL_STATE_SEEDED));
console.log('[patch-streamdown-block-cache] added the cross-mount block render cache and the seeded streaming mount in', target);
