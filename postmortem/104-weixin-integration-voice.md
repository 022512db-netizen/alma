# Postmortem: 微信渠道集成与语音消息发送问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-104 |
| **严重级别** | P1 - 高优先级（核心渠道功能异常，影响消息可达性与多媒体能力） |
| **影响范围** | 所有启用微信渠道集成的用户；尤其影响微信登录、消息收发、语音回复，以及图片/文件/视频等多媒体消息能力 |
| **发生时间** | 2026-04-02 21:58 ~ 2026-04-03 22:07 |
| **持续时间** | 约 24 小时 9 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故发生在微信渠道集成功能上线后的快速迭代过程中。初始版本基于 `weixin-agent-sdk` 实现微信接入，但该方案在 Alma 现有的异步生成、WebSocket 转发、多媒体处理链路中存在架构不匹配问题，导致实际使用中出现多类故障：二维码登录流程不稳定、消息桥接复杂且可靠性不足、部分消息格式会触发模型消息转换异常、微信端无法正确处理 Markdown 输出、语音回复虽然接口返回成功但在微信侧被静默丢弃，以及多媒体发送能力不完整。  
这些问题集中表现为：用户能够在设置页看到微信入口，但登录、收消息、发语音、多媒体回复等关键能力不稳定或直接失效；尤其是语音回复问题具有较强迷惑性——服务端收到 200 响应，但用户在微信中看不到任何语音结果，形成“成功假象”。事故影响了微信渠道作为新接入平台的可用性，也暴露出第三方平台协议约束验证不足、发送能力假设错误、以及渠道适配层设计未充分贴合实际 API 行为等问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-02 | feat(channels): add WeChat channel integration via weixin-agent-sdk (#273) | `6d0b3df5` |
| 2026-04-03 | feat(weixin): rewrite WeChat integration with direct API calls and full multimedia support | `0ca4b80c` |
| 2026-04-03 | fix(weixin): send voice as MP3 file instead of raw OGG | `f997da7b` |

## 根因分析

### 核心问题：集成方案对第三方平台能力模型的假设错误

事故的根本原因并不是单一代码缺陷，而是**初始微信渠道接入方案与实际 iLink Bot API 能力模型不一致**。首个实现依赖 `weixin-agent-sdk`，而该 SDK 提供的是偏同步、终端导向的 Agent 接口；Alma 的渠道系统则需要更强的异步控制、多媒体解密/上传、流式生成协调、状态持久化与前端可观测性。  
随着真实场景验证，团队发现：

1. **登录链路假设错误**：依赖 SDK 的终端二维码拦截方式，不适合 Electron 设置页场景。
2. **消息收发链路抽象错误**：SDK 的同步 `chat(request) -> Promise<ChatResponse>` 接口与 Alma 的流式生成机制之间存在天然张力。
3. **媒体能力假设错误**：微信 API 对入站/出站媒体类型支持并不对称，尤其**出站 VOICE 类型并不真正可用**。
4. **文本格式假设错误**：模型默认输出的 Markdown 不适合微信端展示。
5. **异常输入防御不足**：渠道数据中存在异常消息结构时，模型消息转换链路会崩溃。

以下按具体问题拆解。

---

### 问题 1: 基于 `weixin-agent-sdk` 的登录与消息循环方案不适配 Electron 渠道场景

**文件**: `electron/channels/weixin-bot.ts`

**问题**：  
初始实现完全依赖 `weixin-agent-sdk` 的 `login / start / logout / isLoggedIn` 能力，并通过 monkey-patch `qrcode-terminal` 的方式截获二维码内容。这种做法存在多个问题：

- SDK 登录流程偏命令行终端，不是为 GUI 设置页设计；
- 二维码依赖终端输出劫持，链路脆弱，难以稳定展示“生成中 / 已过期 / 已扫码”等状态；
- 消息处理主循环由 SDK 接管，Alma 很难在底层实现更细粒度的轮询、聚合、重试、媒体下载解密与上下文管理；
- 持久化状态、游标、凭据管理都间接依赖 SDK，导致故障定位和恢复能力较弱。

```typescript
// 问题代码
import { login, logout, isLoggedIn, start } from 'weixin-agent-sdk';
import type { Agent, ChatRequest, ChatResponse } from 'weixin-agent-sdk';

private loginPromise: Promise<string> | null = null;

async startLogin(): Promise<void> {
    if (this.loginPromise) {
        debugLog('[WeixinBot] Login already in progress');
        return;
    }

    this.capturedQrUrl = null;
    this.qrExpired = false;

    // eslint-disable-next-line @typescript-eslint/no-var-requires
    const qrTerminal = require('qrcode-terminal');
    const target = qrTerminal.default ?? qrTerminal;
    const origGenerate = target.generate;
    target.generate = (text: string, opts: unknown, cb?: (qr: string) => void) => {
        this.capturedQrUrl = text;
        debugLog('[WeixinBot] Captured QR URL:', text);
        target.generate = origGenerate;
        origGenerate.call(target, text, opts, cb);
    };

    this.loginPromise = login({
        log: (msg: string) => debugLog('[WeixinBot:login]', msg),
    });
}

async start(): Promise<void> {
    if (this.running) {
        debugLog('[WeixinBot] Already running');
        return;
    }

    if (isLoggedIn()) {
        this.loggedIn = true;
    }

    if (!this.loggedIn) {
        debugLog('[WeixinBot] Not logged in, call startLogin() first');
        return;
    }

    const agent: Agent = {
        chat: async (request: ChatRequest): Promise<ChatResponse> => {
            return await this.onMessage(request.conversationId, request.text, request.media);
        },
    };

    start(agent, {
        abortSignal: this.abortController.signal,
        log: (msg: string) => debugLog('[WeixinBot:loop]', msg),
    }).catch(err => {
        this.running = false;
    });
}
```

**修复**：  
在 `0ca4b80c` 中，团队移除了 `weixin-agent-sdk` 依赖，改为直接对接 iLink Bot API，并自行实现：

- 二维码获取与状态轮询；
- 凭据持久化；
- 游标保存与消息轮询；
- 媒体下载、加解密、上传；
- 与 Alma 生成链路更贴合的消息处理接口。

这使微信渠道从“依赖 SDK 适配”转为“直接掌控 API 行为”，显著提升可观测性、可调试性和可修复性。

```typescript
// 修复代码
import * as crypto from 'crypto';

interface WeixinCredentials {
    bot_token: string;
    base_url: string;
    bot_id: string;
    user_id: string;
}

interface QrCodeResponse {
    ret: number;
    qrcode: string;
    qrcode_img_content: string;
}

interface QrStatusResponse {
    errcode: number;
    errmsg: string;
    status: string; // "wait" | "scaned" | "confirmed" | "expired"
    bot_token?: string;
    ilink_bot_id?: string;
    baseurl?: string;
    ilink_user_id?: string;
}

function saveCredentials(creds: WeixinCredentials): void {
    const dir = stateDir();
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(path.join(dir, 'credentials.json'), JSON.stringify(creds, null, 2), 'utf-8');
    try {
        fs.chmodSync(path.join(dir, 'credentials.json'), 0o600);
    } catch {
        /* ignore */
    }
}

function loadCredentials(): WeixinCredentials | null {
    try {
        const data = fs.readFileSync(path.join(stateDir(), 'credentials.json'), 'utf-8');
        const creds = JSON.parse(data) as WeixinCredentials;
        return creds.bot_token ? creds : null;
    } catch {
        return null;
    }
}

async function apiGet(url: string, headers?: Record<string, string>): Promise<any> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), QR_FETCH_TIMEOUT_MS);
    try {
        const res = await fetch(url, {
            method: 'GET',
            headers: { 'X-WECHAT-UIN': randomWechatUIN(), ...headers },
            signal: controller.signal,
        });
        const text = await res.text();
        if (!res.ok) throw new Error(`HTTP ${res.status}: ${text}`);
        return JSON.parse(text);
    } finally {
        clearTimeout(timer);
    }
}

async function apiPost(baseUrl: string, endpoint: string, body: any, token: string): Promise<any> {
    const bodyStr = JSON.stringify(body);
    const url = `${baseUrl}${endpoint}`;
    const verbose = !endpoint.includes('getupdates');
    if (verbose) debugLog('[WeixinAPI] POST', endpoint);
    const res = await fetch(url, {
        method: 'POST',
        headers: {
            Authorization: `Bearer ${token}`,
            AuthorizationType: 'ilink_bot_token',
            'X-WECHAT-UIN': randomWechatUIN(),
            'Content-Type': 'application/json',
        },
        body: bodyStr,
    });
    const text = await res.text();
    if (verbose) debugLog('[WeixinAPI] POST', endpoint, '->', res.status, text.substring(0, 300));
    if (!res.ok) throw new Error(`HTTP ${res.status}: ${text}`);
    return JSON.parse(text);
}
```

---

### 问题 2: 渠道消息接口过于简化，无法支撑真实微信多媒体与上下文场景

**文件**: `electron/channels/weixin-bot.ts`

**问题**：  
初始消息处理接口只接受单一文本和一个可选媒体对象：

```typescript
// 问题代码
export interface WeixinMessageHandler {
    (
        conversationId: string,
        text: string,
        media?: { type: 'image' | 'audio' | 'video' | 'file'; filePath: string; mimeType: string; fileName?: string }
    ): Promise<ChatResponse>;
}
```

这个接口存在明显局限：

- 无法表达一条消息中包含多个媒体；
- 无法携带渠道上下文令牌（如 `contextToken`）；
- 无法区分“文本回复”“媒体文件回复”“语音回复”这些不同出站路径；
- 无法建模引用消息（`ref_msg`）、合并消息、语音转写回退等真实微信场景。

结果是初始桥接层只能勉强完成“文本转发”，对复杂消息支持不足。

**修复**：  
在 `0ca4b80c` 中，消息处理接口被重构为更贴合渠道语义的模型：

```typescript
// 修复代码
export interface MediaAttachment {
    type: 'image' | 'audio' | 'video' | 'file';
    buffer: Buffer;
    mimeType: string;
    fileName?: string;
}

export interface WeixinReply {
    text?: string;
    /** File paths of media to send back (image/video/file) */
    mediaFiles?: string[];
    /** Audio buffer to send as voice file (.ogg) */
    voiceBuffer?: Buffer;
}

export interface WeixinMessageHandler {
    (conversationId: string, text: string, contextToken: string, media?: MediaAttachment[]): Promise<WeixinReply>;
}
```

这次修复将渠道输入输出协议升级为：

- **输入**：支持多媒体数组、二进制 buffer、上下文令牌；
- **输出**：支持文本、多媒体文件路径、语音 buffer 分开处理；
- 为后续的消息合并、引用消息、TTS、媒体发送等能力打下基础。

---

### 问题 3: 入站媒体与引用消息处理缺失，导致微信消息内容不完整甚至不可用

**文件**: `electron/channels/weixin-bot.ts`

**问题**：  
在初始实现中，微信消息主要依赖 SDK 回调中的简单 `request.text` / `request.media` 字段，缺乏对真实微信消息结构的完整解析，也没有能力处理：

- CDN 媒体下载；
- AES-128-ECB 解密；
- 图片、语音、视频、文件的统一抽象；
- `ref_msg` 引用消息；
- 语音消息文本转写回退；
- 连续消息合并与防抖。

这导致用户发来的非纯文本内容无法稳定传递给 AI，上下文信息也可能丢失。

```typescript
// 问题代码
const agent: Agent = {
    chat: async (request: ChatRequest): Promise<ChatResponse> => {
        this.lastEventTime = Date.now();
        debugLog('[WeixinBot] Received message:', {
            conversationId: request.conversationId,
            text: request.text?.substring(0, 100),
            hasMedia: !!request.media,
            mediaType: request.media?.type,
        });

        try {
            return await this.onMessage(request.conversationId, request.text, request.media);
        } catch (err) {
            debugLog('[WeixinBot] Handler error:', err instanceof Error ? err.message : err);
            return { text: 'Sorry, an error occurred while processing your message.' };
        }
    },
};
```

**修复**：  
`0ca4b80c` 直接接管微信 API 后，新增了媒体下载、解密、MIME 推断等底层能力，从而支持真实微信消息结构。

```typescript
// 修复代码
interface CDNMedia {
    encrypt_query_param?: string;
    aes_key?: string;
    full_url?: string;
}

interface RefMessage {
    message_item?: WeixinMessageItem;
    title?: string;
}

interface WeixinMessageItem {
    type: number; // 1=TEXT, 2=IMAGE, 3=VOICE, 4=VIDEO, 5=FILE
    text_item?: { text: string };
    image_item?: {
        media?: CDNMedia;
        aeskey?: string; // hex string, preferred over media.aes_key
    };
    voice_item?: { media?: CDNMedia; text?: string };
    file_item?: { media?: CDNMedia; file_name?: string };
    video_item?: { media?: CDNMedia };
    ref_msg?: RefMessage;
    file_name?: string;
    file_size?: number;
}

function parseAesKey(aesKeyRaw: string): Buffer {
    if (/^[0-9a-fA-F]{32}$/.test(aesKeyRaw)) {
        return Buffer.from(aesKeyRaw, 'hex');
    }
    const decoded = Buffer.from(aesKeyRaw, 'base64');
    if (decoded.length === 16) return decoded;
    if (decoded.length === 32 && /^[0-9a-fA-F]{32}$/.test(decoded.toString('ascii'))) {
        return Buffer.from(decoded.toString('ascii'), 'hex');
    }
    throw new Error(`Invalid AES key: ${aesKeyRaw}`);
}

function decryptAesEcb(ciphertext: Buffer, key: Buffer): Buffer {
    const decipher = crypto.createDecipheriv('aes-128-ecb', key, null);
    return Buffer.concat([decipher.update(ciphertext), decipher.final()]);
}

async function downloadCdnMedia(media: CDNMedia | undefined, hexAesKey?: string): Promise<Buffer | null> {
    if (!media) return null;
    if (!media.encrypt_query_param && !media.full_url) return null;

    try {
        const url = media.full_url || `${CDN_BASE_URL}/download?encrypted_query_param=${encodeURIComponent(media.encrypt_query_param!)}`;
        const aesKeyBase64 = hexAesKey ? Buffer.from(hexAesKey, 'hex').toString('base64') : media.aes_key;

        debugLog('[WeixinBot] CDN downloading:', url.substring(0, 120));
        const res = await fetch(url);
        if (!res.ok) {
            const body = await res.text().catch(() => '');
            debugLog('[WeixinBot] CDN download failed:', res.status, body.substring(0, 200));
            return null;
        }
        const encrypted = Buffer.from(await res.arrayBuffer());
        debugLog('[WeixinBot] CDN downloaded:', encrypted.length, 'bytes');

        if (aesKeyBase64) {
            const key = parseAesKey(aesKeyBase64);
            const decrypted = decryptAesEcb(encrypted, key);
            debugLog('[WeixinBot] CDN decrypted:', decrypted.length, 'bytes, magic:', decrypted.slice(0, 4).toString('hex'));
            return decrypted;
        }
        return encrypted;
    } catch (err) {
        debugLog('[WeixinBot] CDN error:', err instanceof Error ? err.message : err);
        return null;
    }
}
```

这次修复实质上补齐了微信作为“富媒体渠道”所需的底座能力。

---

### 问题 4: 微信端文本渲染能力与模型输出格式不匹配

**文件**: `electron/channels/weixin-bot.ts`

**问题**：  
模型默认输出经常包含 Markdown，而微信端并不支持良好的 Markdown 渲染。如果直接发送，会出现：

- 代码块标记、标题符号、链接语法原样展示；
- 用户可读性下降；
- 工具输出和说明文本看起来“像源码而不是答案”。

初始版本还曾移除过对系统前缀的注入，但没有从根本上解决“微信端需要纯文本输出”的问题。

**修复**：  
`0ca4b80c` 中新增 Markdown 转纯文本函数，并在微信渠道侧使用更适合该平台的输出格式。

```typescript
// 修复代码
function markdownToPlainText(md: string): string {
    let s = md;
    s = s.replace(/^```[a-zA-Z]*\s*$/gm, '');
    s = s.replace(/^#{1,6}\s+(.+)$/gm, '$1');
    s = s.replace(/\*{1,3}([^*]+)\*{1,3}/g, '$1');
    s = s.replace(/_{1,3}([^_]+)_{1,3}/g, '$1');
    s = s.replace(/`([^`]+)`/g, '$1');
    s = s.replace(/\[([^\]]+)\]\(([^)]+)\)/g, '$1 ($2)');
    s = s.replace(/!\[([^\]]*)\]\([^)]+\)/g, '$1');
    s = s.replace(/\n{3,}/g, '\n\n');
    return s.trim();
}
```

