# Postmortem: 有序/无序列表标号与文本被拆到两行 + 标题渲染扁平

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-144 |
| **严重级别** | P2 - 高优先级（核心阅读体验退化，长期存在且用户主动报告，横向对比 Codex 明显落后） |
| **影响范围** | 所有 AI（assistant）消息中包含 **松散列表（loose list）** 的场景：列表项被拆成「`1.` 独占一行 + 正文另起一行」；同一根因还导致 assistant 的 **标题（h1–h6）渲染扁平**、**引用块（blockquote）丢失左边框/内边距**、**加粗（strong）字重从 600 变 700** |
| **发生时间** | 约 2026-05（PM-129 引入 React 层词级淡入后）持续约 2 个月，2026-07-09 修复 |
| **修复文件** | `src/components/ai-elements/fadeText.tsx` |

## 事故描述

用户报告：alma 聊天里 Markdown 有序列表的标号和正文「一直是分开的」，`1.` / `2.` 单独占一行，正文在下一行，且已持续两个月；而同类内容在 Codex 中渲染正常。

实测（CDP 注入 + 计算样式）确认，这是 assistant 侧 Streamdown 渲染路径的问题，且不止列表：assistant 的标题也被渲染成正文大小（h3 = 15px，`data-streamdown=null`，无 `text-xl` 类），引用块丢失样式。用户只察觉到列表（因为它最刺眼），但根因是同一个。

## 根因分析

### 核心问题：词级淡入的 `components` 覆盖，替换掉了 Streamdown 自带的、带样式的组件

alma 的流式「词级淡入」（见 [PM-129](./129-chat-streaming-fade.md)）通过 Streamdown 的 `components` prop 实现：`fadeText.tsx` 为一批块级标签提供自定义组件，把文本节点包进 `.alma-fade-word` span。

```ts
// 旧代码
const FADE_TAGS = ['p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'li', 'strong', 'em', 'blockquote'] as const;
```

关键事实链：

1. **Streamdown 的 `components` 合并是「替换」语义**：
   `H = useMemo(() => ({ ...defaultComponents, ...userComponents }))`。用户提供的同名标签组件会**整体替换**掉 Streamdown 自带组件。

2. **Streamdown 把版式类写在它「自己的组件里」**，而不是通过 rehype 注入到 HAST 节点属性上。因此一旦被替换，这些类就随之丢失：
   - `ol`/`ul`：`list-inside list-decimal`（即 `list-style-position: inside`）
   - `li`：`py-1 [&>p]:inline` ← **关键**
   - `h1`：`text-3xl`、`h3`：`text-xl` …
   - `blockquote`：`border-l-4 pl-4 italic`

3. **`fadeComponents` 渲染的是「裸标签」**（`<li {...rest}>` 不带任何 className，因为纯 Markdown 的 HAST 节点上没有 className 可透传），于是 Streamdown 的类被丢弃。

4. **`li` 丢掉 `[&>p]:inline` 后与 `ol` 的 `list-inside` 相互冲突**：
   - `list-style-position: inside` 把标号作为 li 内容盒的**首个行内内容**渲染；
   - Streamdown 之所以额外加 `[&>p]:inline`，正是为了在 inside 定位下把松散列表的 `<p>` 子节点变成行内，使标号和正文同处一行；
   - 一旦 `[&>p]:inline` 丢失，松散列表项里的 `<p>` 保持 `display:block`，**掉到标号下面另起一行** → 出现「`1.` 独占一行」。

   紧凑列表（tight list，`<li>` 直接是文本、无 `<p>`）不受影响，所以问题只在**松散列表**（项间有空行或多段落）出现，具有迷惑性。

### 为什么标题也扁平

同一机制：`fadeComponents` 覆盖 `h1`–`h6` → 裸 `<h1>` → 丢失 `text-3xl` 等 → 标题按正文字号渲染。CDP 实测 assistant 内 `h3.fontSize=15px`、`data-streamdown=null`，坐实这不是「设计如此」而是被 override 剥掉了样式。

### CDP 实证（修复前，DOM 注入对照）

| 结构 | `p.display` | `p` 相对 li 顶部偏移 | li 高度 |
|------|------------|----------------------|---------|
| `li.py-1`（无 `[&>p]:inline`） | `block` | **26px（掉到标号下方）** | 53px（两行） |
| `li.py-1 [&>p]:inline` | `inline` | 6px（同一行） | 30px（一行） |

## 修复方案

**只覆盖 `p`**。因为 Streamdown 的 `p` 组件本身就是裸的（`<p className={t}>`），替换它零损失；其余块级标签一律交回 Streamdown 自带组件渲染，保留其版式类。

```ts
// 新代码
const FADE_TAGS = ['p'] as const;
```

**为什么不丢失淡入效果：**

- `fadeWalk` 会**递归遍历整棵子树**，所以 `<p>` 内部的 bold / italic / 链接等行内内容照常淡入 —— 无需把 `strong`/`em` 也列为覆盖项。
- 标题、列表、引用块内部若不含 `.alma-fade-word`，会自动落到 `index.css` 的**块级淡入**兜底：
  ```css
  .streaming-response > *:not(ol):not(ul):not(:has(.alma-fade-word)) {
      animation: streamingTextReveal ...;   /* 标题、引用块 */
  }
  .streaming-response > ol, .streaming-response > ul {
      animation: streamingListReveal ...;   /* 列表整体 */
  }
  ```
  该 `:not(:has(.alma-fade-word))` 分支本就是为「没有词级动画的块」准备的，天然兜底，不会突兀「pop」。

代价仅为：**标题正文、紧凑列表项的直接文本**在流式时不再逐词淡入，而是整块淡入 —— 相对「标题被渲染成正文大小」这个正确性 bug，完全可接受。

### 修复后 CDP 实证（reload 后）

- `li.class = [py-1 [&>p]:inline]`，`data-streamdown=list-item` ✅ 恢复
- `h3`：`data-streamdown=heading-3`，`fontSize=18.75px`（原 15px 扁平）✅ 恢复
- `strong` 标签数 = 0（Streamdown 用 `<span data-streamdown="strong">` 渲染）✅ 恢复

## 经验教训

1. **给 Streamdown/react-markdown 传 `components` 覆盖 = 整体替换该标签**。凡是被覆盖的标签，Streamdown 写在其自带组件里的版式/布局类会**全部丢失**。覆盖前必须确认该标签在 Streamdown 里是否携带类。
2. **`fadeWalk` 已递归**，只需覆盖「直接承载文本、且 Streamdown 未加样式」的最外层块（实践中就是 `p`）。覆盖行内标签（strong/em）纯属冗余，还会顺带剥掉 Streamdown 的样式与 `data-streamdown`。
3. **`list-inside` + 块级 `<p>` = 标号掉到下一行**。Streamdown 用 `[&>p]:inline` 抵消这一点，任何绕过其 `li` 组件的做法都必须自己补上等价规则。
4. **别把 Streamdown 的类硬编码进业务代码**（如在 fade 组件里手写 `text-3xl`/`[&>p]:inline`）：那会与 pinned 的 streamdown 版本强耦合，升级即漂移。首选「减法」—— 不覆盖、交回 Streamdown。

## 预防措施

- 新增/修改 `fadeText.tsx` 的 `FADE_TAGS` 时，先确认目标标签在 `node_modules/streamdown/dist` 里对应组件是否带 className；带的一律不要覆盖。
- 关联阅读：[PM-129 聊天流式淡入动画恢复](./129-chat-streaming-fade.md)（本 bug 是该次「改用 React 层 components 覆盖做词级淡入」方案的遗留副作用）。
