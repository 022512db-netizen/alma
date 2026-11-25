# Postmortem: 手机远程桌面画面老是卡住（静止不动，也不恢复）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-351 |
| **严重级别** | P1：远程桌面看起来"死了"，只能手动退出重进 |
| **影响范围** | iOS / Android 的 Screen 页（`/ws/screen`），两种载体都中：原生 RTC 视频（ScreenCaptureKit → VideoToolbox → pion），以及走中继时的 JPEG 静帧 |
| **报告** | yetone，2026-11-25："Alma 的远程桌面中的画面老是会卡住" |

## 现象

画面停在某一帧上：鼠标、窗口都不动，但没有任何提示，看上去和"电脑屏幕本来就没变化"一模一样。有时过几秒自己追上来，画面却一下跳过一大段；有时就一直停着，直到退出 Screen 页再进来。

## 先排除的几件事

- **11-04 的 daemon 连接被连坐（PM-326）**：两条改法都已落地，超时只拒绝自己那个请求，锁屏轮询也去重了。现在 Mac 端的画面由原生 app 的 Go 桥直接用 ScreenCaptureKit 抓，不再经过 computer-use daemon 的 `shot_display`，所以这条路径已经不在主链路上。
- **主进程卡顿（PM-345/346）**：`responsiveness.log` 里那 154 条 `main-event-loop-stall` 都是 11-07 以前 Electron 主进程的记录，原生 app 之后没有新增。Node 侧（screen-live.ts）现在只负责信令、输入和 JPEG 兜底。即便如此，这次还是加了一个 LoopLagMonitor，持续盯着主线程。
- **编码器重配**：native.log 里每次 RTC 会话都只有一行 `probe`，`0 refreshes`，没有反复重配。
- **手机端解码在主线程**：iOS 和 Android 的 RTC 都由 WebRTC 自己的线程解码渲染。JPEG 是在后台解码完，只把最新一帧交给主线程，`pendingFrame` 只留一份。

## 根因

一共两处，加上一处"看不见"。

### 1. 中继上的 JPEG 静帧会堆积，画面落后几十秒

`screen-live.ts` 原来的流控只看 Node 自己 socket 的 `bufferedAmount`，低于 1.5 MB 就继续送。可是走中继时，那块缓冲根本涨不起来：中继会立刻把数据读走，积压其实在更下游，在流的 credit window、端到端队列和中继本身里。

实测（mobile-relay.log，2026-11-25 06:52）：一分钟内 `/ws/screen frame` 共 30.1 MB、186 帧，平均每帧 160 KB；同一条中继上还挤着 `GET /api/threads` 7.0 MB、228 次。中继能给 Screen 的带宽大约是 100–250 KB/s，于是帧一张张排进下游队列，手机看到的总是好几秒、甚至几十秒以前的画面。新画面要等前面那些谁也不会看的旧画面送完才轮得到，这在手机上就表现为"卡住"，然后"跳一大段"。

### 2. ScreenCaptureKit 的流停了，没有任何东西去重启它

SCK 在屏幕静止时本来就不发帧，所以"没有新帧"不能当成故障。代价是：抓屏流真的停了（显示器睡眠后唤醒、切换显示器、SCK 自己出错），RTC 连接依然 connected，Go 桥照样每 2 秒报一次 stats，只是帧数不再增长，看起来和"屏幕没变化"毫无区别。Mac 端没有任何东西会去重启抓屏，手机端也分不出"静止"和"冻结"。

### 3. 冻结是看不见的

手机上没有任何东西会说"这张画面已经旧了"，也没有任何东西会在冻结持续时重建链路。

## 修复（结构性）

1. **单一生产者，永远只送最新帧**（`electron/screen-frame-flow.ts`）
   - 手机用 `/ws/screen?ack=1` 连上，每画出一张就回 `{type:'frame_ack', frame: seq}`（不用 `seq` 字段：旧版电脑会把任何 seq 当成手机输入的编号，把之后的指针移动当旧消息丢掉）。
   - 在途最多 2 帧、600 KB。链路满了就跳过这次抓屏，不排队，所以下一张送出去的一定是最新的。
   - 超过 3 s 没回执，就当作丢了，丢一个回执不会把画面卡死。
   - 链路慢时自动降一档清晰度（1280 → 480 共 5 档），快了再升回来。
   - 不回执的旧版 app：socket 自己的缓冲上限从 1.5 MB 降到 256 KB。
