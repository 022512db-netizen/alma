# Postmortem: Android 每次打开一个正在工作的 agent 对话，都要在主线程重新解码 Alma 工作动画的整张图

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-392（接 PM-391） |
| **严重级别** | P3：agent 工作时，对话页底部的状态栏会显示 Alma 打字的小动画（`AlmaBusy`）。它的 32 帧画在一张 768×384 的 PNG（376 KB）上。每打开一次这样的对话，主线程都要把这张图重新解码一遍。模拟器上每次约 5.5 ms，正好落在页面滑入的第一帧里 |
| **影响范围** | Android：打开正在工作的 agent 对话；Agent 小游戏页的 Alma 动画也一样 |
| **来源** | 用户反馈："聊天页切换也还是有点卡，一起看看"，2026-12-22。本轮补测上次没测到的 agent 对话打开与返回 |

## 根因

`AlmaBusy` 用 `ImageBitmap.imageResource(R.drawable.alma_busy)` 取图。这个函数只在当前组合里用 `remember` 缓存，组合一离开，缓存也就没了。对话页每次推入都是新的组合，所以每次都会重新走 `Resources.getDrawable` → PNG 解码（`inflate_fast`、`png_read_filter_row_paeth4_neon`）。

iOS 用的是资源目录里的 `Image("AlmaBusy")`，系统会缓存，没有这个问题。

## 发现过程

上一轮的 herdr 调试页面没有导航栈，点行打不开对话，所以没测成。这次在测试工具里给它套上 `NavStack`（`ALMA_DEV_HERDR_NAV=1`，只改测试工具，不提交），在 mac1 的模拟器（API 35，带 `.dm` 安装，`speed-profile`）上用 simpleperf 记录 5 次打开和返回 agent 对话。

主线程上 `AlmaBusy` 有 12 个样本，其中 11 个在 `Resources.getDrawable` 的 PNG 解码里。其余开销分散在对话页首屏几行的测量和组合里，没有集中的热点。

## 修复

新增 `AlmaBusySheet`：整张图在进程里只解码一次，之后各处的 `AlmaBusy` 共用同一个 `ImageBitmap`。常驻内存约 1.2 MB（768×384×4）。

## 验证

同一套采样，修复前后各一次（mac1 负载不同）：

| | 修复前 | 修复后 |
|------|------|------|
| `AlmaBusy` 样本 | 12 | 0 |
| `Resources.getDrawable` 样本 | 12 | 0 |
| 主线程总样本 | 1327 | 1138 |

release 构建（`assembleRelease`）通过。

## 教训

- `imageResource` / `painterResource` 读位图时只按组合缓存。页面每次推入都会重新解码，一张大图就够在第一帧里占掉几毫秒。大位图要放进进程级缓存，或者用系统会缓存的方式加载。
