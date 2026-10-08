# Postmortem: 附件上传与预览修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-286 |
| **严重级别** | P1 - 高 (核心功能不可用 / 严重影响用户体验) |
| **影响范围** | 桌面端使用 Composer 拖放附件（尤其 >10MB PDF）的用户；iOS 端通过 Relay 向 Mac 发送照片的用户 |
| **发生时间** | 2026-10-08 03:10 ~ 2026-10-08 09:04 (+08:00) |
| **持续时间** | 约 5 小时 54 分钟（首个修复提交至最后一个修复提交） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由两个独立的附件上传/预览缺陷组成，均发生在附件处理链路的不同阶段。

**桌面端（Composer）**：

- 超过 10MB 的 PDF 文件即使带有原生路径、只需发送路径本身，也会被 10MB 上限直接拒绝。用户无法将大型 PDF 拖入 Composer。
- 已拖入的 PDF 附件 Chip 在消息发送前没有点击或键盘交互，无法在侧边栏预览。用户必须先把消息发送出去，才能查看 PDF 内容。

**iOS 端（Relay 发送照片）**：

- 照片以 Data URL 内联在 `generate_response` 帧中发送。`URLSession` 在帧进入发送缓冲后即报告“已发送”，但实际大体积数据仍在低速上行链路中缓慢传输。
- 固定 15 秒的 ack 检查在照片仍在上传时触发，找不到对应的 Mac 确认记录，于是反复重发照片，直到重发上限耗尽，最终提示 `Your message didn't reach your Mac`。文字消息正常，但照片消息全部失败。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-08 03:10 | fix(ios): upload photos over HTTP before sending, so they reach the Mac (Discord: Margma) | `f8d404b9` |
| 2026-10-08 09:04 | fix(composer): attach path-backed files of any size, and open a dropped PDF chip in the preview (Discord DM: Been) | `e54d3972` |

## 根因分析

### 问题 1：附件大小限制未区分路径直传文件与需要上传的文件

**文件**: `src/components/ai-elements/prompt-input.tsx`、`src/components/ai-elements/attachment-size.ts`

**问题**：`processFile` 和 `PromptInputFileUpload` 在做任何路径判断之前，只使用 `file.size` 与统一上限比较。对于带有原生路径的非图片文件，Composer 只会发送文件路径本身，并不会实际携带文件内容，因此文件大小不应触发上传/携带上限。但旧逻辑对所有文件“一刀切”，导致带路径的 30MB PDF 被错误拒绝。

```typescript
// 问题代码 - prompt-input.tsx（两个入口均存在）
const maxSizeInBytes = maxSizeInMB * 1024 * 1024;
if (file.size > maxSizeInBytes) {
    alert(`File size exceeds ${maxSizeInMB}MB limit`);
    return;
}
...
const filePath = getLocalFilePath(file);
```

**修复**：新增 `exceedsAttachmentLimit` 工具函数，将“路径直传文件”与“需要 Composer 携带内容的文件”区分开。图片即使有路径也会被压缩并上传，因此仍然受上限约束；无路径文件也继续受上限约束。只有带路径的非图片文件才跳过大小检查。

```typescript
// 修复代码 - attachment-size.ts
/**
 * Whether a picked/dropped file is too large to attach.
 *
 * The size cap guards content the composer has to carry itself: images are
 * compressed and uploaded, path-less files are inlined or uploaded. A non-image
 * file with a native path is sent as just that path, so its size costs nothing
 * here and a 30MB PDF must not be rejected (Discord DM: Been).
 */
export function exceedsAttachmentLimit(
    file: Pick<File, 'size' | 'type'>,
    filePath: string | undefined,
    maxSizeInMB: number
): boolean {
    if (filePath && !file.type.startsWith('image/')) return false;
    return file.size > maxSizeInMB * 1024 * 1024;
}
```

调用侧修复：

```typescript
// 修复代码 - prompt-input.tsx
const filePath = getLocalFilePath(file);
if (exceedsAttachmentLimit(file, filePath, maxSizeInMB)) {
    alert(`File size exceeds ${maxSizeInMB}MB limit`);
    return;
}
```

该修复同时补充了单元测试 `src/components/ai-elements/attachment-size.test.ts`，覆盖以下场景：