2. **Mac 端抓屏看门狗**（`desktop-native/internal/app/sl_rtcwatch.go`）
   - RTC 在推流、但抓屏超过 N 秒没出新样本时，先用 Refresh 主动要一帧，因为静止的屏幕要一帧就会来。
   - 要了还是没有，就停掉并重启抓屏流，记录 `CaptureRestarts`。
   - stats 新增 `frames`、`captureAgeMs`、`captureRestarts`。
3. **Node 端 RTC 看门狗**（`screen-live.ts`）：RTC connected 但桥的 stats 停了超过 8 s，就记一行 `[screen-live] watchdog: …`，然后执行 `stopRtc('failed', {retry:true})`。JPEG 立刻接手，手机随即重开一路视频。
4. **心跳，以及手机端的冻结判定**（`ScreenFreezeWatch.swift` / `.kt`）
   - Node 每秒发一次 `{type:'pulse', mode, seq, frames}`。手机据此区分"静止"和"冻结"：
     - JPEG：Mac 说已经送出的帧，2 s 后还没画出来；
     - 视频：两次 pulse 之间 Mac 的帧数涨了，可手机这边一帧都没收到；
     - 心跳：3.5 s 没有 pulse。
   - 判定为冻结时，画面上方出现"画面卡住了"的小胶囊。冻结持续 6 s 就重建：视频丢了就重开 RTC，否则换一条新 socket（重建期间保留最后一张画面）。
   - 手机每 5 s 回一次 `viewer_stats`：fps、冻结次数、最长冻结。
5. **一个诊断端点**：`GET /api/screen-live/diag` 一次给出：
   - 每个会话：模式、flow 快照（在途、丢失、跳过、档位、送达延迟、gap 分布、最长 gap）、RTC 最新 stats、手机的 viewer_stats；
   - helper 的 ping；
   - 主线程卡顿；
   - RSS；
   - 最近 40 条事件。

   另外每 30 s 打一行 `[screen-live] summary`。

## 前后对比

**JPEG 走慢中继**：模拟带宽约 100 KB/s，每 15 s 有 4 s 掉到 30 KB/s，模拟 `/api/threads` 风暴；见 `screen-frame-flow.test.ts`，结果每次一致。

| | 旧规则（bufferedAmount ≤ 1.5 MB） | ack 流控 |
|---|---|---|
| 手机实际帧率 | 0.57 fps | 1.38 fps |
| 画面落后（p50 / p95 / 最大） | 32.8 s / 35.6 s / 36.3 s | 0.78 s / 1.6 s / 2.3 s |
| 落后超过 1 s 的时间占比 | 100% | 23.8% |
| 最长一次画面不动 | 4.2 s | 1.57 s |
| gap 分布 | 1–2 s × 58，2–5 s × 10 | < 1 s × 137，1–2 s × 28 |

**抓屏流停了**：之前永远不会恢复，只能退出重进；现在由看门狗先 Refresh、再重启（`sl_rtcwatch_test.go`，`-race -count=3`）。即使 Mac 端没救回来，手机也会在 6 s 时自己重开一路视频。

## 教训

- 流控必须按"对方真的收到了"来算（回执），不能按"我这边的缓冲还没满"来算。中间只要隔着一层会主动读的代理，本地缓冲就会撒谎。`/ws/chrome` 早就是 ack 流控，`/ws/screen` 应该同时改。
- "没有新帧"在 ScreenCaptureKit 下不是故障信号，要先主动要一帧再下结论。
- 一个可能冻结的画面，必须能自己说出来"我旧了"，并且自己恢复。不能指望用户分辨"屏幕没动"和"画面死了"。

## 未解决

- 中继上每分钟 228 次 `GET /api/threads`（7 MB）跟 Screen 抢带宽，来源还没查清。ack 流控已经能扛住它，但它本身另开一个问题查。
