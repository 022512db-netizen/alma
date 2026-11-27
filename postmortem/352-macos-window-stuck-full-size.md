# Postmortem: macOS 上主窗口全屏过一次以后一直铺满屏幕，缩不回来

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-352 |
| **严重级别** | P1：窗口没法正常用，顶部按钮被菜单栏压住、点不到 |
| **影响范围** | 原生桌面版 macOS（Mygo），尤其是从 Electron 版升级过来、或退出时窗口是全屏/铺满的用户；多显示器用户 |
| **报告** | X 用户 stlomib，2026-11-27 |

## 现象

1. 窗口全屏过一次以后，不在全屏模式下也一直铺满整个屏幕，拖边缘改不了大小，顶部的按钮跑到系统菜单栏底下。
2. 双显示器时，Alma 有时根本不出现。
3. 页面里的按钮有时点了没反应。

## 根因

### 1. 全屏/铺满的窗口框被当成"正常大小"存下，之后每次启动都复原成铺满

- Electron 版的 `saveWindowState` 不论窗口状态，一律存 `getBounds()`。全屏时存下的就是整块屏幕（例如 `0,0,1512,982`），最大化时就是整个工作区。`z1MigrateWindowState` 把这份数据原样迁移成 mygo 的 normal bounds。
- mygo 的 `restoreWindowState` 只检查保存的框和某块屏幕重叠够不够 100×50，从不收进工作区，原样还给窗口。
- 在 mac2 上用真实 AppKit 复现（origin/main 的 mygo，状态为整块屏幕 `0,0,1920,1080`）：窗口一显示，AppKit 就把它压到 visibleFrame，并判定为 zoomed。于是 `IsMaximized()` 为 true，`captureState` 不再记录 normal bounds，坏的框又被存回去。用户点"缩小"，AppKit 找不到之前的正常大小，只缩 20pt（变成 `1900×940`），下次启动照样几乎铺满。菜单栏和 Dock 设为自动隐藏时，visibleFrame 就是整块屏幕：窗口四边贴着屏幕边缘，拖不到；菜单栏一滑出来就盖住顶部按钮。后面这段是按 visibleFrame 的定义推出来的，测试机上没改这项系统设置去实测。
- 原生版自己也可能存出这种框：`captureState` 只信窗口自报的状态。退出全屏的过程中，如果全屏 style 先没了、窗口框还没缩回去，或者系统平铺"填满"了屏幕但 AppKit 不算 zoom，看到的就是"非最大化、非全屏、但整屏大"的框，会被当成 normal bounds 存下。这两种时序在锁屏的测试机上测不了，没有实测。

### 2. 多显示器：保存的位置没有收回到现存的屏幕上

只要和某块屏幕重叠 100×50 就算"在屏幕上"。显示器拔掉或重新排列以后，窗口可能只剩一个角露在外面，标题栏不在任何屏幕上，看起来就是"没出现"。

### 3. 按钮点不到

能确认的只有一条：顶部按钮被菜单栏盖住（第 1 条的后果）。其他"按钮没反应"没能复现。指针坐标走的是 `convertPoint:fromView:`，单位是点，和 backing scale 无关，切换显示器时 `viewDidChangeBackingProperties` 也处理了，没找到别的坐标错位。

## 修复

- `third_party/mygo/window_state.go`
  - `placeRestored`：复原的框收进它重叠最多的那块屏幕的工作区；一块都不重叠时，居中到主屏。框和工作区一样大（全屏或最大化的框被当成了正常大小）时，改用窗口的默认大小，不超过工作区的 90%，居中。
  - `nextWindowState`：和所在屏幕工作区一样大的框不再记成 normal bounds，只记 `Maximized`，normal bounds 保留之前的值。下次启动 zoom 铺满，点"缩小"能回到正常大小。
- `third_party/mygo/internal/darwin`：窗口还没显示时，`SetFullScreen(true)`（包括 `FullScreen` 选项，也就是启动时复原全屏）先记成 pending，等窗口真正显示（`showAboveParent`）以后再 `toggleFullScreen:`，不再对一个还没上屏的窗口要全屏 Space。

## 测试

- `window_state_test.go`：全屏框、zoom 框都不会变成 normal bounds；复原的框收进 visibleFrame（菜单栏下、Dock 上、左右不出屏）；拔掉的显示器上的框回到主屏，跨屏的框整个回到占比大的那块屏幕。
- `internal/darwin/fs_real_test.go`（`-tags sqreal`，真实 AppKit）：隐藏窗口的全屏会等到显示后才执行；离开全屏后窗口仍然可调大小，回到原来的框，并在 visibleFrame 内。mac1 和 mac2 的屏幕都锁着，AppKit 不会真进全屏 Space，这一条在两台机器上都是 skip。
- mac2 上用一个临时的 mygo 程序复现：状态是整块屏幕时，修复前窗口铺满、`maximized=true`，缩小也只缩 20pt；修复后是 1200×800，居中，`maximized=false`。

## 教训

- 存窗口状态时，只有"正常状态下的、正常大小的"框才算 normal bounds。凡是和屏幕一样大的，不管窗口自己怎么报状态，都当成最大化或全屏。
- 从文件里读回来的几何数据一律不可信：必须收进一块现存屏幕的工作区，旧版本和 Electron 版存的数据也一样。
