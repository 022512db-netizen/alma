import type { DesignContract, PresentationTheme } from './schema';

export interface PresentationDesignProfile {
    id: string;
    name: string;
    description: string;
    keywords: string[];
    theme: PresentationTheme;
    design: DesignContract;
}

export const PRESENTATION_DESIGNS: PresentationDesignProfile[] = [
    {
        id: 'editorial-documentary',
        name: '编辑纪实',
        description: '温暖纸张底色、克制排版和大幅纪实摄影，适合人物、品牌故事与深度报告',
        keywords: ['editorial', 'documentary', 'story', 'brand', 'people', 'report', 'magazine', '编辑', '纪实', '人物', '品牌', '报告', '杂志'],
        theme: {
            name: 'Editorial Documentary',
            headFontFace: 'Aptos Display',
            bodyFontFace: 'Aptos',
            background: 'F4F0E8',
            foreground: '191816',
            accent: 'C4512D',
            muted: '746E65',
        },
        design: {
            visualDirection: 'Editorial composition with generous negative space and one dominant documentary image',
            imageDirection: 'Natural documentary photography with human context and restrained grading',
            density: 'airy',
            minimumBodyFontSize: 18,
            minimumTitleFontSize: 34,
        },
    },
    {
        id: 'midnight-launch',
        name: '午夜发布会',
        description: '深色舞台、冷色高光和大比例产品视觉，适合科技发布、产品路演与愿景表达',
        keywords: ['technology', 'launch', 'product', 'ai', 'future', 'pitch', '科技', '发布会', '产品', '人工智能', '未来', '路演'],
        theme: {
            name: 'Midnight Launch',
            headFontFace: 'Aptos Display',
            bodyFontFace: 'Aptos',
            background: '0A0D14',
            foreground: 'F7F9FC',
            accent: '68A7FF',
            muted: '97A3B6',
        },
        design: {
            visualDirection: 'Cinematic dark-stage presentation with luminous focal imagery and restrained type',
            imageDirection: 'High-contrast product photography, volumetric light, dark negative space',
            density: 'airy',
            minimumBodyFontSize: 18,
            minimumTitleFontSize: 36,
        },
    },
    {
        id: 'boardroom-minimal',
        name: '董事会极简',
        description: '白底、深蓝标题和严谨数据层级，适合经营复盘、战略汇报与管理层沟通',
        keywords: ['board', 'strategy', 'business', 'consulting', 'management', 'quarterly', '董事会', '战略', '商业', '咨询', '管理', '季度'],
        theme: {
            name: 'Boardroom Minimal',
            headFontFace: 'Aptos Display',
            bodyFontFace: 'Aptos',
            background: 'FFFFFF',
            foreground: '172033',
            accent: '2057B6',
            muted: '687386',
        },
        design: {
            visualDirection: 'Precise executive layout with clear hierarchy, restrained rules, and evidence-first charts',
            imageDirection: 'Architectural or operational photography with clean lines and neutral lighting',
            density: 'balanced',
            minimumBodyFontSize: 17,
            minimumTitleFontSize: 32,
        },
    },
    {
        id: 'signal-brutalist',
        name: '强信号',
        description: '超大字号、鲜明红色和非对称构图，适合观点演讲、创意提案与传播型内容',
        keywords: ['bold', 'creative', 'campaign', 'speech', 'opinion', 'brutalist', '大胆', '创意', '传播', '演讲', '观点', '提案'],
        theme: {
            name: 'Signal Brutalist',
            headFontFace: 'Arial Black',
            bodyFontFace: 'Arial',
            background: 'F2F0E9',
            foreground: '111111',
            accent: 'E5362C',
            muted: '5D5B55',
        },
        design: {
            visualDirection: 'Bold asymmetric editorial layout with oversized typography and one strong red signal',
            imageDirection: 'Graphic high-contrast photography with unusual crops and direct subjects',
            density: 'balanced',
            minimumBodyFontSize: 18,
            minimumTitleFontSize: 38,
        },
    },
    {
        id: 'academic-clean',
        name: '学术清晰',
        description: '安静白底、绿色强调和严谨图表，适合论文答辩、研究综述与教学材料',
        keywords: ['academic', 'research', 'science', 'thesis', 'education', 'evidence', '学术', '研究', '科学', '答辩', '教育', '证据'],
        theme: {
            name: 'Academic Clean',
            headFontFace: 'Aptos Display',
            bodyFontFace: 'Aptos',
            background: 'FBFCFA',
            foreground: '17231D',
            accent: '26734D',
            muted: '68766E',
        },
        design: {
            visualDirection: 'Calm research presentation with explicit evidence hierarchy and spacious diagrams',
            imageDirection: 'Scientific, archival, or field imagery with honest color and informative captions',
            density: 'balanced',
            minimumBodyFontSize: 17,
            minimumTitleFontSize: 32,
        },
    },
    {
        id: 'data-journalism',
        name: '数据新闻',
        description: '高可读图表、新闻式标题和清晰标注，适合行业分析、趋势解读与数据故事',
        keywords: ['data', 'analysis', 'trend', 'market', 'journalism', 'chart', '数据', '分析', '趋势', '市场', '新闻', '图表'],
        theme: {
            name: 'Data Journalism',
            headFontFace: 'Aptos Display',
            bodyFontFace: 'Aptos',
            background: 'F8FAFC',
            foreground: '142033',
            accent: '0088A9',
            muted: '657287',
        },
        design: {
            visualDirection: 'Evidence-led data storytelling with annotated charts and newspaper-like hierarchy',
            imageDirection: 'Contextual reportage images used sparingly; prefer native charts when data carries the point',
            density: 'balanced',
            minimumBodyFontSize: 17,
            minimumTitleFontSize: 32,
        },
    },
    {
        id: 'luxury-portfolio',
        name: '典藏作品集',
        description: '黑色、奶油白与低饱和金色，适合作品集、高端品牌、建筑与设计展示',
        keywords: ['luxury', 'portfolio', 'fashion', 'architecture', 'design', 'premium', '奢华', '作品集', '时尚', '建筑', '设计', '高端'],
        theme: {
            name: 'Luxury Portfolio',
            headFontFace: 'Bodoni 72',
            bodyFontFace: 'Avenir Next',
            background: '10100F',
            foreground: 'F1EBDD',
            accent: 'B69A68',
            muted: '9B9488',
        },
        design: {
            visualDirection: 'Gallery-like compositions with cinematic scale, quiet typography, and deliberate pacing',
            imageDirection: 'Museum-quality product, fashion, or architectural photography with rich blacks',
            density: 'airy',
            minimumBodyFontSize: 18,
            minimumTitleFontSize: 36,
        },
    },
    {
        id: 'classroom-vivid',
        name: '活力课堂',
        description: '明亮底色、友好字体和具体视觉示例，适合课程、培训与面向青少年的讲解',
        keywords: ['classroom', 'lesson', 'training', 'kids', 'education', 'workshop', '课堂', '课程', '培训', '孩子', '教育', '工作坊'],
        theme: {
            name: 'Classroom Vivid',
            headFontFace: 'Arial Rounded MT Bold',
            bodyFontFace: 'Aptos',
            background: 'FFF9E8',
            foreground: '18324A',
            accent: 'EF7A32',
            muted: '5E7486',
        },
        design: {
            visualDirection: 'Friendly teaching layouts with large examples, visible progression, and ample breathing room',
            imageDirection: 'Clear real-world examples and warm educational photography; avoid childish clip art',
            density: 'balanced',
            minimumBodyFontSize: 19,
            minimumTitleFontSize: 34,
        },
    },
];

