# PM-326 手机远程屏幕：一次请求超时就杀掉整条守护进程连接

**严重级别**：P1 高
**报告时间**：2026-11-04
**用户报告**：Twitter [@fengweilinx](https://x.com/fengweilinx/status/2117910051491098850)，安卓 1.9.2 + 桌面端 0.4.428

## 现象

手机上看 Mac 的 Desktop（`/ws/screen`）时经常出现：

```
No Picture yet
Screen capture failed: computer-use daemon disconnected.
```

"经常"出现，不是偶发。断开后不手动点 Try Again 基本回不来。

## 根因

`daemon disconnected` 这个说法骗了人：守护进程从未退出，是主进程自己把和它共用的那条 unix socket 关掉了。

链路有三段，任何一段单独看都不像 bug：

1. **守护进程每条连接串行处理请求**（`computer-use/src/Daemon.swift` 的 `serve()`，读一行、处理一行）。
2. **主进程所有 computer-use 调用共用同一条连接**：手机截图 pump（每 125ms 一次 `shot_display`）、锁屏轮询（每 1.5s 一次 `session_state`）、窗口列表、Activity Recorder、Appshots。截图 pump 自己就把这条连接的队列常年维持在"有东西在排队"的状态。
3. **任何一个请求超时都会 `socket.destroy()`**（`electron/tools/computerUseManager.ts` 的 `send()`，来自 56699b3e 那次"超时后丢弃连接"的改动）。`session_state` 的超时只有 3s。

于是只要排在前面的某个调用卡住——实测 `get_app_state` 打 Activity Monitor **20 秒以上永不返回**——`session_state` 就会在 3s 时超时，把整条 socket 销毁，正在跑的 `shot_display` 立刻收到 `helper_disconnected`，手机上就是「Screen capture failed: computer-use daemon disconnected」。

因为守护进程只关心"连接"，不关心"哪个请求"，一条连接被毁，上面排队的所有请求全废。

## 实测证据（2026-11-04，本机 M 系列）

| 场景                                | 结果                                               |
| ----------------------------------- | -------------------------------------------------- |
| 单独 `session_state`                | 0.4 ms                                             |
| 紧跟在一个 `shot_display` 之后      | 99 ms（等于前一个的耗时）                          |
| 20 张 `shot_display` 排队之后       | 899 ms                                             |
| `get_app_state` 打 Activity Monitor | **20s+ 永不返回**，其后的 `session_state` 一起卡死 |
| 另一条新连接同时截图                | 50 ms 正常（守护进程并发处理**不同**连接）         |

0.4.429 与 0.4.428 的 `screen-live.ts` / `computerUseManager.ts` 完全没改，升级不解决。

## 修复

- **`electron/tools/computerUseConnection.ts`（新）**：把连接从 manager 里拆出来。
    - 请求级超时只取消**那一个请求**，连接继续服务其他人；迟到的回答按 id 丢弃。
    - 队列里记着"已发出未回答"的顺序，**只有队首那个请求自己超时**（说明守护进程真的卡死在它里面）才重建连接，排在其后的请求拿到可重试的 `connection_reset`，而不是笼统的 `helper_disconnected`。
    - 每个请求可带 `AbortSignal`：手机断开页面时，属于它的截图立刻停，不占队列。
- **`electron/tools/computerUseManager.ts`**：改用上面这个连接；`helper_disconnected` 只留给守护进程真的消失。
- **`electron/screen-live.ts`**：可重试的截图失败先静默重试一次再告诉手机；锁屏轮询同一时刻只发一个；socket 关闭时 abort 本次会话的请求。
- **安卓 `ScreenCaptureError.kt`（新）**：桌面端发来的 `code` 映射成人话，`timeout` 不再直白甩给用户，而是自动重连一次；收到 `frame` 清掉旧错误。
- 单测 `electron/tools/computerUseConnection.test.ts` 覆盖以上四条不变量（含"队首卡死才重建"和"迟到回答被丢弃"）。

## 教训

- **共享连接 + 串行协议 + 请求级超时 = 一个人打嗝全场窒息。** 超时应该是请求的属性，不是连接的死刑。
- 错误码要能表达"这是可重试的"，否则上游只能把所有失败都当断线处理。
- 内部措辞（`daemon disconnected`）永远不该出现在 UI 上：用户看到的是"没有画面"，不是"某个进程的 socket 状态"。
