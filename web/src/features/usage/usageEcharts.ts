import * as echarts from 'echarts/core';
import { BarChart, LineChart, PieChart } from 'echarts/charts';
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { EChartsCoreOption } from 'echarts/core';
import { readCssVar } from '../../utils/cssVar';

export { readCssVar };

let registered = false;

export function ensureUsageEcharts(): void {
  if (registered) return;
  echarts.use([BarChart, LineChart, PieChart, GridComponent, TooltipComponent, LegendComponent, CanvasRenderer]);
  registered = true;
}

export function usageChartPalette() {
  return {
    accent: readCssVar('--nt-accent', 'currentColor'),
    positive: readCssVar('--nt-success', 'currentColor'),
    negative: readCssVar('--nt-danger', 'currentColor'),
    text: readCssVar('--nt-text-2', 'currentColor'),
    heading: readCssVar('--nt-text-0', 'currentColor'),
    border: readCssVar('--nt-border-1', 'transparent'),
    surface: readCssVar('--nt-bg-0', 'transparent'),
    /** 分类色板：基于 --nt-* 语义令牌，随主题与皮肤自动协调。 */
    series: [
      readCssVar('--nt-accent', 'currentColor'),
      readCssVar('--nt-ai', 'currentColor'),
      readCssVar('--nt-warn', 'currentColor'),
      readCssVar('--nt-success', 'currentColor'),
      readCssVar('--nt-danger', 'currentColor'),
      readCssVar('--nt-info', 'currentColor'),
    ],
  };
}

export function baseChartOption(partial: EChartsCoreOption = {}): EChartsCoreOption {
  const palette = usageChartPalette();
  return {
    textStyle: { color: palette.text, fontFamily: 'inherit' },
    grid: { left: 48, right: 16, top: 40, bottom: 28 },
    tooltip: { trigger: 'axis' },
    ...partial,
  };
}

export { echarts };
