#!/usr/bin/env python3
"""Writes inputs.jsonl, the differential corpus's inputs (one JSON string a
line). Run from the repo root: python3 -I server-go/internal/jieba/testdata/gen-inputs.py <dict.txt>
Seeded, so the output is stable for a given repo state and dict."""
import json, random, re, subprocess, sys

rng = random.Random(20261120)
out = []
dict_words = [l.split(' ')[0] for l in open(sys.argv[1], encoding='utf-8') if l.strip()]
han_words = [w for w in dict_words if re.fullmatch(r'[一-鿿]+', w)]

# 1. The repo's own CJK: locale strings and Chinese prose.
def strings(v):
    if isinstance(v, str):
        yield v
    elif isinstance(v, dict):
        for x in v.values():
            yield from strings(x)
    elif isinstance(v, list):
        for x in v:
            yield from strings(x)

cjk = re.compile(r'[一-鿿㐀-䶿぀-ゟ゠-ヿ가-힯]')
for f in ['src/locales/zh.json', 'src/locales/ja.json',
          'desktop-native/internal/i18n/locales/zh.json', 'desktop-native/internal/i18n/locales/ja.json',
          'desktop-native/third_party/mygo/locales/zh-Hant/zh-Hant.json']:
    ss = sorted({s for s in strings(json.load(open(f, encoding='utf-8'))) if cjk.search(s)})
    out += rng.sample(ss, min(300, len(ss)))
files = subprocess.run(['git', 'ls-files', 'postmortem/*.md', 'docs/*.md'], capture_output=True, text=True).stdout.split()
lines = []
for f in sorted(files):
    for l in open(f, encoding='utf-8'):
        l = l.rstrip('\n')
        if len(re.findall(r'[一-鿿]', l)) >= 8:
            lines.append(l)
out += rng.sample(lines, 700)
# a few multi-line paragraphs
for _ in range(40):
    i = rng.randrange(len(lines) - 6)
    out.append(rng.choice(['\n', '\r\n', '\n\n']).join(lines[i:i + rng.randint(2, 6)]))

# 2. Synthetic lines.
surn = '王李张刘陈杨黄赵吴周徐孙马朱胡郭何高林罗郑梁谢宋唐许韩冯邓曹彭曾肖田董袁潘于蒋蔡余杜叶程苏魏吕丁任沈姚卢姜崔钟谭陆汪范金石廖贾夏韦付方白邹孟熊秦邱江尹薛闫段雷侯龙史陶黎贺顾毛郝龚邵万钱严覃武戴莫孔向汤欧阳司马'
given = '伟芳娜秀敏静丽强磊军洋勇艳杰娟涛明超秀兰霞平刚桂英华建国文辉力婷玉萍红鹏飞宇浩然子轩梓涵一诺欣怡雨泽思远晓峰嘉怡俊熙瑾萱'
def name():
    return rng.choice(surn) + ''.join(rng.choice(given) for _ in range(rng.randint(1, 2)))
def han(n):
    return ''.join(chr(rng.randint(0x4e00, 0x9fa5)) for _ in range(n))
def words(n):
    return ''.join(rng.choice(han_words) for _ in range(n))
latin = ['iPhone', 'GPT-4o', 'v0.4.239', 'C++', 'C#', 'Node.js', 'a_b', 'x86_64', 'API', 'macOS', 'U.S.A.', 'e-mail',
         'foo@bar.com', 'https://alma.now/docs?q=1&x=2', '#123', '50%', '3.14', '2024', '1,000', '0x1F', 'AT&T',
         'k8s', 'Wi-Fi', 'α', 'Ω', 'café', 'naïve', 'Straße']
