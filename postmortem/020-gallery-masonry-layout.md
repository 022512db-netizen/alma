# Postmortem: Gallery Masonry 图片布局问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-020 |
| **严重级别** | P2 - 中 (Gallery 功能无法正常使用) |
| **影响范围** | 所有使用 Gallery 功能的用户 |
| **发生时间** | 2025-12-09 ~ 2025-12-10 |
| **持续时间** | 约 1 天 |
| **修复 Commits** | 15 个 |

## 事故描述

Gallery 图片瀑布流功能在实现缓存和 Masonry 布局后出现了一系列严重问题：

1. **数据库参数不匹配**：INSERT 语句的列数与值数不一致，导致图片无法保存
2. **图片 URL 访问失败**：`file://` 协议的 URL 在 Web 环境中无法访问
3. **宽高比计算错误**：高度/宽度的比值被错误地计算，导致图片严重变形
4. **无限滚动失效**：masonic 库需要基于 window scroll，自定义滚动容器导致只能加载前两页
5. **初始加载闪烁**：onRender 回调在首次渲染时立即触发 loadMore，导致页面抖动
6. **图片排序错乱**：CSS columns 布局按列优先填充，破坏了时间顺序

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 12-09 21:57 | 修复流式更新时同步 gallery 缓存 | `7b0c1ee` |
| 12-09 21:59 | 修复缩略图按行优先排序 | `88c9332` |
| 12-09 23:13 | 修复 INSERT 语句参数数量 | `af7a307` |
| 12-09 23:14 | 重建 gallery_images 表移除 url 列 | `ffc87c4` |
| 12-09 23:16 | 对齐 INSERT 参数与列列表 | `8122240` |
| 12-09 23:19 | 初始化 masonry span 计算顺序 | `24e66d5` |
| 12-09 23:23 | 通过 API 静态端点提供缓存文件 | `ed221b0` |
| 12-09 23:26 | 改进 masonry span 计算 | `b39de08` |
| 12-09 23:39 | 避免已有 URL 时重复获取 | `d4fd774` |
| 12-09 23:41 | 使用正确的宽高比存储 | `ae94fc0` |
| 12-09 23:42 | URL 缺失时按需获取图片 | `0ddd652` |
| 12-09 23:46 | 将 masonic 连接到内部滚动容器 | `8253049` |
| 12-10 00:05 | 改用 window scroll 实现无限加载 | `837defa` |
| 12-10 00:20 | 防止初始加载时的闪烁 | `3438c92` |
| 12-10 00:28 | 使用 window scroll 监听替代 onRender | `aff5ef6` |

## 根因分析

### 问题 1: 数据库 INSERT 语句参数不匹配

**文件**: `electron/database-sqlite.ts`

重构 gallery_images 表时移除了 `url` 列，但 INSERT 语句中仍然保留了对应的占位符，导致参数数量不匹配。

```typescript
// 问题代码 - 列数与值数不匹配
const insertStmt = this.sqlite.prepare(`
    INSERT OR REPLACE INTO gallery_images
    (id, message_id, thread_id, thread_title, part_index, media_type, filename, url, width, height, aspect_ratio, file_path, created_at)
    VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?)
`);

// 修复代码 - 移除 url 列
const insertStmt = this.sqlite.prepare(`
    INSERT OR REPLACE INTO gallery_images
    (id, message_id, thread_id, thread_title, part_index, media_type, filename, width, height, aspect_ratio, file_path, created_at)
    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`);
```

### 问题 2: file:// URL 无法在 Web 环境访问

**文件**: `electron/server.ts`

最初实现使用 `file://` 协议返回本地缓存图片的 URL，但 Web 前端无法访问 `file://` URL（安全限制）。

```typescript
// 问题代码 - file:// 无法在前端访问
const imagesWithLocal = images.map(img =>
    img.filePath && fs.existsSync(img.filePath)
        ? { ...img, url: `file://${img.filePath}` }
        : { ...img, url: undefined }
);

// 修复代码 - 通过 Express 静态路由提供文件
// 1. 设置静态文件路由
this.app.use('/api/gallery/cache', express.static(this.galleryCacheDir));

