export type PresentationLayoutRole = 'hero' | 'supporting' | 'data' | 'transition' | 'summary';
export type PresentationZonePurpose = 'title' | 'subtitle' | 'body' | 'image' | 'chart' | 'table' | 'metric' | 'quote' | 'process' | 'footer';

export interface PresentationLayoutZone {
    id: string;
    purpose: PresentationZonePurpose;
    x: number;
    y: number;
    w: number;
    h: number;
    recommendedFontSize?: [number, number];
}

export interface PresentationLayoutContract {
    id: string;
    name: string;
    description: string;
    roles: PresentationLayoutRole[];
    visualWeight: 'light' | 'medium' | 'heavy';
    keywords: string[];
    zones: PresentationLayoutZone[];
    rules: string[];
}

const title = (x: number, y: number, w: number, h: number, range: [number, number] = [32, 48]): PresentationLayoutZone => ({
    id: 'title',
    purpose: 'title',
    x,
    y,
    w,
    h,
    recommendedFontSize: range,
});

export const PRESENTATION_LAYOUTS: PresentationLayoutContract[] = [
    {
        id: 'hero-cinematic-left',
        name: '电影感左侧封面',
        description: '全幅主视觉承载氛围，左侧标题保持强对比与大留白',
        roles: ['hero'],
        visualWeight: 'heavy',
        keywords: ['cover', 'launch', 'hero', '封面', '发布', '视觉'],
        zones: [
            { id: 'visual', purpose: 'image', x: 0, y: 0, w: 13.333, h: 7.5 },
            title(0.85, 1.25, 6.3, 1.65, [48, 72]),
            { id: 'subtitle', purpose: 'subtitle', x: 0.9, y: 3.15, w: 5.5, h: 0.8, recommendedFontSize: [20, 28] },
            { id: 'footer', purpose: 'footer', x: 0.9, y: 6.75, w: 4.5, h: 0.3, recommendedFontSize: [12, 16] },
        ],
        rules: ['Darken the image behind text', 'Keep the title to two lines', 'Do not add cards'],
    },
    {
        id: 'hero-editorial-split',
        name: '编辑式分栏封面',
        description: '标题与主视觉各占一半，适合报告、人物与品牌故事',
        roles: ['hero'],
        visualWeight: 'heavy',
        keywords: ['cover', 'editorial', 'report', 'brand', '封面', '报告', '品牌'],
        zones: [
            title(0.75, 1.25, 5.4, 2.1, [46, 68]),
            { id: 'subtitle', purpose: 'subtitle', x: 0.78, y: 3.65, w: 4.9, h: 0.9, recommendedFontSize: [19, 26] },
            { id: 'visual', purpose: 'image', x: 6.6, y: 0, w: 6.733, h: 7.5 },
            { id: 'footer', purpose: 'footer', x: 0.78, y: 6.75, w: 4.7, h: 0.3, recommendedFontSize: [12, 16] },
        ],
        rules: ['Let the image touch three edges', 'Align title and subtitle to one vertical axis'],
    },
    {
        id: 'hero-type-monument',
        name: '巨型文字封面',
        description: '用超大文字本身形成主视觉，适合观点与宣言',
        roles: ['hero'],
        visualWeight: 'heavy',
        keywords: ['statement', 'opinion', 'bold', '宣言', '观点', '文字'],
        zones: [
            { id: 'eyebrow', purpose: 'subtitle', x: 0.8, y: 0.7, w: 4.5, h: 0.4, recommendedFontSize: [16, 22] },
            title(0.72, 1.35, 11.8, 3.5, [60, 96]),
            { id: 'subtitle', purpose: 'subtitle', x: 7.15, y: 5.35, w: 5.25, h: 0.75, recommendedFontSize: [20, 28] },
            { id: 'footer', purpose: 'footer', x: 0.8, y: 6.8, w: 4.5, h: 0.3, recommendedFontSize: [12, 16] },
        ],
        rules: ['Title is the only dominant object', 'Use asymmetry deliberately', 'No decorative icon row'],
    },
    {
        id: 'transition-number',
        name: '章节序号',
        description: '大序号与短章节标题建立节奏断点',
        roles: ['transition'],
        visualWeight: 'medium',
        keywords: ['section', 'chapter', 'transition', '章节', '分节', '过渡'],
        zones: [
            { id: 'number', purpose: 'metric', x: 0.8, y: 1.1, w: 3.2, h: 3, recommendedFontSize: [96, 160] },
            title(4.15, 2.05, 7.6, 1.5, [44, 64]),
            { id: 'subtitle', purpose: 'subtitle', x: 4.18, y: 3.75, w: 6.4, h: 0.7, recommendedFontSize: [18, 26] },
        ],
        rules: ['Keep copy minimal', 'Use one accent color only'],
    },
    {
        id: 'statement-center',
        name: '中心结论',
        description: '一条核心判断占据中心，适合作为章节结论或转折',
        roles: ['supporting', 'transition', 'summary'],
        visualWeight: 'medium',
        keywords: ['statement', 'insight', 'conclusion', '结论', '判断', '观点'],
        zones: [
            { id: 'label', purpose: 'subtitle', x: 4.5, y: 1.2, w: 4.3, h: 0.45, recommendedFontSize: [16, 22] },
            title(1.6, 2.05, 10.1, 2.2, [42, 62]),
            { id: 'support', purpose: 'body', x: 3.2, y: 4.65, w: 6.9, h: 0.9, recommendedFontSize: [19, 26] },
        ],
        rules: ['Use one sentence', 'Center only when the line lengths remain balanced'],
    },
    {
        id: 'visual-left-explanation-right',
        name: '左图右解',
        description: '大幅视觉在左，右侧用短标题和少量解释完成叙述',
        roles: ['supporting'],
        visualWeight: 'heavy',
        keywords: ['image', 'concept', 'case', '图片', '概念', '案例'],
        zones: [
            { id: 'visual', purpose: 'image', x: 0.6, y: 0.65, w: 6.1, h: 6.2 },
            title(7.25, 1.2, 5.2, 1.15, [34, 48]),
            { id: 'body', purpose: 'body', x: 7.28, y: 2.75, w: 4.9, h: 2.6, recommendedFontSize: [18, 25] },
            { id: 'footer', purpose: 'footer', x: 7.28, y: 6.55, w: 4.7, h: 0.3, recommendedFontSize: [12, 16] },
        ],
        rules: ['Image is the largest object', 'Limit body to four short lines'],
    },
    {
        id: 'explanation-left-visual-right',
        name: '左解右图',
        description: '左侧叙述、右侧主视觉，和上一版式形成镜像节奏',
        roles: ['supporting'],
        visualWeight: 'heavy',
        keywords: ['image', 'concept', 'case', '图片', '概念', '案例'],
        zones: [
            title(0.8, 1.2, 5.2, 1.15, [34, 48]),
            { id: 'body', purpose: 'body', x: 0.83, y: 2.75, w: 4.85, h: 2.6, recommendedFontSize: [18, 25] },
            { id: 'visual', purpose: 'image', x: 6.6, y: 0.65, w: 6.1, h: 6.2 },
            { id: 'footer', purpose: 'footer', x: 0.83, y: 6.55, w: 4.7, h: 0.3, recommendedFontSize: [12, 16] },
        ],
        rules: ['Image is the largest object', 'Limit body to four short lines'],
    },
    {
        id: 'three-arguments',
        name: '三支柱',
        description: '三个同级观点，利用垂直节奏和图标建立可扫读结构',
        roles: ['supporting'],
        visualWeight: 'medium',
        keywords: ['three', 'pillars', 'features', '三点', '支柱', '特性'],
        zones: [
            title(0.75, 0.55, 11.8, 0.75),
            { id: 'pillar-1', purpose: 'body', x: 0.8, y: 1.75, w: 3.7, h: 4.7, recommendedFontSize: [18, 28] },
            { id: 'pillar-2', purpose: 'body', x: 4.82, y: 1.75, w: 3.7, h: 4.7, recommendedFontSize: [18, 28] },
            { id: 'pillar-3', purpose: 'body', x: 8.84, y: 1.75, w: 3.7, h: 4.7, recommendedFontSize: [18, 28] },
        ],
        rules: ['Keep the three arguments semantically parallel', 'Use equal baselines', 'Avoid card borders unless necessary'],
    },
    {
        id: 'comparison-two-sides',
        name: '双向对比',
        description: '两个方案、阶段或观点并列对照',
        roles: ['supporting', 'data'],
        visualWeight: 'medium',
        keywords: ['compare', 'versus', 'options', '对比', '方案', '选择'],
        zones: [
            title(0.75, 0.55, 11.8, 0.75),
            { id: 'left', purpose: 'body', x: 0.8, y: 1.75, w: 5.65, h: 4.9, recommendedFontSize: [18, 28] },
            { id: 'right', purpose: 'body', x: 6.88, y: 1.75, w: 5.65, h: 4.9, recommendedFontSize: [18, 28] },
        ],
        rules: ['Use matched information structure', 'Highlight only the decisive difference'],
    },
    {
        id: 'metric-spotlight',
        name: '单指标聚光',
        description: '一个数字成为整页主角，并用一句话解释意义',
        roles: ['data', 'summary'],
        visualWeight: 'heavy',
        keywords: ['kpi', 'number', 'metric', '关键指标', '数字', '数据'],
        zones: [
            { id: 'label', purpose: 'subtitle', x: 1.0, y: 1.0, w: 4.8, h: 0.5, recommendedFontSize: [18, 24] },
            { id: 'metric', purpose: 'metric', x: 0.85, y: 1.65, w: 8.6, h: 2.45, recommendedFontSize: [84, 150] },
            { id: 'context', purpose: 'body', x: 1.0, y: 4.55, w: 6.8, h: 1.1, recommendedFontSize: [22, 30] },
            { id: 'visual', purpose: 'image', x: 9.2, y: 0.8, w: 3.55, h: 5.95 },
        ],
        rules: ['The metric must dominate', 'Do not add unrelated secondary KPIs'],
    },
    {
        id: 'metrics-duet',
        name: '双指标',
        description: '两个同权重 KPI 并列，用于变化或双目标表达',
        roles: ['data', 'summary'],
        visualWeight: 'heavy',
        keywords: ['two kpi', 'metrics', '双指标', '双数据'],
        zones: [
            title(0.75, 0.55, 11.8, 0.75),
            { id: 'metric-1', purpose: 'metric', x: 0.9, y: 1.65, w: 5.55, h: 4.7, recommendedFontSize: [64, 112] },
            { id: 'metric-2', purpose: 'metric', x: 6.88, y: 1.65, w: 5.55, h: 4.7, recommendedFontSize: [64, 112] },
        ],
        rules: ['Use the same number baseline', 'Keep label lengths comparable'],
    },
    {
        id: 'quote-editorial',
        name: '编辑式引语',
        description: '长引语或用户声音与人物视觉组合',
        roles: ['supporting', 'transition'],
        visualWeight: 'medium',
        keywords: ['quote', 'testimonial', 'voice', '引语', '引用', '用户声音'],
        zones: [
            { id: 'visual', purpose: 'image', x: 0, y: 0, w: 4.7, h: 7.5 },
            { id: 'quote', purpose: 'quote', x: 5.35, y: 1.25, w: 6.85, h: 3.6, recommendedFontSize: [30, 46] },
            { id: 'attribution', purpose: 'subtitle', x: 5.4, y: 5.25, w: 5.5, h: 0.75, recommendedFontSize: [16, 22] },
        ],
        rules: ['Quote is limited to three lines', 'Use a real attribution or omit it'],
    },
    {
        id: 'process-ribbon',
        name: '横向流程',
        description: '三到五步沿单一方向推进，强调顺序和转化',
        roles: ['supporting'],
        visualWeight: 'medium',
        keywords: ['process', 'steps', 'journey', '流程', '步骤', '路径'],
        zones: [title(0.75, 0.55, 11.8, 0.75), { id: 'process', purpose: 'process', x: 0.8, y: 1.75, w: 11.75, h: 4.85, recommendedFontSize: [17, 26] }],
        rules: ['Use three to five steps', 'Keep connectors behind labels', 'Show one direction of travel'],
    },
    {
        id: 'chart-with-takeaway',
        name: '图表与结论',
        description: '原生图表占据主区域，旁边只保留一个关键洞察',
        roles: ['data'],
        visualWeight: 'heavy',
        keywords: ['chart', 'trend', 'analysis', '图表', '趋势', '分析'],
        zones: [
            title(0.75, 0.45, 11.8, 0.75),
            { id: 'chart', purpose: 'chart', x: 0.7, y: 1.45, w: 8.55, h: 5.35 },
            { id: 'takeaway', purpose: 'body', x: 9.62, y: 1.75, w: 2.8, h: 3.8, recommendedFontSize: [20, 30] },
            { id: 'source', purpose: 'footer', x: 9.62, y: 6.3, w: 2.8, h: 0.35, recommendedFontSize: [10, 14] },
        ],
        rules: ['Highlight one datapoint', 'Remove chart junk', 'State the conclusion in the title'],
    },
    {
        id: 'table-with-callout',
        name: '表格与强调',
        description: '清晰表格配合一个结论区，适合事实核对和方案比较',
        roles: ['data'],
        visualWeight: 'medium',
        keywords: ['table', 'comparison', 'facts', '表格', '比较', '事实'],
        zones: [
            title(0.75, 0.45, 11.8, 0.75),
            { id: 'table', purpose: 'table', x: 0.75, y: 1.45, w: 9.25, h: 5.2, recommendedFontSize: [14, 20] },
            { id: 'takeaway', purpose: 'body', x: 10.35, y: 1.65, w: 2.25, h: 3.7, recommendedFontSize: [18, 26] },
            { id: 'source', purpose: 'footer', x: 10.35, y: 6.15, w: 2.25, h: 0.4, recommendedFontSize: [10, 14] },
        ],
        rules: ['Use no more than seven visible rows', 'Emphasize one row or column', 'Move detail to notes'],
    },
    {
        id: 'before-after-bridge',
        name: '前后转变',
        description: '左右展示现状与目标，中间明确变化方向',
        roles: ['supporting', 'summary'],
        visualWeight: 'medium',
        keywords: ['before after', 'transformation', 'change', '前后', '转变', '变化'],
        zones: [
            title(0.75, 0.5, 11.8, 0.75),
            { id: 'before', purpose: 'body', x: 0.8, y: 1.7, w: 5.2, h: 4.9, recommendedFontSize: [18, 28] },
            { id: 'bridge', purpose: 'process', x: 6.08, y: 2.9, w: 1.18, h: 1.25, recommendedFontSize: [22, 34] },
            { id: 'after', purpose: 'body', x: 7.35, y: 1.7, w: 5.2, h: 4.9, recommendedFontSize: [18, 28] },
        ],
        rules: ['Make after visually stronger than before', 'Use parallel labels'],
    },
    {
        id: 'matrix-four',
        name: '四象限',
        description: '四个概念按二维关系或四类框架组织',
        roles: ['supporting', 'data'],
        visualWeight: 'medium',
        keywords: ['matrix', 'quadrant', 'framework', '矩阵', '四象限', '框架'],
        zones: [title(0.75, 0.45, 11.8, 0.75), { id: 'matrix', purpose: 'body', x: 1.2, y: 1.45, w: 10.9, h: 5.5, recommendedFontSize: [17, 26] }],
        rules: ['Every quadrant needs a distinct meaning', 'Use shared axes when the content is truly two-dimensional'],
    },
    {
        id: 'timeline-milestones',
        name: '里程碑时间线',
        description: '用三到六个节点表达历史、计划或演进',
        roles: ['supporting'],
        visualWeight: 'medium',
        keywords: ['timeline', 'roadmap', 'milestone', '时间线', '路线图', '里程碑'],
        zones: [title(0.75, 0.5, 11.8, 0.75), { id: 'timeline', purpose: 'process', x: 0.8, y: 1.7, w: 11.75, h: 4.95, recommendedFontSize: [17, 26] }],
        rules: ['Use three to six milestones', 'Keep dates on one baseline', 'Separate completed and future phases'],
    },
    {
        id: 'agenda-journey',
        name: '叙事目录',
        description: '将章节组织成一条阅读路径，而不是传统项目符号列表',
        roles: ['supporting'],
        visualWeight: 'light',
        keywords: ['agenda', 'contents', 'story', '目录', '议程', '结构'],
        zones: [title(0.75, 0.55, 4.2, 0.85), { id: 'journey', purpose: 'process', x: 4.35, y: 1.25, w: 8.15, h: 5.65, recommendedFontSize: [19, 30] }],
        rules: ['Use three to five chapters', 'Give every chapter a verb or question'],
    },
    {
        id: 'closing-resonance',
        name: '收束留响',
        description: '一句结论或行动号召与克制视觉共同留下最终印象',
        roles: ['summary'],
        visualWeight: 'heavy',
        keywords: ['closing', 'summary', 'call to action', '结尾', '总结', '行动'],
        zones: [
            { id: 'visual', purpose: 'image', x: 0, y: 0, w: 13.333, h: 7.5 },
            title(1.2, 1.8, 10.9, 2.25, [46, 72]),
            { id: 'action', purpose: 'subtitle', x: 3.0, y: 4.55, w: 7.3, h: 0.8, recommendedFontSize: [20, 30] },
            { id: 'contact', purpose: 'footer', x: 4.15, y: 6.5, w: 5.0, h: 0.35, recommendedFontSize: [12, 17] },
        ],
        rules: ['End with one memorable idea', 'Use an overlay when text sits on an image', 'Avoid a dense recap'],
    },
];

