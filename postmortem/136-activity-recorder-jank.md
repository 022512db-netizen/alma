# Postmortem: 活动记录器性能卡顿优化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-136 |
| **严重级别** | P1 - 高优先级（明显影响交互流畅性，但不涉及数据损坏） |
| **影响范围** | 启用 Activity Recorder 的桌面端用户；尤其是在主进程执行屏幕捕获、JPEG 编码、视觉轮询以及后台分析/向量化任务期间的用户 |
| **发生时间** | 2026-05-30 05:44 ~ 2026-05-30 16:12 |
| **持续时间** | 约 10 小时 28 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故的核心问题是：**活动记录器（Activity Recorder）的多个高频、重 CPU、且同步执行的任务运行在 Electron 主进程中，与 UI 响应共享同一执行线程，导致录制期间出现明显卡顿（jank）**。

问题主要集中在三个路径：

1. **截图去重哈希路径过重**：每次捕获尝试都对位图逐像素执行 `BigInt` 版 FNV 哈希计算，即使最终判定为重复截图，这部分同步 CPU 开销也已经发生。
2. **视觉变更轮询过于激进**：固定频率调用 `desktopCapturer.getSources()`，而该调用本质上会抓取整屏，与 GPU/合成器竞争资源；即使屏幕静止、用户空闲、或刚刚已有输入触发捕获，依然持续运行。
3. **回退路径 JPEG 编码阻塞主进程**：在 Windows/Linux 或 macOS 无原生守护进程路径下，`nativeImage.toJPEG()` 同步执行，单帧可能阻塞主进程 20–60ms。
4. **后台 ML 任务缺乏“用户活跃期让行”机制**：Analyzer 与 Embedder 按固定定时器运行，即使用户正在持续点击、输入或切换界面，依然会触发模型加载、推理以及 JS 预处理/后处理。

对用户而言，表现为：

- 启用活动记录时，应用窗口交互变慢；
- 输入、点击、切换界面时出现偶发掉帧或短暂停顿；
- 长时间开启记录器、尤其在空闲桌面或持续活跃操作场景下，主进程负载维持偏高；
- 在非 macOS 守护进程路径上，截图保存阶段的卡顿更明显。

虽然该问题未造成数据错误或安全风险，但直接影响核心交互流畅性，属于高优先级性能事故。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-30 05:44 | 优化捕获链路：替换 BigInt 哈希、引入自适应视觉轮询 | `474b5f79` |
| 2026-05-30 16:12 | 将 JPEG 编码移出主线程，并让后台 ML 在用户活跃期让行 | `e57ae06d` |

## 根因分析

### 核心问题：Electron 主进程承担了过多同步热路径工作

Activity Recorder 的设计中，屏幕捕获、去重、图片编码，以及部分后台分析协调逻辑均位于 Electron 主进程。由于主进程同时承担应用交互相关职责，任何高频同步计算、阻塞式编码、或过于积极的定时轮询，都会直接转化为 UI 卡顿。

从两次修复可以看出，事故并非单点 bug，而是多个性能热点叠加：

- **同步逐像素 BigInt 运算**
- **固定频率整屏抓取**
- **同步 JPEG 编码**
- **用户交互期间仍运行后台 ML 周期任务**

这些问题共同导致主进程在录制开启时更容易被“挤满”，最终表现为应用不流畅。

---

### 问题 1: 去重哈希在主进程中使用逐像素 BigInt 运算

**文件**: `electron/services/activityRecorderService.ts`

**问题**：截图去重使用灰度图哈希作为快速判重键，但原实现采用 64 位 FNV，并在每个像素上执行 `BigInt` 乘法、异或和掩码。由于该逻辑运行在主进程，并且每次捕获尝试（包括最终被判为重复的截图）都会执行，因此在高频采样场景下造成显著 CPU 阻塞。