这说明渠道适配不能假设“统一模型输出可直接投递到所有平台”，而应显式做平台格式降级或转换。

---

### 问题 5: 出站语音能力假设错误，VOICE 类型消息被静默丢弃

**文件**: `electron/channels/weixin-bot.ts`

**问题**：  
微信集成在 `0ca4b80c` 中虽然实现了语音能力，但仍假设“音频缓冲写成 `.ogg` 文件后作为附件发送”足以满足用户侧播放体验。随后验证发现，更深层问题是：**iLink Bot API 并不真正支持出站 VOICE 类型**，即使接口返回 200，消息也可能被微信侧静默丢弃。  
这属于典型的“第三方 API 返回成功但业务语义失败”问题。

```typescript
// 问题代码
export interface WeixinReply {
    text?: string;
    /** File paths of media to send back (image/video/file) */
    mediaFiles?: string[];
    /** Audio buffer to send as voice file (.ogg) */
    voiceBuffer?: Buffer;
}

/**
 * Send a voice message to a WeChat user.
 * Saves audio to temp file and sends as FILE attachment (ogg).
 * WeChat iLink Bot API doesn't reliably support VOICE type for outbound,
 * so we send as a downloadable audio file instead.
 */
async sendVoiceMessage(toUserID: string, audioBuffer: Buffer): Promise<void> {
    if (!this.credentials) return;

    // Save audio to temp file and send as regular file
    const tmpPath = path.join(os.tmpdir(), `alma-voice-${Date.now()}.ogg`);
    fs.writeFileSync(tmpPath, audioBuffer);
    try {
        await this.sendMediaMessage(toUserID, tmpPath);
        debugLog('[WeixinBot] Voice file sent to', toUserID);
    } finally {
        try {
            fs.unlinkSync(tmpPath);
        } catch {
            /* ignore */
        }
    }
}
```

