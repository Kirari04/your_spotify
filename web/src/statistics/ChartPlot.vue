<script setup lang="ts">
import {
  BarChart,
  LineChart,
  type BarSeriesOption,
  type LineSeriesOption,
} from "echarts/charts";
import {
  GridComponent,
  TooltipComponent,
  type GridComponentOption,
  type TooltipComponentOption,
} from "echarts/components";
import { use, type ComposeOption } from "echarts/core";
import { SVGRenderer } from "echarts/renderers";
import { computed, ref, useId, watch } from "vue";
import VChart from "vue-echarts";

import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import {
  dateLabel,
  formatDuration,
  formatPlays,
  metricValue,
  timelineScale,
  type Bucket,
  type Point,
} from "./model";

use([SVGRenderer, GridComponent, TooltipComponent, LineChart, BarChart]);

const props = defineProps<{
  points: Point[];
  bucket: Bucket;
  locale?: string;
  metric: RankingMetric;
  bars?: boolean;
}>();

const chart = ref<InstanceType<typeof VChart>>();
const index = ref<number>();
const instructions = useId();
const renderer = { renderer: "svg" } as const;
const isTime = computed(() => props.metric === RankingMetric.DURATION);
const numbers = computed(() =>
  props.points.map((point) => Number(metricValue(point, props.metric))),
);
const scale = computed(() =>
  timelineScale(
    numbers.value.reduce((peak, value) => Math.max(peak, value), 0),
    props.metric,
  ),
);
const chartValues = computed(() =>
  numbers.value.map((value) => value / scale.value.divisor),
);
const axisFont = {
  color: "var(--muted)",
  fontFamily: '"Geist Mono", ui-monospace, monospace',
  fontSize: 11,
};
// ECharts derives hover colours by lightening the resting ones, which fails
// for CSS variables and leaves the series without paint. Each series states
// its hover style so the chart keeps its colours while the pointer moves.
const tint = "var(--tint)";
const line = { color: tint, width: 2 };
const area = { color: "var(--tint-bar)", opacity: 0.46 };
const dot = { color: tint, borderColor: "var(--bg)", borderWidth: 2 };
const bar = { color: tint };
const options = computed<
  ComposeOption<
    | GridComponentOption
    | TooltipComponentOption
    | LineSeriesOption
    | BarSeriesOption
  >
>(() => ({
  animation: false,
  grid: { top: 14, left: 47, bottom: 32, right: 27 },
  xAxis: {
    type: "category",
    boundaryGap: Boolean(props.bars),
    data: props.points.map((point) => point.date),
    axisLabel: {
      ...axisFont,
      hideOverlap: true,
      showMinLabel: true,
      showMaxLabel: props.points.length > 1 ? true : undefined,
      formatter: (value: string) =>
        dateLabel(value, props.bucket, props.locale, true),
    },
    axisLine: { lineStyle: { color: "var(--line)" } },
    axisTick: { show: false },
  },
  yAxis: {
    type: "value",
    min: 0,
    max: scale.value.max,
    interval: scale.value.interval,
    axisLabel: {
      ...axisFont,
      formatter: (value: number) =>
        `${numberFormat.value.format(value)}${scale.value.suffix}`,
    },
    splitLine: { lineStyle: { color: "var(--line)" } },
  },
  tooltip: {
    trigger: "axis",
    renderMode: "richText",
    confine: true,
    backgroundColor: "var(--surface)",
    borderColor: "var(--line)",
    textStyle: { color: "var(--text)", fontSize: 13 },
    axisPointer: { type: "line", lineStyle: { color: "var(--muted)" } },
    formatter: (items) =>
      showPoint((Array.isArray(items) ? items[0] : items)?.dataIndex),
  },
  series: props.bars
    ? [
        {
          type: "bar",
          data: chartValues.value,
          barMaxWidth: 42,
          itemStyle: bar,
          emphasis: { itemStyle: bar },
        },
      ]
    : [
        {
          type: "line",
          data: chartValues.value,
          showSymbol: false,
          symbol: "circle",
          symbolSize: 9,
          lineStyle: line,
          itemStyle: dot,
          areaStyle: area,
          emphasis: {
            scale: false,
            lineStyle: line,
            itemStyle: dot,
            areaStyle: area,
          },
        },
      ],
}));

const numberFormat = computed(
  () =>
    new Intl.NumberFormat(props.locale, {
      notation: "compact",
      maximumFractionDigits: 1,
    }),
);

function showPoint(position?: number) {
  if (position === undefined) return "";
  const point = props.points[position];
  if (!point) return "";
  const value = isTime.value
    ? formatDuration(point.durationMs, props.locale)
    : formatPlays(point.listens, props.locale);
  return `${dateLabel(point.date, props.bucket, props.locale)} · ${value}`;
}

function choose(position: number) {
  index.value = Math.max(0, Math.min(props.points.length - 1, position));
  chart.value?.dispatchAction({
    type: "showTip",
    seriesIndex: 0,
    dataIndex: index.value,
  });
}

function clear() {
  index.value = undefined;
  chart.value?.dispatchAction({ type: "hideTip" });
  chart.value?.dispatchAction({
    type: "updateAxisPointer",
    currTrigger: "leave",
  });
}

function move(event: KeyboardEvent) {
  const active = index.value ?? 0;
  switch (event.key) {
    case "ArrowLeft":
      choose(active - 1);
      break;
    case "ArrowRight":
      choose(active + 1);
      break;
    case "Home":
      choose(0);
      break;
    case "End":
      choose(props.points.length - 1);
      break;
    case "Escape":
      clear();
      break;
    default:
      return;
  }
  event.preventDefault();
}

watch(() => props.points, clear);
</script>

<template>
  <div
    class="stats-chart"
    tabindex="0"
    role="group"
    aria-label="Listening timeline"
    :aria-describedby="instructions"
    @focus="choose(0)"
    @blur="clear"
    @keydown="move">
    <span :id="instructions" class="stats-sr-only"
      >Use the left and right arrow keys to explore dates. A table with every
      date follows the chart.</span
    >
    <VChart
      class="stats-chart-plot"
      ref="chart"
      :option="options"
      :init-options="renderer"
      autoresize
      aria-hidden="true" />
    <span class="stats-sr-only" role="status">{{ showPoint(index) }}</span>
  </div>
</template>

<style scoped>
.stats-chart-plot {
  width: 100%;
  height: 100%;
}
</style>