```typescript
// 问题代码
function fnv1aGrayscaleHash(bitmap: Buffer): string {
    // FNV-64 basis: 0xcbf29ce484222325 — we use two 32-bit halves to avoid BigInt overhead
    const prime = BigInt('0x100000001b3');
    let hash = BigInt('0xcbf29ce484222325');
    for (let i = 0; i < bitmap.length; i += 4) {
        // luminance-ish: (r*77 + g*150 + b*29) >> 8
        const gray = (bitmap[i] * 77 + bitmap[i + 1] * 150 + bitmap[i + 2] * 29) >>> 8;
        hash = (hash ^ BigInt(gray)) & BigInt('0xffffffffffffffff');
        hash = (hash * prime) & BigInt('0xffffffffffffffff');
    }
    return hash.toString(16).padStart(16, '0');
}
```

**修复**：将哈希改为 **32 位 FNV-1a**，使用 `Math.imul` 执行整数乘法。该哈希仅用于“精确重复的快速路径”，后续仍有 histogram 与 pixel-diff 作为更稳健的去重层，因此 32 位碰撞风险可以接受。这样将逐像素运算从 `BigInt` 降为普通整数运算，显著降低主进程热路径负担。

```typescript
// 修复代码
function fnv1aGrayscaleHash(bitmap: Buffer): string {
    // 32-bit FNV-1a via Math.imul. The previous implementation did a BigInt
    // multiply + xor + mask *per pixel*, which is ~10-50x slower than integer
    // math and ran synchronously on the Electron main process for every capture
    // attempt (including duplicates) — a real source of UI jank. A 32-bit hash
    // is plenty here: it's only an exact-duplicate fast path; the histogram +
    // pixel-diff layers are the real dedup safety net, so the rare 32-bit
    // collision simply falls through to them.
    let hash = 0x811c9dc5; // FNV-1a 32-bit offset basis
    for (let i = 0; i < bitmap.length; i += 4) {
        // luminance-ish: (r*77 + g*150 + b*29) >> 8
        const gray = (bitmap[i] * 77 + bitmap[i + 1] * 150 + bitmap[i + 2] * 29) >>> 8;
        hash ^= gray;
        hash = Math.imul(hash, 0x01000193); // FNV-1a 32-bit prime
    }
    return (hash >>> 0).toString(16).padStart(8, '0');
}
```

**根因深层分析**：

- 选择了“精度过剩”的实现方案：对仅用于 fast-path dedup 的哈希使用高成本 BigInt。
- 性能敏感逻辑被放在主进程同步执行，缺少预算控制。
- 没有充分区分“关键安全路径”与“性能优化路径”的成本模型。

---

### 问题 2: 视觉变更检测固定轮询整屏抓取，缺乏冗余抑制与空闲退避

**文件**: `electron/services/activityRecorderService.ts`

**问题**：视觉变更检测采用固定周期 `setInterval`，每次都调用 `desktopCapturer.getSources()`。该调用会抓取整个屏幕，而不只是返回的小缩略图，因此会持续与 GPU/compositor 争用资源。原实现没有判断：

- 最近是否已发生输入驱动捕获；
- 用户是否处于空闲/离开状态；
- 是否应该对静态画面降低检查频率。

```typescript
// 问题代码
if (this.config.visualCheckIntervalMs > 0) {
    this.visualTimer = setInterval(() => {
        this.maybeCapture('visual_change', { dedupOnly: true }).catch(err => console.error('[ActivityRecorder] visual change error:', err));
    }, this.config.visualCheckIntervalMs);
}
```

**修复**：引入两层优化：

1. **刚发生输入驱动捕获时跳过视觉轮询**，避免重复抓屏；
2. **在 macOS 且启用了输入监控时，基于 `lastInputAt` 做几何退避**，用户长时间 idle/AFK 时只放行 1/N 的 tick，且 stride 上限为 `VISUAL_IDLE_MAX_STRIDE`。

同时新增状态字段和常量，以支撑空闲检测与退避逻辑。