**修复**：  
在 `f997da7b` 中，团队基于实际测试确认 VOICE 不可用后，改为将语音转换为 MP3 文件发送，无法转换时才回退为 OGG 文件。  
这次修复的关键不只是“换格式”，而是**承认并绕开平台限制**：不再尝试伪装成微信语音气泡，而是退化为用户可下载/可播放的音频文件。

```typescript
// 修复代码
export interface WeixinReply {
    text?: string;
    /** File paths of media to send back (image/video/file) */
    mediaFiles?: string[];
    /** Audio buffer to send as MP3 file attachment (voice bubbles not supported by iLink Bot API) */
    voiceBuffer?: Buffer;
}

/**
 * Send a voice message to a WeChat user.
 * iLink Bot API does not support outbound VOICE type (silently dropped),
 * so we convert to MP3 and send as a playable file attachment.
 */
async sendVoiceMessage(toUserID: string, audioBuffer: Buffer): Promise<void> {
    if (!this.credentials) return;

    const ts = Date.now();
    const tmpInput = path.join(os.tmpdir(), `alma-voice-in-${ts}`);
    const tmpMp3 = path.join(os.tmpdir(), `alma-voice-${ts}.mp3`);

    fs.writeFileSync(tmpInput, audioBuffer);
    try {
        const { execFileSync } = await import('child_process');
        execFileSync('ffmpeg', ['-i', tmpInput, '-c:a', 'libmp3lame', '-b:a', '128k', '-y', tmpMp3], {
            timeout: 30_000,
        });
        await this.sendMediaMessage(toUserID, tmpMp3);
        debugLog('[WeixinBot] Voice MP3 sent to', toUserID);
    } catch {
        const tmpOgg = path.join(os.tmpdir(), `alma-voice-${ts}.ogg`);
        fs.writeFileSync(tmpOgg, audioBuffer);
        try {
            await this.sendMediaMessage(toUserID, tmpOgg);
            debugLog('[WeixinBot] Voice file sent to', toUserID);
        } finally {
            try {
                fs.unlinkSync(tmpOgg);
            } catch {
                /* ignore */
            }
        }
    } finally {
        try {
            fs.unlinkSync(tmpInput);
        } catch {
            /* ignore */
        }
        try {
            fs.unlinkSync(tmpMp3);
        } catch {
            /* ignore */
        }
    }
}
```

