<script setup lang="ts">
const versions = [
  { id: 'upstream', label: 'Upstream 1.20.0' },
  { id: 'rewrite', label: 'Rewrite 2.0.0' },
] as const

const metrics = [
  { label: 'Average RAM working set', unit: 'MiB', upstream: 473.9, rewrite: 49.5 },
  { label: 'Average CPU usage', unit: 'millicores', upstream: 8.6, rewrite: 8.3 },
  { label: 'Active database files', unit: 'MiB', upstream: 557, rewrite: 116 },
]
</script>

<template>
  <div class="resource-usage-charts">
    <figure v-for="metric in metrics" :key="metric.label" class="resource-chart">
      <figcaption>{{ metric.label }}</figcaption>
      <div v-for="version in versions" :key="version.id" class="reading" :class="version.id">
        <div class="reading-label">
          <span>{{ version.label }}</span>
          <strong>{{ metric[version.id] }} {{ metric.unit }}</strong>
        </div>
        <div class="track" aria-hidden="true">
          <div class="bar" :style="{ width: `${metric[version.id] / Math.max(metric.upstream, metric.rewrite) * 100}%` }" />
        </div>
      </div>
    </figure>
  </div>
</template>

<style scoped>
.resource-usage-charts {
  display: grid;
  gap: 12px;
  margin: 20px 0;
}

.resource-chart {
  margin: 0;
  padding: 14px 16px 16px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 12px;
  background: var(--vp-c-bg-soft);
}

figcaption {
  font-weight: 650;
}

.reading {
  margin-top: 8px;
}

.reading-label {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  column-gap: 12px;
  color: var(--vp-c-text-2);
  font-size: 0.875rem;
}

.reading-label strong {
  color: var(--vp-c-text-1);
  font-variant-numeric: tabular-nums;
}

.track {
  height: 8px;
  border-radius: 4px;
  background: var(--vp-c-default-soft);
}

.bar {
  height: 100%;
  border-radius: inherit;
  background: var(--vp-c-text-2);
}

.rewrite .bar {
  background: var(--vp-c-brand-1);
}
</style>
