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
const hours = computed(
  () => isTime.value && numbers.value.some((value) => value > 7_200_000),
);
const options = computed<
  ComposeOption<
    | GridComponentOption
    | TooltipComponentOption
    | LineSeriesOption
    | BarSeriesOption
  >
>(() => ({
  animation: false,
  grid: { top: 14, left: 47, bottom: 32, right: 20 },
  xAxis: {
    type: "category",
    boundaryGap: Boolean(props.bars) || props.points.length === 1,
    data: props.points.map((point) => point.date),
    axisLabel: {
      color: "var(--muted)",
      hideOverlap: true,
      formatter: (value: string) =>
        dateLabel(value, props.bucket, props.locale, true),
    },
    axisLine: { lineStyle: { color: "var(--line)" } },
    axisTick: { show: false },
  },
  yAxis: {
    type: "value",
    minInterval: isTime.value ? (hours.value ? 3_600_000 : 60_000) : 1,
    axisLabel: {
      color: "var(--muted)",
      formatter: (value: number) => {
        if (!isTime.value) return numberFormat.value.format(value);
        return hours.value
          ? `${numberFormat.value.format(value / 3_600_000)}h`
          : `${numberFormat.value.format(value / 60_000)}m`;
      },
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
          data: numbers.value,
          barMaxWidth: 42,
          itemStyle: { color: "var(--tint)" },
        },
      ]
    : [
        {
          type: "line",
          data: numbers.value,
          showSymbol: props.points.length === 1,
          symbolSize: 7,
          lineStyle: { color: "var(--tint)", width: 2 },
          itemStyle: { color: "var(--tint)" },
          areaStyle: { color: "var(--tint-bar)", opacity: 0.46 },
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
      >Use the left and right arrow keys to explore dates, or open the data
      table below.</span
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