---

### 问题 6: 媒体发送类型映射与平台能力验证不足

**文件**: `electron/channels/weixin-bot.ts`

**问题**：  
初始实现中的媒体发送逻辑虽然对图片/视频/文件做了类型判断，但对平台实际支持矩阵验证不充分，尤其是“音频作为何种类型上传与发送”的行为没有在设计时验证完整。  
这也是后续语音发送问题之所以发生的重要背景。

```typescript
// 问题代码
// Determine upload media type
let mediaType: number; // 1=IMAGE, 2=VIDEO, 3=FILE
if (mime.startsWith('image/')) mediaType = 1;
else if (mime.startsWith('video/')) mediaType = 2;
else mediaType = 3; // FILE
```

**修复**：  
在后续修正中，代码和注释都明确收敛到了平台实际支持的上传模型：只有 IMAGE / VIDEO / FILE 三类，不再将微信“语音回复”视为原生 VOICE 能力。

```typescript
// 修复代码
// Determine upload media type (1=IMAGE, 2=VIDEO, 3=FILE)
let mediaType: number;
if (mime.startsWith('image/')) mediaType = 1;
else if (mime.startsWith('video/')) mediaType = 2;
else mediaType = 3;
```

这一修改虽然表面上只是注释与整理，但本质是将系统能力定义从“按预期想象”修正为“按已验证事实实现”。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6d0b3df5` | feat(channels): add WeChat channel integration via weixin-agent-sdk (#273) |
| `0ca4b80c` | feat(weixin): rewrite WeChat integration with direct API calls and full multimedia support |
| `f997da7b` | fix(weixin): send voice as MP3 file instead of raw OGG |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **微信渠道不可稳定使用** | 高 | 新接入的微信渠道在登录、收发消息、消息循环稳定性方面存在显著不确定性 |
| **二维码登录体验异常** | 高 | 设置页中的扫码登录流程不稳定，用户可能无法顺利完成绑定 |
| **多媒体消息能力不完整** | 高 | 图片、语音、视频、文件等消息在部分场景下无法被正确接收、解析或回复 |
| **语音回复丢失** | 严重 | 服务端返回成功但微信侧消息被静默丢弃，用户感知为“没有收到回复” |
| **文本可读性下降** | 中 | Markdown 直接发送到微信，导致格式符号裸露、展示混乱 |
| **模型处理链路异常** | 中 | 异常消息结构可能导致消息转换崩溃，影响回复生成 |
| **用户信任受损** | 中 | “接口成功但用户未收到消息”的假成功会显著削弱用户对渠道稳定性的信任 |

## 经验教训

### 1. 第三方渠道接入必须以“实测能力矩阵”为准，不能依赖文档或 SDK 抽象推断

本次事故最核心的教训是：渠道平台的“接口成功”不等于“用户可见成功”。尤其是媒体、语音、登录这类平台差异极大的能力，必须通过真实端到端验证建立能力矩阵，而不是仅依据 SDK 抽象或接口响应码做设计。

**行动项**: 为每个新渠道建立《能力验证清单》，覆盖登录、文本、图片、语音、视频、文件、引用消息、异常输入、超时与失败回退。

### 2. GUI 产品不应强依赖面向 CLI 的 SDK 交互模型

`weixin-agent-sdk` 的终端二维码、同步 Agent 接口与 Electron 设置页、流式生成场景天然不匹配。通过 monkey-patch 终端输出实现 GUI 登录，是高脆弱度方案。

**行动项**: 对所有渠道 SDK 进行“交互模式适配性评估”；若 SDK 核心假设与产品架构不一致，优先选择直连 API 而非深度 patch。

### 3. 渠道适配层必须显式建模“平台差异”，不能假设统一消息协议即可通用

微信与 Telegram、Discord、飞书在消息格式、媒体能力、文本渲染、回复语义上差异巨大。将统一模型直接下发会导致格式错乱、消息失败或能力降级不透明。

**行动项**: 建立渠道适配规范，明确每个平台的：
- 输入解析模型；
- 输出渲染规则；
- 支持的媒体矩阵；
- 降级策略；
- 错误可观测机制。

### 4. 对“静默失败”的平台行为必须增加业务层确认与告警

语音消息问题之所以严重，是因为 HTTP 200 掩盖了业务失败。仅依赖接口状态码会产生错误的健康判断。

**行动项**: 为媒体发送链路增加业务级发送确认日志、失败分类和可观测埋点，区分“接口成功”“平台接受”“用户可见成功”。

## 预防措施

### 短期
- [ ] 为微信渠道补充端到端集成测试，覆盖二维码登录、文本收发、图片/文件/视频/语音发送
- [ ] 为语音发送增加 ffmpeg 可用性检测与明确降级提示
- [ ] 为微信消息发送增加结果分类日志，标记文本、文件、语音回退、平台丢弃等状态
- [ ] 为设置页增加更明确的登录状态展示：二维码生成中、已扫码、已确认、已过期
- [ ] 补充异常消息结构防御测试，避免 `role: undefined` 一类脏数据导致链路崩溃

### 长期
- [ ] 建立统一的渠道能力注册表，按平台声明支持的消息类型、渲染规则与回退策略
- [ ] 将媒体下载、解密、上传、转码抽象为可复用的渠道媒体服务层
- [ ] 建立新渠道上线前的“沙箱验证流程”，要求真实账号、多终端、多媒体完整验收
- [ ] 对第三方渠道引入可观测性标准：登录成功率、发送可达率、媒体发送成功率、静默失败率
- [ ] 在架构层区分“平台原生能力”和“产品层模拟能力”，避免未来再次把文件发送误判为原生语音能力

## 相关文档

- `electron/channels/channel-mapping.ts` - 渠道平台枚举与会话映射，新增 `weixin` 平台支持
- `electron/channels/weixin-bot.ts` - 微信 Bot 主实现，包含登录、轮询、媒体下载/上传、语音发送逻辑
- `electron/channels/weixin-bridge.ts` - 微信与 Alma 生成链路的桥接层
- `electron/database-schema.ts` - 数据库平台枚举扩展，加入 `weixin`
- `electron/server.ts` - 微信渠道初始化、重启、状态查询、二维码、登出等 API 入口
- `src/components/settings/ChannelWorkspaceBindings.tsx` - 渠道与工作区绑定配置界面
- `src/components/settings/ChannelsSettings.tsx` - 渠道设置总入口，新增微信标签页
- `src/components/settings/WeixinSettings.tsx` - 微信设置页面，含启用、二维码登录、状态展示
- `src/services/settingsApiService.ts` - 前端调用微信设置相关 API 的服务层
- `src/types/index.ts` - 前端类型定义扩展，支持微信渠道相关类型
- `package.json` - 微信依赖引入与后续依赖调整
- `pnpm-lock.yaml` - 锁文件更新，反映依赖切换与移除