function queryTokens(query: string): string[] {
    const normalized = query.toLowerCase();
    const latin = normalized.match(/[a-z0-9]+/g) ?? [];
    const cjk = normalized.match(/[\u3400-\u9fff]{2,}/g) ?? [];
    return [...latin, ...cjk];
}

function scoreDesign(profile: PresentationDesignProfile, query: string): number {
    const normalized = query.toLowerCase();
    const tokens = queryTokens(query);
    let score = 0;
    for (const keyword of profile.keywords) {
        const normalizedKeyword = keyword.toLowerCase();
        if (normalized.includes(normalizedKeyword)) score += normalizedKeyword.length > 2 ? 4 : 2;
        if (tokens.includes(normalizedKeyword)) score += 3;
    }
    if (normalized.includes(profile.name.toLowerCase()) || normalized.includes(profile.id)) score += 20;
    return score;
}

export function findPresentationDesigns(query = '', limit = 4): PresentationDesignProfile[] {
    if (!query.trim()) return PRESENTATION_DESIGNS.slice(0, limit);
    return PRESENTATION_DESIGNS.map((profile, index) => ({ profile, index, score: scoreDesign(profile, query) }))
        .sort((a, b) => b.score - a.score || a.index - b.index)
        .slice(0, limit)
        .map(result => result.profile);
}

export function getPresentationDesign(id: string): PresentationDesignProfile | undefined {
    return PRESENTATION_DESIGNS.find(profile => profile.id === id);
}