punct = list('，。、！？；：“”‘’（）《》【】…—·「」『』〜～.,!?;:()[]{}"\'/-_+=*&^%$#@~`|<>')
emoji = ['😀', '👍🏽', '👨‍👩‍👧', '🇨🇳', '❤️', '🎉', '✅', '🚀', '1️⃣', '☃']
spaces = [' ', '  ', '\t', '\n', '\r\n', '　', ' ', ' ', '\r', '​']
fullw = ['ＡＢＣ', '１２３', 'ｈｅｌｌｏ', '％', '＃']
kana_h = [chr(c) for c in range(0x3041, 0x3097)]
kana_k = [chr(c) for c in range(0x30a1, 0x30fb)] + ['ー', '・']
hangul = lambda n: ''.join(chr(rng.randint(0xac00, 0xd7a3)) for _ in range(n))
rare = lambda: chr(rng.choice([rng.randint(0x3400, 0x4dbf), rng.randint(0x9fd6, 0x9fff), rng.randint(0xf900, 0xfaff),
                               rng.randint(0x20000, 0x2a6df), rng.randint(0x2a700, 0x2b73f), rng.randint(0x2f800, 0x2fa1f)]))
templates = [
    lambda: words(rng.randint(1, 10)),
    lambda: han(rng.randint(2, 30)),
    lambda: f'我和{name()}去了{words(1)}，见到了{name()}。',
    lambda: f'{name()}说：“{words(rng.randint(2, 6))}”',
    lambda: words(2) + rng.choice(latin) + words(2) + rng.choice(punct) + str(rng.randint(0, 99999)),
    lambda: rng.choice(latin) + rng.choice(spaces) + han(rng.randint(1, 6)) + rng.choice(spaces) + rng.choice(latin),
    lambda: words(rng.randint(1, 3)) + rng.choice(emoji) + words(rng.randint(1, 3)) + rng.choice(emoji),
    lambda: ''.join(rng.choice(kana_h) for _ in range(rng.randint(1, 12))) + words(1) + ''.join(rng.choice(kana_k) for _ in range(rng.randint(1, 8))),
    lambda: hangul(rng.randint(1, 8)) + ' ' + words(1) + hangul(2),
    lambda: words(1) + rare() + han(2) + rare() + rare() + words(1),
    lambda: ''.join(rng.choice(fullw) + words(1) for _ in range(rng.randint(1, 3))),
    lambda: str(rng.randint(1900, 2100)) + '年' + str(rng.randint(1, 12)) + '月' + str(rng.randint(1, 28)) + '日' + words(2),
    lambda: words(1) + str(rng.random() * 100)[:5] + '%' + words(1) + rng.choice(['3.5', '1.2.3', 'a.b', '12%', '7x']) + han(3),
    lambda: rng.choice(spaces).join(words(rng.randint(1, 3)) for _ in range(rng.randint(2, 5))),
    lambda: ''.join(rng.choice([words(1), han(1), rng.choice(punct), rng.choice(latin), rng.choice(spaces), rng.choice(emoji),
                                rng.choice(kana_k), hangul(1), rare(), name()]) for _ in range(rng.randint(3, 25))),
    lambda: name() + name() + han(1) + name(),
    lambda: rng.choice(han_words),
    lambda: han(1),
    lambda: rng.choice(latin) + '-' + han(2) + '_' + words(1) + '.' + han(1) + '+' + '#' + '&' + '%' + han(1),
]
while len(out) < 4000:
    out.append(rng.choice(templates)())
# fixed edge cases
out += ['', ' ', '中', '中文', '　', 'abc', '\n中\n', '中华人民共和国武汉市长江大桥', '小明硕士毕业于中国科学院计算所',
        '我们中出了一个叛徒', '南京市长江大桥', '他来到了网易杭研大厦', '工信处女干事每月经过下属科室都要亲口交代24口交换机等技术性器件的安装工作',
        '永和服装饰品有限公司', '结婚的和尚未结婚的', 'カタカナ', 'ひらがな', '한국어', '㐀㐁', '鿖鿗', '𠀀𠀁中文']
with open('server-go/internal/jieba/testdata/inputs.jsonl', 'w', encoding='utf-8', newline='\n') as f:
    for s in out:
        f.write(json.dumps(s, ensure_ascii=False) + '\n')
print(len(out))