```typescript
// 修复代码
const VISUAL_IDLE_MAX_STRIDE = 5;

private lastInputAt = 0;
private visualIdleTicks = 0;

if (this.config.visualCheckIntervalMs > 0) {
    const baseMs = this.config.visualCheckIntervalMs;
    // Idle backoff relies on `lastInputAt`, which is only populated by the
    // macOS input monitor. On other platforms the visual poll is one of the
    // few capture triggers, so we keep it at the fixed interval there.
    const inputTracked = process.platform === 'darwin' && this.config.enableInputMonitor;
    this.visualTimer = setInterval(() => {
        const now = Date.now();
        // Redundant with a just-taken input capture → skip.
        if (now - this.lastCaptureAttemptAt < baseMs) {
            this.visualIdleTicks = 0;
            return;
        }
        // Idle backoff: once there's been no input for a while, only let
        // 1 in N ticks through (N grows with idle time, capped).
        if (inputTracked) {
            const idleMs = now - this.lastInputAt;
            if (idleMs > this.config.idleThresholdMs) {
                this.visualIdleTicks++;
                const stride = Math.min(VISUAL_IDLE_MAX_STRIDE, 1 + Math.floor(idleMs / (baseMs * 4)));
                if (this.visualIdleTicks % stride !== 0) return;
            } else {
                this.visualIdleTicks = 0;
            }
        }
        this.maybeCapture('visual_change', { dedupOnly: true }).catch(err => console.error('[ActivityRecorder] visual change error:', err));
    }, baseMs);
}
```

以及输入事件到达时记录最近输入时间：

```typescript
// 修复代码
const session = this.ensureSession();
this.resetIdleTimer();
this.lastInputAt = ts;
```

**根因深层分析**：

- 将“低频轮询”默认视为廉价操作，但底层抓屏实际成本高于表面 API 语义。
- 缺少“事件驱动优先、轮询兜底”的设计原则。
- 没有把“用户活跃状态”纳入采集频率控制，导致系统在无收益场景下持续做高成本工作。

---

### 问题 3: JPEG 编码在主进程同步执行，导致每帧 20–60ms 阻塞

**文件**: `electron/services/activityRecorderService.ts`

**问题**：在 `desktopCapturer` 回退路径中，快照持久化直接调用 `nativeImage.toJPEG()`。该 API 为同步执行，编码每帧可能阻塞主进程 20–60ms，尤其在录制期间连续捕获时，用户感知到明显卡顿。

```typescript
// 问题代码
const jpegBuf = img.toJPEG(this.config.jpegQuality);
await fs.promises.writeFile(filePath, jpegBuf);
return { filePath, sizeBytes: jpegBuf.length };
```

**修复**：新增 JPEG 编码 worker，将位图、尺寸和质量参数异步发送到 `worker_thread` 中完成编码；若 worker 不可用，则自动回退到同步实现，保证功能兼容性不受影响。

```typescript
// 修复代码
let jpegBuf: Buffer;
try {
    const { width, height } = img.getSize();
    jpegBuf = await encodeJpeg(img.toBitmap(), width, height, this.config.jpegQuality);
} catch {
    jpegBuf = img.toJPEG(this.config.jpegQuality);
}
await fs.promises.writeFile(filePath, jpegBuf);
return { filePath, sizeBytes: jpegBuf.length };
```

同时在服务停止时主动关闭 worker：

```typescript
// 修复代码
this.prevHistogram = null;
this.prevHashHex = null;
this.lastCaptureAttemptAt = 0;
shutdownJpegWorker();
```

**根因深层分析**：

- 对原生 API 的同步语义缺少性能隔离，默认在主线程直接调用。
- 回退路径未按“最坏平台”评估性能，而是在非首选平台上遗留了阻塞实现。
- 之前的实现更关注“编码完成”，未关注“编码在哪个线程完成”。

---

### 问题 4: 缺少专用异步编码基础设施，导致回退路径无法脱离主线程

**文件**: `electron/workers/jpegEncoder.worker.ts`、`electron/workers/jpegEncoderClient.ts`、`electron.vite.config.ts`

