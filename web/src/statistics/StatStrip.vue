<script setup lang="ts">
defineProps<{
  stats: { label: string; value: string; note?: string; delta?: number }[];
  locale?: string;
  busy?: boolean;
}>();
</script>

<template>
  <dl class="stats-strip stats-busy" :aria-busy="busy || undefined">
    <div v-for="stat in stats" :key="stat.label">
      <dt class="label">{{ stat.label }}</dt>
      <dd class="num stats-stat-value">{{ stat.value }}</dd>
      <dd v-if="stat.note || stat.delta !== undefined" class="stats-note">
        <span
          v-if="stat.delta !== undefined"
          class="num"
          :class="{ up: stat.delta > 0, down: stat.delta < 0 }">
          {{
            new Intl.NumberFormat(locale, {
              style: "percent",
              signDisplay: "exceptZero",
              maximumFractionDigits: 1,
            }).format(stat.delta)
          }}
        </span>
        {{ stat.note }}
      </dd>
    </div>
  </dl>
</template>