- 带路径的大 PDF 被放行；
- 无路径的大 PDF 仍被拦截；
- 带路径的大图片仍被拦截；
- 小于上限的文件正常接受。

---

### 问题 2：拖入 PDF 的附件 Chip 无交互，无法在发送前预览

**文件**: `src/components/ai-elements/prompt-input.tsx`

**问题**：`AttachmentItem` 组件对附件 Chip 使用了普通 `div`，没有 `role="button"`、`tabIndex` 或点击/键盘事件。用户拖入 PDF 后，Chip 在发送前完全不可点击，无法打开侧边栏预览。此外，移除按钮的点击事件没有阻止冒泡，如果后续为 Chip 添加点击行为，点击移除按钮会同时触发预览，造成交互冲突。

```tsx
// 问题代码 - AttachmentItem
<div className="group/attachment relative flex items-center gap-2 rounded-xl bg-muted/60 border border-border/50 pl-2 pr-8 py-1.5 max-w-[200px]">
  ...
  <button
    type="button"
    onClick={() => onRemove(index)}
    className="absolute right-1.5 top-1/2 -translate-y-1/2 p-1 rounded-full hover:bg-muted-foreground/20 text-muted-foreground hover:text-foreground transition-colors"
  >
    <XIcon className="size-4" />
  </button>
</div>
```

**修复**：当附件是带路径的文档时，为 Chip 添加按钮语义、点击和键盘支持（Enter / Space），点击后在侧边栏预览中打开文件；如果当前工作区没有侧边栏或文件已移动，则回退到系统查看器。移除按钮显式调用 `stopPropagation`，避免打开文件。

```tsx
// 修复代码 - AttachmentItem
const previewPath = !isImage && attachment.filePath ? attachment.filePath : null;
const openPreview = () => {
    if (!previewPath) return;
    void openFileReferenceLive(previewPath).then(outcome => {
        if (outcome === 'opened') return;
        // No workspace sidebar here (or the file moved) — let the system viewer try.
        window.systemFile?.openInPreview?.(previewPath).catch(() => {
            // Nothing more to try; the chip simply stays put.
        });
    });
};

<div
    {...(previewPath
        ? {
              role: 'button',
              tabIndex: 0,
              title: i18n.t('chat.endResource.reviewInSidebar'),
              onClick: openPreview,
              onKeyDown: (e: React.KeyboardEvent) => {
                  if (e.target !== e.currentTarget || (e.key !== 'Enter' && e.key !== ' ')) return;
                  e.preventDefault();
                  openPreview();
              },
          }
        : {})}
    className={cn(
        'group/attachment relative flex items-center gap-2 rounded-xl bg-muted/60 border border-border/50 pl-2 pr-8 py-1.5 max-w-[200px]',
        previewPath && 'cursor-pointer transition-colors hover:bg-muted'
    )}
>
  ...
  <button
    type="button"
    onClick={e => {
        e.stopPropagation();
        onRemove(index);
    }}
    className="absolute right-1.5 top-1/2 -translate-y-1/2 p-1 rounded-full hover:bg-muted-foreground/20 text-muted-foreground hover:text-foreground transition-colors"
  >
    <XIcon className="size-4" />
  </button>
</div>
```

---

### 问题 3：iOS 照片以 Data URL 内联发送，导致“已发送”假阳性与重发风暴

**文件**: `ios-native/Alma/Chat/ThreadModel.swift`

**问题**：照片作为 `data:image/...` Data URL 直接内联进 `generate_response` 帧发送。帧被 `URLSession` 缓冲后即上报“已发送”，但照片数据可能仍在低速上行链路中传输。此时 15 秒 ack 检查开始运行，由于 Mac 尚未收到并确认消息，系统找不到对应的确认记录，于是触发重发。重发会再次发送完整照片，直到重发上限耗尽，最终提示 `Your message didn't reach your Mac`。文字消息因帧体很小，不受影响。

```swift
// 问题代码 - ThreadModel.swift
do {
    try await socket.generate(.init(
        threadId: threadId,
        model: model,
        text: text,
        files: files,  // 包含内联 data:image/... 的大照片
        optimisticId: optimisticId,
        replaceMessageId: replacing,
        reasoningEffort: effort,
        steer: steer
    ))
    ...
    if let optimisticId {
        unacked[optimisticId] = PendingSend(
            optimisticId: optimisticId,
            text: text,
            files: files,  // 重发时仍会带上完整照片
            attempt: attempt
        )
        watchAck(optimisticId)
    }
}
```