**问题**：原系统没有为主进程 CPU 密集型图片编码提供标准 worker 基础设施，因此只能在主进程同步调用 `toJPEG()`。此外，Electron 主包为 ESM，worker 文件路径解析和构建产物输出也需要额外支持，否则无法可靠加载独立 worker bundle。

由于原始实现不存在对应代码，问题表现为“缺失能力”，即**架构层面未为 CPU 密集型处理预留隔离机制**。

**修复**：

1. 新增 `jpegEncoder.worker.ts`，在 worker 线程中执行：
   - `BGRA -> RGBA` 通道转换；
   - `jpeg-js` 纯 JS 编码；
   - 通过 transferable buffer 返回结果，减少拷贝。
2. 新增 `jpegEncoderClient.ts`：
   - 维护单个持久 worker；
   - 通过请求队列/ID 映射管理并发请求；
   - 使用 `import.meta.url` 解析 ESM 下 worker 路径；
   - worker 不可用时显式 reject，交由调用方降级。
3. 在 `electron.vite.config.ts` 中将 worker 作为 main bundle 独立入口输出。

```typescript
// 修复代码
// electron.vite.config.ts
input: {
    index: path.resolve(__dirname, 'electron/main.ts'),
    // Worker threads — emitted as standalone bundles next to the
    // main entry so they can be loaded via `new Worker(__dirname/…)`.
    'jpegEncoder.worker': path.resolve(__dirname, 'electron/workers/jpegEncoder.worker.ts'),
},
```

```typescript
// 修复代码
// electron/workers/jpegEncoder.worker.ts
import { parentPort } from 'node:worker_threads';
import jpeg from 'jpeg-js';

interface EncodeRequest {
    id: number;
    /** Raw pixel buffer from Electron `nativeImage.toBitmap()` — BGRA order. */
    bitmap: ArrayBuffer;
    width: number;
    height: number;
    /** JPEG quality 1-100. */
    quality: number;
}

if (!parentPort) {
    throw new Error('jpegEncoder.worker must be run as a worker_thread');
}

parentPort.on('message', (req: EncodeRequest) => {
    try {
        const src = new Uint8Array(req.bitmap);
        // Electron's toBitmap() returns BGRA; jpeg-js expects RGBA. Swap R/B
        // in place (the buffer was transferred to us, so mutation is safe).
        for (let i = 0; i < src.length; i += 4) {
            const b = src[i];
            src[i] = src[i + 2];
            src[i + 2] = b;
        }
        const encoded = jpeg.encode({ data: Buffer.from(src.buffer), width: req.width, height: req.height }, req.quality);
        const out = encoded.data;
        // Transfer the encoded buffer back to avoid a copy.
        const ab = out.buffer.slice(out.byteOffset, out.byteOffset + out.byteLength) as ArrayBuffer;
        parentPort!.postMessage({ id: req.id, ok: true, jpeg: ab }, [ab]);
    } catch (err) {
        parentPort!.postMessage({ id: req.id, ok: false, error: err instanceof Error ? err.message : String(err) });
    }
});
```

```typescript
// 修复代码
// electron/workers/jpegEncoderClient.ts
import { Worker } from 'node:worker_threads';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

interface Pending {
    resolve: (buf: Buffer) => void;
    reject: (err: Error) => void;
}

let worker: Worker | null = null;
let workerBroken = false;
let nextId = 1;
const pending = new Map<number, Pending>();

function workerPath(): string {
    // The worker is emitted alongside the bundled main entry (see
    // electron.vite.config.ts main.rollupOptions.input). The main bundle is ESM,
    // so resolve relative to import.meta.url (→ out/main) rather than __dirname,
    // which is undefined in ESM. Mirrors computerUseManager's path resolution.
    const dir = path.dirname(fileURLToPath(import.meta.url));
    return path.join(dir, 'jpegEncoder.worker.js');
}

function ensureWorker(): Worker | null {
    if (workerBroken) return null;
    if (worker) return worker;
    try {
        const w = new Worker(workerPath());
        w.on('message', (msg: { id: number; ok: boolean; jpeg?: ArrayBuffer; error?: string }) => {
            const p = pending.get(msg.id);
            if (!p) return;
            pending.delete(msg.id);
            if (msg.ok && msg.jpeg) p.resolve(Buffer.from(msg.jpeg));
            else p.reject(new Error(msg.error || 'jpeg encode failed'));
        });
        w.on('error', err => {
            // Fail every in-flight request and stop using the worker.
            workerBroken = true;
            worker = null;
            for (const [, p] of pending) p.reject(err);
            pending.clear();
        });
        w.on('exit', () => {
            worker = null;
            for (const [, p] of pending) p.reject(new Error('jpeg worker exited'));
            pending.clear();
        });
        worker = w;
        return w;
    } catch {
        workerBroken = true;
        return null;
    }
}
```