// 2. 返回 HTTP URL
const toStaticUrl = (filePath?: string | null) =>
    filePath && fs.existsSync(filePath)
        ? `${req.protocol}://${req.get('host')}/api/gallery/cache/${path.basename(filePath)}`
        : undefined;
const imagesWithLocal = images.map(img => ({ ...img, url: toStaticUrl(img.filePath) }));
```

### 问题 3: 宽高比计算公式错误

**文件**: `src/pages/GalleryWindow.tsx`

宽高比（aspect-ratio）应该是 `width / height`，但代码中错误地使用了 `height / width`，导致图片显示比例严重失真。

```typescript
// 问题代码 - 高度/宽度是错误的
const ratio = data.aspectRatio || (data.height && data.width ? data.height / data.width : 1);
return (
    <div style={{ aspectRatio: `${ratio || 1}` }}>
        ...
    </div>
);

// 修复代码 - 使用正确的 width/height
const ratioValue = data.aspectRatio || (data.width && data.height ? data.width / data.height : 1);
// CSS aspect-ratio 支持 "width / height" 格式，更直观
const aspectRatioStyle = data.width && data.height
    ? `${data.width} / ${data.height}`
    : `${ratioValue || 1}`;
return (
    <div style={{ aspectRatio: aspectRatioStyle }}>
        ...
    </div>
);
```

### 问题 4: masonic 无法检测自定义滚动容器

**文件**: `src/pages/GalleryWindow.tsx`

masonic 库的虚拟化基于 window scroll 事件。最初的实现使用了嵌套的 flex 布局，滚动发生在内部容器而不是 window，导致 masonic 无法检测滚动位置，只能渲染前两页图片。

```typescript
// 问题代码 - 使用内部滚动容器
<div className="gallery-shell h-screen bg-slate-100 flex flex-col">
    {/* Header */}
    <div className="flex items-center justify-between px-6 py-4 border-b">...</div>
    {/* 内部滚动容器 - masonic 检测不到 */}
    <div className="flex-1 overflow-y-auto">
        <MasonryGrid ... />
    </div>
</div>

// 修复代码 - 使用 window scroll
<div className="gallery-shell min-h-screen bg-slate-100 relative">
    {/* 使用 sticky header */}
    <div className="sticky top-0 z-10 flex items-center justify-between px-6 py-4 border-b bg-slate-100">
        ...
    </div>
    {/* 直接放置内容，依赖 window scroll */}
    <div>
        <MasonryGrid ... />
    </div>
</div>
```

### 问题 5: onRender 回调触发时机问题

**文件**: `src/pages/GalleryWindow.tsx`

masonic 的 `onRender` 回调在首次渲染时就会触发，立即满足"距离底部 10 项"的条件，导致 loadMore 被立即调用，页面出现闪烁。

```typescript
// 问题代码 - 首次渲染即触发 loadMore
const handleRender = useCallback(
    (_startIndex: number, stopIndex: number, items: GalleryImage[]) => {
        // Load more when we're within 10 items of the end
        if (hasMore && stopIndex >= items.length - 10) {
            onLoadMoreRef.current();  // 首次渲染就会触发！
        }
    },
    [hasMore]
);

// 修复代码 - 跳过首次渲染
const isFirstRender = useRef(true);

const handleRender = useCallback((_startIndex: number, stopIndex: number, items: GalleryImage[]) => {
    // Skip the first render to avoid immediate load more trigger
    if (isFirstRender.current) {
        isFirstRender.current = false;
        return;
    }
    // Load more when we're within 10 items of the end
    if (hasMoreRef.current && stopIndex >= items.length - 10) {
        onLoadMoreRef.current();
    }
}, []);

