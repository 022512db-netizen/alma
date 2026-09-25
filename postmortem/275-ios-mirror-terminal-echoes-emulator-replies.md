# Postmortem: iOS 镜像终端把模拟器自动应答当作键入转发给 Mac PTY

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-275 |
| **严重级别** | P1 - 高 (向用户真实 shell 输入缓冲区注入垃圾字符) |
| **影响范围** | iOS 1.32 / 1.33 中打开 Terminal tab 的所有用户 |
| **发生时间** | 2026-09-25 |
| **修复版本** | iOS 1.34 |

## 事故描述

手机端 Terminal tab 是 Mac 终端的镜像：Mac PTY 的输出经 `/ws/terminal/<id>` 喂给 SwiftTerm，
手机键盘敲的字节以 `{"type":"input"}` 原样送回 Mac PTY。

SwiftTerm 是一个完整的终端模拟器，收到 `XTVERSION`（`CSI > 0 q`）、设备属性查询（DA1/DA2）、
光标位置报告（DSR）、OSC 10/11 颜色查询等序列时，会**自己生成应答**，并通过
`TerminalViewDelegate.send(source:data:)` 交给宿主。镜像视图把这个回调和键盘输入一视同仁地
转发上行，于是 Mac 上的 xterm 已经答过一次的查询，手机又答了一次——第二份应答被 shell 当作键入，
在提示符上留下 `>|SwiftTerm 1.20.0+v1.20.0:` 这样的垃圾字符，每次 attach 追加一份。

测试时发现用户真实终端（thread `mugwlm4ua2o6c5a6fl9`）的提示符行已累积了三份这样的字符。

## 根因分析

### 核心问题：把"模拟器产生的字节"和"用户敲的字节"混在同一条上行通道

SwiftTerm 的 `send(source:data:)` 是"终端想对宿主 PTY 说的话"，它包含两类来源：

1. 键盘输入——`send(data:)`（AppleTerminalView）直接调用 delegate；
2. 模拟器对查询序列的自动应答——`Terminal` 内部经 `open func send(source:data:)`（iOSTerminalView）发出。

镜像场景下只有第一类应该上行：Mac 端的 xterm 才是那个 PTY 的"真"终端，查询应由它应答。
手机端仅仅是观众加一个额外键盘。

### 为什么 1.32 上线时没发现

attach 时若 shell 处于空闲提示符且没有程序发查询，什么都不会发生；只有当 zsh 主题/工具
（这里是 starship/p10k 类提示符或 grok 等 CLI）在 attach 后发出 `XTVERSION` 等查询时才会触发。
验收截图恰好都在"安静"的时机拍摄。

## 修复

`ios-native/Alma/Artifacts/TerminalView.swift` `MirrorTerminalView`:

```swift
/// Replies the emulator generates on its own (device attributes, XTVERSION,
/// cursor reports, colour queries) are the Mac's xterm's to give. Mirrored
/// here they would be typed into the shell as a second answer — the
/// "|SwiftTerm 1.20.0" garbage on the prompt. Only keystrokes go up.
override func send(source: Terminal, data: ArraySlice<UInt8>) {}
```

键盘路径 `send(data:)` 不经过这个 override，仍然正常上行。

验证：在同一终端连续 attach 三次（含深浅色切换），提示符行没有再新增任何字符。

## 经验教训

1. **镜像/只读附着一个别人的 PTY 时，宿主终端库的所有"自发"输出都必须截断**，只放行用户动作。
   任何能够回答查询的终端模拟器（SwiftTerm、xterm.js、libvterm）都有这条隐蔽的上行通道。
2. **验收"只读附着不会写入"要主动制造查询**：attach 后在 Mac 端跑 `printf '\e[>0q'`
   或启动一个会探测终端的程序，再检查 PTY 输入是否干净。安静提示符下的截图证明不了什么。
3. 手机端 attach 到用户真实终端属于写风险操作，测试前应先在隔离实例上确认上行通道是干净的。