**根因深层分析**：

- 早期架构未建立“主进程同步重活必须可下放”的工程规范。
- 构建系统未预置 worker entry，导致性能优化门槛较高。
- 打包/路径解析复杂度（ESM、asar、独立 bundle）使得问题长期以同步方案存在。

---

### 问题 5: 后台 Analyzer / Embedder 固定周期运行，未在用户活跃期让行

**文件**: `electron/server.ts`、`electron/services/activityAnalyzer.ts`、`electron/services/activityEmbedder.ts`、`electron/services/activityRecorderService.ts`

**问题**：Analyzer 和 Embedder 通过固定定时器周期执行。虽然 ONNX Runtime 推理本身不完全运行在主 JS 线程上，但模型加载、任务调度、以及部分 JS 预处理/后处理仍会占用 CPU 与事件循环。在用户正持续操作应用时，这些后台任务不应与交互竞争。

原有构造函数没有注入任何“用户活跃”判定，定时任务也未做跳过或延迟。

```typescript
// 问题代码
// electron/server.ts
this.activityAnalyzer = new ActivityAnalyzer(this.activityStore);
this.activityEmbedder = new ActivityEmbedder(this.activityStore);
```

```typescript
// 问题代码
// electron/services/activityAnalyzer.ts
constructor(
    private readonly store: ActivityStore,
    private readonly config: AnalyzerConfig = DEFAULT_ANALYZER_CONFIG
) {}

start(): void {
    if (this.timer) return;
    // First pass after 2 minutes
    setTimeout(() => this.runOnce().catch(err => console.error('[ActivityAnalyzer] first pass error:', err)), 120_000);
    this.timer = setInterval(() => {
        this.runOnce().catch(err => console.error('[ActivityAnalyzer] periodic error:', err));
    }, this.config.checkIntervalMs);
}
```

```typescript
// 问题代码
// electron/services/activityEmbedder.ts
constructor(
    private readonly store: ActivityStore,
    private readonly config: EmbedderConfig = DEFAULT_EMBEDDER_CONFIG
) {}

this.timer = setTimeout(async () => {
    this.timer = null;
    if (this.stopped) return;
    try {
        await this.runOnce();
    } catch (err) {
```

**修复**：通过 `ActivityRecorderService.isUserActive()` 暴露最近输入窗口判定，并在 server 初始化时注入给 Analyzer / Embedder。具体策略为：

- Analyzer：用户活跃时**直接跳过当前 tick**；
- Embedder：用户活跃时**延迟 30 秒后重试**，避免首轮模型加载在用户交互期发生。

```typescript
// 修复代码
// electron/server.ts
// Background ML workers defer while the user is actively interacting so
// their CPU/model work never makes the UI feel laggy mid-use.
const isUserActive = () => this.activityRecorderService?.isUserActive() ?? false;
if (!this.activityAnalyzer) {
    this.activityAnalyzer = new ActivityAnalyzer(this.activityStore, undefined, isUserActive);
}
if (!this.activityEmbedder) {
    this.activityEmbedder = new ActivityEmbedder(this.activityStore, undefined, isUserActive);
}
```