**修复**：在发送 `generate_response` 前，先将所有照片上传到 HTTP 端点 `/api/attachments/image`，消息帧中只携带上传后的 Gallery URL。Mac 的上传回复成为实际接收凭证；即使需要重发，也复用已上传 URL，不再重新传输大照片。如果 Mac 没有该上传端点（返回 404），则回退到旧的内联照片路径，保持向后兼容。

```swift
// 修复代码 - ThreadModel.swift
let sent: [(mediaType: String, dataURL: String, filename: String)]
do {
    sent = try await uploadInlineImages(files)
} catch {
    Log.chat.error("send: image upload failed after \(Date().timeIntervalSince(t0).secs): \(error.localizedDescription)")
    fail("Couldn't send the photo to your Mac: \(error.localizedDescription)")
    return
}
...
try await socket.generate(.init(
    threadId: threadId,
    model: model,
    text: text,
    files: sent,  // 只包含上传后的 URL
    optimisticId: optimisticId,
    replaceMessageId: replacing,
    reasoningEffort: effort,
    steer: steer
))
...
if let optimisticId {
    unacked[optimisticId] = PendingSend(
        optimisticId: optimisticId,
        text: text,
        files: sent,  // 重发复用上传 URL
        attempt: attempt
    )
    watchAck(optimisticId)
}
```

新增上传函数：

```swift
private func uploadInlineImages(
    _ files: [(mediaType: String, dataURL: String, filename: String)]
) async throws -> [(mediaType: String, dataURL: String, filename: String)] {
    guard files.contains(where: { $0.dataURL.hasPrefix("data:image/") }) else { return files }
    guard let api = app.api else { throw RelayError.notConnected }
    var out = files
    for (i, f) in files.enumerated() where f.dataURL.hasPrefix("data:image/") {
        let data = try await api.imageData(url: f.dataURL)
        let t0 = Date()
        do {
            let uploaded = try await api.uploadImage(data, mediaType: f.mediaType)
            out[i].dataURL = uploaded.url
            Log.chat.info("send: uploaded \(f.filename) \(data.count)B in \(Date().timeIntervalSince(t0).secs)")
        } catch let e as APIError where e.status == 404 {
            Log.chat.error("send: Mac has no upload endpoint; sending \(f.filename) inline")
        }
    }
    return out
}
```

---

### 问题 4：Relay 头部超时固定，未考虑负载体积与慢速上行链路

**文件**: `ios-native/Alma/Relay/RelayTunnel.swift`

**问题**：Relay 请求的头部超时固定为 45 秒，而超时时钟在请求入队时即开始计时。对于大体积帧（如内联照片），低速上行链路可能需要更长时间才能将请求体排空。45 秒后超时器触发，即使数据仍在正常上传，也会被判定为超时，进一步加剧发送失败。

```swift
// 问题代码 - RelayTunnel.swift
static let headTimeout: Duration = .seconds(45)
...
try? await Task.sleep(for: Self.headTimeout)
```

**修复**：将头部超时改为基于请求体大小的动态值，在固定 45 秒基础上，按低速上行链路的近似吞吐率增加额外时间。这样大体积上传在慢速网络下不会被过早截断。

```swift
// 修复代码 - RelayTunnel.swift
static func headTimeout(bodyBytes: Int) -> Duration {
    headTimeout + .seconds(bodyBytes / slowUplinkBytesPerSecond)
}
static let slowUplinkBytesPerSecond = 16 * 1024
...
try? await Task.sleep(for: Self.headTimeout(bodyBytes: encoded.count))
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f8d404b9` | fix(ios): upload photos over HTTP before sending, so they reach the Mac — 先上传照片再发送 URL，避免内联大帧；Relay 超时按负载大小动态调整；iOS 版本升级至 1.61 |
| `e54d3972` | fix(composer): attach path-backed files of any size, and open a dropped PDF chip in the preview — 带路径非图片附件跳过大小限制；拖入 PDF Chip 支持点击/键盘预览 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 严重 | iOS 用户通过 Relay 向 Mac 发送照片时，所有照片消息均失败，仅文字消息正常 |
| **功能受限** | 高 | 桌面端 Composer 拒绝所有超过 10MB 的带路径 PDF，用户无法发送合法的大型文档附件 |
| **预览缺失** | 中 | 拖入的 PDF Chip 在发送前无法点击预览，用户必须先发送消息才能查看内容 |
| **资源浪费** | 中 | 大照片在慢速上行链路上被反复重发，占用带宽并可能影响 Relay 隧道稳定性 |
| **兼容性风险** | 低 | Mac 若未实现上传端点，自动回退到内联照片，旧行为仍保留 |