function scoreLayout(layout: PresentationLayoutContract, query: string, role?: PresentationLayoutRole): number {
    const normalized = query.toLowerCase();
    let score = role && layout.roles.includes(role) ? 20 : 0;
    for (const keyword of layout.keywords) {
        if (normalized.includes(keyword.toLowerCase())) score += keyword.length > 2 ? 4 : 2;
    }
    if (normalized.includes(layout.id) || normalized.includes(layout.name.toLowerCase())) score += 30;
    return score;
}

function scaleForCanvas(layout: PresentationLayoutContract, canvas: 'wide' | 'standard'): PresentationLayoutContract {
    if (canvas === 'wide') return layout;
    const xScale = 10 / 13.333;
    return {
        ...layout,
        zones: layout.zones.map(zone => ({ ...zone, x: Number((zone.x * xScale).toFixed(3)), w: Number((zone.w * xScale).toFixed(3)) })),
    };
}

export function findPresentationLayouts(input: {
    query?: string;
    role?: PresentationLayoutRole;
    limit?: number;
    canvas?: 'wide' | 'standard';
}): PresentationLayoutContract[] {
    const query = input.query ?? '';
    const limit = input.limit ?? 6;
    return PRESENTATION_LAYOUTS.map((layout, index) => ({ layout, index, score: scoreLayout(layout, query, input.role) }))
        .sort((a, b) => b.score - a.score || a.index - b.index)
        .slice(0, limit)
        .map(result => scaleForCanvas(result.layout, input.canvas ?? 'wide'));
}

export function getPresentationLayout(id: string): PresentationLayoutContract | undefined {
    return PRESENTATION_LAYOUTS.find(layout => layout.id === id);
}