```typescript
// 修复代码
// electron/services/activityRecorderService.ts
/**
 * True if the user produced input (click/keypress/focus) within `withinMs`.
 * Background workers (embedder, analyzer) use this to yield while the user
 * is actively interacting, so their periodic CPU/model work never makes the
 * UI feel laggy mid-use. macOS only (driven by the input monitor); on other
 * platforms there's no input signal, so this returns false (never defers).
 */
isUserActive(withinMs = 6_000): boolean {
    if (!this.lastInputAt) return false;
    return Date.now() - this.lastInputAt < withinMs;
}
```

```typescript
// 修复代码
// electron/services/activityAnalyzer.ts
constructor(
    private readonly store: ActivityStore,
    private readonly config: AnalyzerConfig = DEFAULT_ANALYZER_CONFIG,
    /** Optional: returns true while the user is actively interacting, so the
     *  periodic pass is skipped to keep the UI smooth. */
    private readonly isUserActive?: () => boolean
) {}

start(): void {
    if (this.timer) return;
    // First pass after 2 minutes
    setTimeout(() => {
        if (this.isUserActive?.()) return;
        this.runOnce().catch(err => console.error('[ActivityAnalyzer] first pass error:', err));
    }, 120_000);
    this.timer = setInterval(() => {
        // Defer while the user is actively interacting — the next tick will pick it up.
        if (this.isUserActive?.()) return;
        this.runOnce().catch(err => console.error('[ActivityAnalyzer] periodic error:', err));
    }, this.config.checkIntervalMs);
}
```

```typescript
// 修复代码
// electron/services/activityEmbedder.ts
const BUSY_RETRY_MS = 30_000;

constructor(
    private readonly store: ActivityStore,
    private readonly config: EmbedderConfig = DEFAULT_EMBEDDER_CONFIG,
    /** Optional: returns true while the user is actively interacting, so we
     *  defer model load + inference to keep the UI smooth. */
    private readonly isUserActive?: () => boolean
) {}

this.timer = setTimeout(async () => {
    this.timer = null;
    if (this.stopped) return;
    // Defer while the user is actively interacting — embedding backfill
    // (esp. the first model load) must not compete with active use.
    if (this.isUserActive?.()) {
        this.scheduleNext(BUSY_RETRY_MS);
        return;
    }
    try {
        await this.runOnce();
    } catch (err) {
```

**根因深层分析**：

- 后台任务设计以“最终完成”为导向，而非“对交互零干扰”为导向。
- 缺少统一的“用户活跃信号”，导致各周期任务各自独立运行。
- 未建立后台作业调度优先级模型，无法根据当前交互态动态让行。

## 修复方案

### 1. 降低主进程热路径计算复杂度

将逐像素 BigInt 哈希替换为 `Math.imul` 的 32 位 FNV-1a，保留足够的去重能力，同时显著降低同步 CPU 负载。

### 2. 将视觉轮询改为“事件优先 + 空闲退避”

视觉轮询不再机械地固定抓屏，而是：

- 输入驱动捕获后短时间内跳过；
- macOS 上根据最近输入时间对 idle 场景做几何退避；
- 保留上限控制，避免彻底失去视频/动画检测能力。

### 3. 将 JPEG 编码移出主线程

新增 `worker_thread` 编码器，在 fallback 路径中异步执行 BGRA->RGBA 转换和 JPEG 编码。主线程仅负责调度、写文件和错误回退。

### 4. 后台 ML 任务在活跃交互期间让行

通过 `isUserActive()` 把“最近用户输入”作为统一调度信号，避免 Embedder / Analyzer 在用户活跃窗口与交互争抢资源。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `474b5f79` | perf(activity-recorder): cut main-process jank from capture pipeline |
| `e57ae06d` | perf(activity-recorder): off-thread JPEG encode (B) + idle-gate background ML (C) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **界面卡顿** | 高 | 启用活动记录时，主进程负载增加导致窗口交互、切换、输入出现卡顿 |
| **输入延迟** | 高 | 点击、按键、焦点变化期间，后台捕获与编码可能抢占主线程时间片 |
| **空闲资源浪费** | 中 | 在静态桌面和用户空闲期间，视觉轮询仍持续整屏抓取，造成不必要资源消耗 |
| **跨平台体验不一致** | 中 | Windows/Linux 及 macOS fallback 路径因同步 JPEG 编码更易出现卡顿 |
| **后台任务干扰前台体验** | 中 | Analyzer / Embedder 固定周期运行，在活跃使用期间增加额外负载 |

