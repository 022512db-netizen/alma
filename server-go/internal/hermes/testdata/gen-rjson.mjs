// Generates rjson-corpus.json: the output of the real @ai-sdk-tool/parser
// 5.1.4 relaxed-JSON `parse` for a broad set of inputs, for rjson_test.go.
//
// Run from the repository root (after pnpm install):
//   node server-go/internal/hermes/testdata/gen-rjson.mjs
//
// Each case: {in, ok, out, rok, rout, rsaw}
//   ok/out    parse(in)                         and JSON.stringify of the result
//   rok/rout  parse(in, {relaxed, reviver})      as parseRelaxedJsonText calls it
//   rsaw      whether that reviver saw a __proto__/constructor/prototype key
// Lone surrogates in results are replaced with U+FFFD before stringifying
// (Go strings cannot hold them; the Go port maps them the same way).
import { writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const root = process.cwd();
const modPath = resolve(root, 'node_modules/@ai-sdk-tool/parser/dist/rjson-BojM3Ft0.js');
const { t: parse } = await import(pathToFileURL(modPath).href);

const SENSITIVE = new Set(['__proto__', 'constructor', 'prototype']);

function wellFormed(v) {
    if (typeof v === 'string') return v.toWellFormed();
    if (Array.isArray(v)) return v.map(wellFormed);
    if (v && typeof v === 'object') {
        const o = {};
        for (const k of Object.keys(v)) {
            Object.defineProperty(o, k.toWellFormed(), {
                configurable: true,
                enumerable: true,
                writable: true,
                value: wellFormed(v[k]),
            });
        }
        return o;
    }
    return v;
}

function run(text) {
    const c = { in: text };
    try {
        c.out = JSON.stringify(wellFormed(parse(text)));
        c.ok = true;
    } catch {
        c.ok = false;
        c.out = '';
    }
    let saw = false;
    try {
        const v = parse(text, {
            relaxed: true,
            reviver: (key, value) => {
                if (SENSITIVE.has(key)) {
                    saw = true;
                    return;
                }
                return value;
            },
        });
        c.rout = JSON.stringify(wellFormed(v));
        c.rok = true;
    } catch {
        c.rok = false;
        c.rout = '';
    }
    c.rsaw = saw;
    return c;
}

const inputs = [
    // strict JSON
    '{}', '[]', '{"a":1}', '[1,2,3]', '{"a":{"b":[1,{"c":null}]}}', 'true', 'false', 'null',
    '"str"', '0', '-1', '1.5', '1e10', '1E-7', '-0', '-0.0', '0.0000001', '1e21', '1e-7', '123456789012345678901234567890',
    '{"a": "b", "c": [true, false, null]}', '  {"a" : 1 }  ', '\n\t{"a":\r\n1}\n',
    '{"name":"get_weather","arguments":{"location":"Tokyo","unit":"celsius"}}',
    '[[[[[]]]]]', '[{}, [], "", 0]', '{"":""}', '{"": 1, " ": 2}',
    // single quotes
    "'abc'", "{'a': 'b'}", "{'a': \"b\"}", "{\"a\": 'it\\'s'}", "'say \"hi\"'", "'a\\\"b'", "'\\''", "''",
    "'\\n\\t\\r\\b\\f\\\\\\/'", "'\\u0041\\u00e9'", "'\\/'", "'a\\/b\\\\c'", "'\\x41'", "'\\0'", "'unterminated",
    "{'k': 'v', 'k2': 'v2',}", "'a\nb'", "'tab\there'", "'\\\\'", "'\\\\\\''", "'\"'", "'\\\"'",
    // double quote escapes
    '"\\n\\t\\r\\b\\f\\\\\\/\\""', '"\\u0041"', '"\\u00e9\\u4e2d"', '"\\uD83D\\uDE00"', '"\\ud83d\\ude00"',
    '"\\uD83D"', '"\\uDE00"', '"\\uD83Dx"', '"\\uDE00\\uD83D"', '"\\uD83D\\uD83D\\uDE00"', '"a\\uD83D\\u0041"',
    '"\\u12"', '"\\u12G4"', '"\\x41"', '"\\\'"', '"\\a"', '"\\0"', '"\\"', '"abc', '"a\nb"', '"a\tb"', '"a\u0001b"',
    '"a\u001fb"', '"a\u007fb"', '"a\u2028b"', '"a\u2029b"', '"\u00a0"', '"\ufeff"', '"emoji 😀 中文"', '"é"',
    '"\\u0000"', '"\\u001f"', '"\\u2028"', '"<script>&amp;</script>"', '"\'"',
    // unquoted keys / identifiers
    '{a: 1}', '{a: b}', '{a-b: c.d}', '{$x: _y}', '{a: hello world}', '{a: +1}', '{a: .5}', '{a: 5.}',
    '{a: 1.5.3}', '{a: Infinity}', '{a: -Infinity}', '{a: NaN}', '{a: undefined}', '{a: 0x1F}', '{a: 0b101}',
    '{a: 1_000}', '{a: 007}', '{a: 00}', '{a: -}', '{a: -abc}', '{a: --1}', '{a: 1e}', '{a: 1e+}', '{a: 1.e5}',
    '{a: 1e5.5}', '{a: trueish}', '{a: nullx}', '{a: truefalse}', '{true: 1}', '{null: 1}', '{1: 2}', '{-1: 2}',
    '{a/b: c}', '{a\\b: c}', '{a#b: c}', '{a?: b!}', '{a|b&c%d^e: *}', '{a@b: c}', '{a~b: c}', '{a=b}', '{a;b}',
    '{a: (b)}', '{a: <b>}', '{a: `b`}', '{é: 1}', '{a: é}', '{中: 1}', 'abc', 'abc def', '+', '-', '.', '/', '\\',
    '#', '?', 'Infinity', 'NaN', 'undefined', 'True', 'FALSE', 'Null', 'nul', 'tru', 'truex', 'null null',
    '{"a":1} {"b":2}', '[1] [2]', '1 2', '{"a": True}',
    // trailing commas
    '[1,]', '[1, ]', '[1,,]', '[,]', '[,1]', '[1,,2]', '{"a":1,}', '{"a":1 , }', '{,}', '{,"a":1}', '{"a":1,,}',
    '[1,/*c*/]', '[1, // c\n]', '{"a":[1,2,],}', '[[],]', '[{},]', '1,]', ',', ',]', '[1,}', '{"a":1,]', '[,,]',
    '[1,2,3,,,]', '{a:1,b:2,}', '[ , ]',
    // comments
    '// c\n{"a":1}', '{"a":1} // c\n', '{"a":1} // c', '/* c */ {"a":1}', '{"a":/* c */1}', '{"a":1/* c */}',
    '{/*x*/"a"/*y*/:/*z*/1/*w*/}', '/**/1', '/***/1', '/*/1', '/* unterminated', '1 /* x', '// only\n',
    '// only', '//\n1', '1//c\r\n', '1//c\r', '//c\u2028\n1', '//c\u2029x\n1', '{"a"://c\n1}', '{"a":1}//',
    '{"a":1}/', '{"a": 1 /* nested /* c */ */}', '/* a */ /* b */ [/* c */]', '#comment\n1', '{a: b//c\n}',
    '{a: b/*c*/}', '{a: b /*c*/}', '[1]//\u2028', '//a\r\n//b\n2',
    // unterminated / garbage
    '', ' ', '\n', '{', '[', '}', ']', ':', '{"a"', '{"a":', '{"a":1', '{"a":1,', '[1', '[1,', '[1,2', '{"a" 1}',
    '{"a"::1}', '{:1}', '{"a":1 "b":2}', '[1 2]', '{1:2}', '{true:1}', '{[1]:2}', '{{}:1}', '[:]', '[}', '{]',
    '{"a":}', '{"a":,}', '[1,:2]', '{"a":1}}', '[1]]', '{"a":1},', '{"a":{"b":1}', '<tool_call>', '{"a":1}<x>',
    'null,', 'tru e', '{"a":1}\u0000', '\u0000', '{"a"\u00a0:1}', '\ufeff{"a":1}', '\u3000[1]\u2003',
    '\u000b1\u000c', '\u180e1', '\u200b1', '{"a":1;}', '{"a":1}\n\n\n', '"unterminated', "'", '"',
    // numbers
    '1e309', '-1e309', '1e-400', '-1e-400', '1.7976931348623157e308', '1.7976931348623159e308', '5e-324',
    '2.4703282292062328e-324', '0.1', '0.30000000000000004', '9007199254740993', '1e+2', '1E+02', '-1.5e-3',
    '[1e400, -1e400, 0, -0]', '{"n": -0}', '12345678901234567890', '0.000001', '0.0000001', '1e20', '100e19',
    '123.456e-2', '[-0.0e0]', '1.0', '1.50', '01.5', '-01', '- 1', '-.5', '+.5', '.5e1', '1e01', '1e-01',
    '4294967295', '4294967296', '-1e-7',
    // duplicate keys
    '{"a":1,"a":2}', '{a:1,"a":2}', "{'a':1,a:2}", '{"a":1,"b":{"a":2}}', '{"x":{"y":1,"y":2}}',
    '{"__proto__":1,"__proto__":2}', '{"constructor":1,"constructor":2}', '{"toString":1}', '{"hasOwnProperty":1}',
    '{"valueOf":1,"valueOf":2}', '{"1":1,"01":2}', '{"1":1,"1.0":2}', '{"1":1,1:2}',
    // prototype-sensitive keys
    '{"__proto__":{"x":1}}', '{"__proto__":null}', '{__proto__:1}', "{'__proto__':1}", '{"constructor":{"prototype":1}}',
    '{"a":{"__proto__":{"polluted":true}}}', '[{"prototype":1}]', '{"prototype":[1,2]}', '{"constructor":"x","b":2}',
    '{"__proto__":1,"b":{"constructor":2}}', '{"__proto__x":1}', '{"__PROTO__":1}', '{"Constructor":1}',
    '{"\\u005f_proto__":1}', '{"__proto__":1', '{"__proto__":1,}', '{"__proto__":1,"__proto__":2,"a":3}',
    '{"constructor":1} x', '"__proto__"', '["__proto__"]', '{"a":"__proto__"}',
    // integer-like keys ordering
    '{"b":1,"a":2,"1":3,"0":4}', '{"10":1,"2":2,"1":3}', '{"-1":1,"1":2}', '{"01":1,"1":2}', '{"1.5":1,"1":2}',
    '{"4294967294":1,"4294967295":2,"1":3}', '{"9999999999":1,"0":2}', '{"z":1,"y":2,"x":3}', '{"0":1}',
    '{1:a, 0:b}', '{" 1":1,"1":2}',
    // nested / realistic tool calls
    '{"name": "run", "arguments": {"cmd": "ls -la", "cwd": "/tmp"}}',
    "{name: 'run', arguments: {cmd: 'echo \"hi\"', timeout: 30,},}",
    '{\n  "name": "write_file",\n  "arguments": {\n    "path": "a.txt",\n    "content": "line1\\nline2"\n  }\n}',
    '{"name":"x","arguments":"{\\"a\\":1}"}', '{"a":[1,[2,[3,[4]]]]}', '{"a":{"b":{"c":{"d":{}}}}}',
    '{"list": [ {"k": 1}, {"k": 2}, ]}', "{'a': [ 'x', 'y', ], 'b': { 'c': null, }, }",
    '{"text": "multi\\nline\\ttext with \\"quotes\\" and \\\\backslash"}', '{"url":"https://a.b/c?d=e&f=g#h"}',
    '{url: https://a.b/c}', '{path: /usr/local/bin}', '{path: C:\\\\x}', '{"emoji":"🎉","cjk":"日本語"}',
    '{"a":1}\n', '\n{"name": "foo"}\n', '{"html":"<b>bold</b>"}',
];

// Combinations of small value forms in object/array position.
const atoms = ['1', '-2.5e3', '"s"', "'q'", 'id', 'true', 'null', '[]', '{}', '[1,]', '{a:1,}', '/*c*/2', '"\\u00e9"'];
for (const v of atoms) {
    inputs.push(`{k: ${v}}`, `[${v}, ${v}]`, `{"k":${v},}`, `[${v}`, `{k:${v} x}`);
}

// Seeded fuzz over the token alphabet.
let seed = 0x2545f491;
function rnd(n) {
    seed ^= seed << 13;
    seed ^= seed >>> 17;
    seed ^= seed << 5;
    return (seed >>> 0) % n;
}
const pieces = [
    '{', '}', '[', ']', ',', ':', ' ', '\n', '"a"', '"b"', "'c'", 'k', 'x-y', '1', '-0', '2.5', '1e3', 'true', 'null',
    '//c\n', '/*c*/', '"\\n"', '"\\u0041"', "'\\''", '"__proto__"', 'constructor', '"1"', '0', '"é"', '/', '*', '"',
    "'", '\\', '\t', 'tru', '+1', '"😀"',
];
const seen = new Set();
for (let n = 0; n < 700; n++) {
    const len = 1 + rnd(12);
    let s = '';
    for (let i = 0; i < len; i++) s += pieces[rnd(pieces.length)];
    inputs.push(s);
}
// Structured fuzz: valid-ish objects with random keys/values and optional trailing commas.
const keys = ['a', '"b"', "'c'", '__proto__', '"constructor"', '1', '"0"', 'prototype', 'k2', '"a"'];
const vals = ['1', '"v"', "'w'", 'id', 'null', '[1,2,]', '{x:1,}', '-1e-3', '"\\uD83D\\uDE00"', 'false'];
for (let n = 0; n < 300; n++) {
    const cnt = rnd(5);
    const parts = [];
    for (let i = 0; i < cnt; i++) parts.push(`${keys[rnd(keys.length)]}: ${vals[rnd(vals.length)]}`);
    const tail = rnd(3) === 0 ? ',' : '';
    inputs.push(`{${parts.join(', ')}${tail}}`);
}

const cases = [];
for (const s of inputs) {
    if (seen.has(s) || !s.isWellFormed()) continue;
    seen.add(s);
    cases.push(run(s));
}

const out = join(root, 'server-go/internal/hermes/testdata/rjson-corpus.json');
writeFileSync(out, JSON.stringify(cases, null, 1) + '\n');
console.error(`wrote ${cases.length} cases (${cases.filter((c) => c.ok).length} ok) to ${out}`);
