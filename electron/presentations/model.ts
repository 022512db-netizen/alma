import type { SlideElement } from './schema';

export interface PresentationElementModelData {
    id: string;
    type: string;
    label: string;
    x: number;
    y: number;
    w: number;
    h: number;
    zIndex: number;
    parentElementId?: string;
    chartPoint?: {
        chartElementId: string;
        seriesIndex: number;
        pointIndex: number;
        seriesName: string;
        category: string;
        value: number;
        seriesColor?: string;
        pointColor?: string | null;
    };
}

function labelFor(element: SlideElement): string {
    if (element.type === 'text') return (element.text || element.runs?.map(run => run.text).join('') || 'Text').trim().slice(0, 80);
    if ('altText' in element) return element.altText.slice(0, 80);
    if (element.type === 'chart') return (element.title || `${element.chartType} chart`).slice(0, 80);
    if (element.type === 'table') return (element.rows[0]?.join(' · ') || 'Table').slice(0, 80);
    if (element.type === 'code') return `${element.language || 'Code'} block`;
    if (element.type === 'shape') return element.shape;
    return 'Element';
}

export function buildPresentationElementModels(elements: SlideElement[]): PresentationElementModelData[] {
    return elements.flatMap(element => {
        const parent: PresentationElementModelData = {
            id: element.id,
            type: element.type,
            label: labelFor(element),
            x: element.x,
            y: element.y,
            w: element.w,
            h: element.h,
            zIndex: element.zIndex,
        };
        if (element.type !== 'chart' || (element.chartType !== 'column' && element.chartType !== 'bar')) return [parent];

        const categoryCount = element.categories.length;
        const seriesCount = element.series.length;
        const allValues = element.series.flatMap(series => series.values);
        const minimumValue = element.valueAxisMin ?? Math.min(0, ...allValues);
        const maximumValue = element.valueAxisMax ?? Math.max(0, ...allValues) * 1.1;
        const valueRange = Math.max(0.0001, maximumValue - minimumValue);
        const fractionFor = (value: number) => (value - minimumValue) / valueRange;

        const points = element.series.flatMap((series, seriesIndex) =>
            element.categories.map((category, pointIndex): PresentationElementModelData => {
                const isColumn = element.chartType === 'column';
                const plotX = element.x + element.w * (isColumn ? 0.08 : 0.14);
                const plotY = element.y + element.h * 0.07;
                const plotW = element.w * (isColumn ? 0.88 : 0.8);
                const plotH = element.h * (isColumn ? 0.75 : 0.82);
                const groupSize = (isColumn ? plotW : plotH) / categoryCount;
                const pointSize = (groupSize * 0.76) / seriesCount;
                const groupOffset = groupSize * 0.12 + seriesIndex * pointSize;
                const baseline = fractionFor(0);
                const pointFraction = fractionFor(series.values[pointIndex]);
                const valueStart = Math.min(baseline, pointFraction);
                const valueSize = Math.max(0.015, Math.abs(pointFraction - baseline));
                const pointId = `${element.id}::series-${seriesIndex}::point-${pointIndex}`;
                return {
                    id: pointId,
                    type: 'chart-point',
                    label: `${series.name} · ${category}: ${series.values[pointIndex]}`,
                    x: isColumn ? plotX + pointIndex * groupSize + groupOffset : plotX + plotW * valueStart,
                    y: isColumn ? plotY + plotH * (1 - Math.max(baseline, pointFraction)) : plotY + pointIndex * groupSize + groupOffset,
                    w: isColumn ? pointSize : plotW * valueSize,
                    h: isColumn ? plotH * valueSize : pointSize,
                    zIndex: element.zIndex + 0.5,
                    parentElementId: element.id,
                    chartPoint: {
                        chartElementId: element.id,
                        seriesIndex,
                        pointIndex,
                        seriesName: series.name,
                        category,
                        value: series.values[pointIndex],
                        seriesColor: series.color,
                        pointColor: series.pointColors?.[pointIndex],
                    },
                };
            })
        );
        return [parent, ...points];
    });
}