// 最终修复 - 使用 window scroll listener 替代 onRender
useEffect(() => {
    if (isLoading || !hasMore) return;

    const handleScroll = () => {
        const scrollTop = window.scrollY;
        const windowHeight = window.innerHeight;
        const documentHeight = document.documentElement.scrollHeight;

        if (documentHeight - scrollTop - windowHeight < 300) {
            loadMore();
        }
    };

    window.addEventListener('scroll', handleScroll, { passive: true });
    return () => window.removeEventListener('scroll', handleScroll);
}, [isLoading, hasMore, loadMore]);
```

### 问题 6: CSS columns 破坏时间顺序

**文件**: `src/pages/GalleryWindow.tsx`

CSS `columns` 布局按列优先填充（column-major），而不是按行优先（row-major）。这导致最新的图片出现在第一列，而不是按从左到右、从上到下的顺序排列。

```typescript
// 问题代码 - columns 按列填充
<div className="columns-2 sm:columns-3 md:columns-4 lg:columns-5 xl:columns-6 gap-3 p-4 [column-fill:_balance]">
    {images.map((image, index) => (
        <div key={image.id} className="mb-3 break-inside-avoid ...">
            ...
        </div>
    ))}
</div>

// 修复代码 - 使用 grid 保持行优先顺序
<div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 gap-3 p-4">
    {images.map((image, index) => (
        <div key={image.id} className="...">
            ...
        </div>
    ))}
</div>
```

### 问题 7: masonry span 计算未初始化

**文件**: `src/pages/GalleryWindow.tsx`

`recomputeSpans` 函数在 `useEffect` 中被调用，但函数定义在 effect 之后，导致在调用时函数还未初始化。

```typescript
// 问题代码 - recomputeSpans 在定义前被使用
const [rowSpans, setRowSpans] = useState<Map<string, number>>(new Map());

// Seed ratios from server-provided dimensions
useEffect(() => {
    const next = new Map<string, number>(ratiosRef.current);
    images.forEach(img => {
        const ratio = img.aspectRatio || (img.height && img.width ? img.height / img.width : null);
        if (ratio) {
            next.set(img.id, ratio);
        }
    });
    ratiosRef.current = next;
    recomputeSpans();  // 此时 recomputeSpans 还未定义！
}, [images, recomputeSpans]);

const recomputeSpans = useCallback(() => { ... }, [columnCount, GAP]);

// 修复代码 - 调整声明顺序
const recomputeSpans = useCallback(() => {
    if (!containerRef.current) return;
    const width = containerRef.current.clientWidth;
    const styles = getComputedStyle(containerRef.current);
    const paddingX = parseFloat(styles.paddingLeft || '0') + parseFloat(styles.paddingRight || '0');
    const available = width - paddingX;
    const colWidth = (available - GAP * (columnCount - 1)) / columnCount;

    const next = new Map<string, number>();
    ratiosRef.current.forEach((ratio, id) => {
        const height = colWidth * ratio;
        const span = Math.max(1, Math.ceil(height / ROW_HEIGHT));
        next.set(id, span);
    });

    // Ensure every image has a span even if ratio missing
    images.forEach(img => {
        if (!next.has(img.id)) {
            next.set(img.id, fallbackSpan);
        }
    });

    setRowSpans(next);
}, [columnCount, GAP, images]);

// 现在可以安全调用 recomputeSpans
useEffect(() => {
    // ...seed ratios...
    recomputeSpans();
}, [images, recomputeSpans]);
```

### 问题 8: 图片 URL 重复获取

**文件**: `src/pages/GalleryWindow.tsx`

LazyImage 组件没有检查是否已经有 URL，每次进入视口都会重新发起请求获取 URL。

```typescript
// 问题代码 - 每次都重新获取 URL
const [imageUrl, setImageUrl] = useState<string | null>(null);

useEffect(() => {
    if (!isInView) return;
    // 即使已有 URL 也会重新获取
    fetchImageUrl(baseURL, imageId).then(url => {
        if (url) setImageUrl(url);
    });
}, [isInView, baseURL, imageId]);

// 修复代码 - 检查现有 URL，支持初始 URL
const [imageUrl, setImageUrl] = useState<string | null>(initialUrl ?? null);