## 经验教训

### 1. 附件大小限制应考虑数据发送方式，而不是只看文件大小

文件大小是否构成问题，取决于实际需要发送的内容。对于带路径的非图片文件，发送的只是路径字符串，文件大小不会增加传输负担；而对于图片或无路径文件，文件内容会被压缩、内联或上传，大小上限才有意义。将“是否超过限制”抽象为独立函数后，可以集中表达这一规则并添加测试。

**行动项**: 审查所有附件、文件上传和导入路径，确认大小限制是否与实际发送成本匹配；为每种附件类型建立明确的发送成本模型。

### 2. 交互组件应具备语义、键盘可达性，并正确处理事件冒泡

普通 `div` 上添加点击行为但不提供按钮语义和键盘支持，会破坏可访问性。同时，可点击容器内嵌套的删除按钮如果不停止事件冒泡，可能触发父级交互。为 Chip 类组件补充 `role="button"`、`tabIndex`、键盘事件，并确保子级按钮停止冒泡。

**行动项**: 建立附件 Chip、卡片等可点击容器的 UI 规范，包含语义、键盘操作和事件隔离要求；在 Code Review 中重点检查可点击容器内的嵌套交互元素。

### 3. 异步传输中的“已发送”不等于“已送达”

`URLSession` 的“sent”只表示数据进入缓冲，不代表对端已经收到。对于包含大负载或需要可靠确认的通信，应该先通过独立的上传或请求获得明确回执，再发送轻量引用。否则对慢速上行链路，固定超时和重试策略会错误地将正常传输判定为失败。

**行动项**: 审查所有基于 Relay 的消息发送路径，确保大体积负载不直接内联在需要快速 ack 的帧中；对超时参数进行负载大小相关性评估，增加慢速链路模拟测试。

## 预防措施

### 短期

- [ ] 为 `exceedsAttachmentLimit` 增加更多边界测试：大图片带路径、无路径大文件、零字节文件、mime 类型缺失等
- [ ] 验证所有附件 Chip（不仅是 PDF）支持键盘操作与点击，移除按钮均阻止事件冒泡
- [ ] 在 iOS 侧验证旧版 Mac（无 `/api/attachments/image` 端点）下 404 回退内联照片的行为
- [ ] 增加慢速中继（如 30KB/s 本地模拟）的集成测试，验证照片上传、ack 和去重逻辑

### 长期

- [ ] 统一桌面端与移动端的附件发送路径：先上传，再引用 URL，避免大体积 Data URL 内联
- [ ] 在所有 Relay 请求中采用按负载大小动态计算超时，并记录每次超时时的实际字节发送状态
- [ ] 建立端到端测试覆盖拖放附件、大小限制、预览交互、中继发送与重试
- [ ] 为附件 Chip 等可点击容器添加可访问性自动化检查（键盘导航、语义正确性）

## 相关文档

- `src/components/ai-elements/attachment-size.ts` - 新增附件大小判断逻辑，区分路径直传与需要上传的文件
- `src/components/ai-elements/attachment-size.test.ts` - 附件大小限制单元测试
- `src/components/ai-elements/prompt-input.tsx` - Composer 文件处理、附件 Chip 预览与可访问性修复
- `ios-native/Alma/Chat/ThreadModel.swift` - iOS 发送流程：先上传照片再发送 URL，避免内联大帧
- `ios-native/Alma/Relay/RelayTunnel.swift` - Relay 头部超时动态化，按负载大小延长超时
- `ios-native/project.yml` - iOS 版本号从 1.60 升级至 1.61