## 经验教训

### 1. 主进程中的“非功能性代码”同样必须有性能预算

哈希、去重、预处理这类逻辑容易被认为是“轻量辅助步骤”，但一旦落在高频捕获链路上，并运行于主进程，就会直接影响 UI 流畅度。  
任何逐像素、逐帧、固定周期任务都必须明确其 CPU 成本与执行线程归属。

**行动项**: 为 Electron 主进程热路径建立性能审查清单，重点检查逐像素处理、同步 I/O、同步原生 API、固定定时器任务。

### 2. 轮询只能作为兜底，不能成为默认高成本触发器

`desktopCapturer.getSources()` 的语义看似是“获取 source 列表”，实际代价接近整屏抓取。若没有事件抑制、空闲退避、最近活动判定，轮询会持续消耗系统资源并制造卡顿。

**行动项**: 为所有捕获/监控模块建立“事件驱动优先、轮询兜底、空闲退避”的统一设计规范。

### 3. 后台任务调度必须感知前台用户活跃状态

后台分析、向量化、摘要等任务不一定是主线程大头，但它们仍会在错误的时机造成体感性能下降。  
“是否正在被用户使用”应当成为后台作业系统的一级信号，而不是每个模块各自猜测。

**行动项**: 建立统一的 activity/busy signal，并接入所有周期型后台服务。

### 4. 回退路径也必须达到可接受性能标准

性能问题常常出现在“非主路径”上：功能上可用，但体验显著较差。JPEG 编码的同步 fallback 就属于典型案例。  
架构设计不能只优化最佳路径，也必须定义 fallback 的性能底线。

**行动项**: 对所有平台分支和 fallback 分支增加单独 profiling 与回归测试。

## 预防措施

### 短期
- [ ] 为 `ActivityRecorderService` 增加主进程热路径 profiling 日志，记录捕获、去重、编码各阶段耗时
- [ ] 为 `desktopCapturer` 视觉轮询增加命中率与跳过率监控，验证退避策略效果
- [ ] 在 Windows/Linux/macOS fallback 路径上进行实机 JPEG 编码正确性与耗时测试
- [ ] 为 Analyzer / Embedder 增加“因用户活跃而跳过/延期”的统计指标

### 长期
- [ ] 建立 Electron 主进程性能基线，要求所有高频同步任务具备明确的线程隔离方案
- [ ] 将图片处理、OCR 预处理、特征提取等 CPU 密集型链路逐步迁移为统一 worker/job 架构
- [ ] 建立跨平台性能回归测试，覆盖录制开启、用户连续输入、长时间空闲、fallback 路径等场景
- [ ] 在架构层引入统一后台任务调度器，基于用户活跃度、系统负载、优先级进行调度

## 相关文档

- `electron/services/activityRecorderService.ts` - 活动记录器主服务，包含捕获、去重、视觉轮询、JPEG 编码调用、用户活跃状态
- `electron/services/activityAnalyzer.ts` - 后台分析服务，增加活跃用户期间跳过策略
- `electron/services/activityEmbedder.ts` - 后台向量化服务，增加活跃用户期间延期策略
- `electron/server.ts` - 服务初始化与 `isUserActive` 注入
- `electron/workers/jpegEncoder.worker.ts` - JPEG 编码 worker 线程实现
- `electron/workers/jpegEncoderClient.ts` - JPEG worker 客户端与请求队列
- `electron.vite.config.ts` - worker 构建入口配置
- `package.json` - 依赖与构建相关变更
- `pnpm-lock.yaml` - 锁文件更新