useEffect(() => {
    if (imageUrl || initialUrl) return;  // 已有 URL 则跳过
    if (!isInView) return;

    fetchImageUrl(baseURL, imageId).then(url => {
        if (url) setImageUrl(url);
    });
}, [isInView, baseURL, imageId, imageUrl, initialUrl]);
```

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **功能不可用** | Gallery 页面无法显示任何图片 |
| **图片变形** | 错误的宽高比导致图片严重拉伸或压缩 |
| **加载不完整** | 只能加载前两页图片，无法滚动加载更多 |
| **视觉闪烁** | 初始加载时页面抖动 |
| **顺序错乱** | 最新图片不在预期位置 |

## 经验教训

### 1. 数据库 Schema 变更需要同步更新所有相关 SQL 语句

移除或添加列时，必须检查所有 INSERT、UPDATE、SELECT 语句，确保参数数量和顺序一致。

**行动项**: 考虑使用 ORM 的类型安全特性自动检测 Schema 与查询的不匹配。

### 2. 前端无法访问 file:// 协议

出于安全原因，Web 应用无法通过 `file://` 协议访问本地文件。需要通过 HTTP 服务器提供静态文件。

**行动项**: 在设计本地缓存方案时，始终考虑通过 HTTP 端点暴露文件。

### 3. 理解第三方库的工作原理

masonic 库依赖 window scroll 事件进行虚拟化。使用自定义滚动容器会破坏其核心功能。

**行动项**: 使用第三方库前，仔细阅读文档了解其设计假设和限制。

### 4. CSS aspect-ratio 的正确格式

CSS `aspect-ratio` 属性期望 `width / height` 格式（或单个数值表示宽高比）。数学公式和 CSS 属性的语义需要区分清楚。

**行动项**: 在代码审查中特别注意数学计算的语义正确性。

### 5. 布局算法的填充顺序

CSS `columns` 按列填充，CSS `grid` 按行填充。选择布局方案时需要考虑内容的逻辑顺序。

**行动项**: 为常见布局模式创建可复用组件，明确其排序行为。

### 6. React Hook 的声明顺序

`useCallback` 定义的函数不能在其定义之前的 `useEffect` 中使用。即使 ESLint 能捕获依赖问题，运行时行为仍可能出错。

**行动项**: 确保 Hook 之间的依赖关系在代码顺序上正确。

## 预防措施

### 短期

- [ ] 添加 Gallery 功能的端到端测试
- [ ] 添加数据库 Schema 变更的检查脚本
- [ ] 为宽高比计算添加单元测试

### 中期

- [ ] 使用 TypeScript 严格模式检测 SQL 参数不匹配
- [ ] 添加视觉回归测试检测布局问题
- [ ] 创建 Masonry 布局的封装组件，隐藏 scroll 实现细节

### 长期

- [ ] 考虑使用 react-virtuoso 等更灵活的虚拟滚动库
- [ ] 实现图片缓存层的自动化测试
- [ ] 建立前端布局组件的设计系统

## 问题修复顺序分析

这 15 个 commit 展示了一个典型的"雪崩式"修复过程：

```
7b0c1ee ─┐
88c9332  │  基础功能修复
af7a307  │  (数据库 Schema、排序)
ffc87c4  │
8122240 ─┘
    │
24e66d5 ─┐
ed221b0  │  数据访问层修复
b39de08  │  (URL 访问、span 计算)
d4fd774  │
ae94fc0 ─┘
    │
0ddd652 ─┐
8253049  │  滚动加载修复
837defa  │  (masonic 集成)
3438c92  │
aff5ef6 ─┘
```

修复过程中多次尝试不同方案：
1. 最初尝试让 masonic 使用自定义滚动容器 (`8253049`)
2. 发现不工作后改为 window scroll (`837defa`)
3. 发现 onRender 触发问题后添加首次渲染跳过 (`3438c92`)
4. 最终简化为纯 window scroll listener (`aff5ef6`)

这表明在处理第三方库集成问题时，需要更多前期调研以避免试错。

## 相关文档

- `src/pages/GalleryWindow.tsx` - Gallery 页面和 Masonry 组件
- `electron/database-sqlite.ts` - 数据库 Schema 和查询
- `electron/server.ts` - API 服务器和静态文件路由
