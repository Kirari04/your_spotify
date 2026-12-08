<script setup lang="ts">
import type { LocationQueryRaw } from "vue-router";

import type { ListeningPhase } from "../gen/yourspotify/v1/insights_pb";
import { itemLocation, type Catalog } from "../statistics/model";
import InsightChart from "./InsightChart.vue";
import { phaseLabel } from "./model";

defineProps<{
  phases: ListeningPhase[];
  kind: Catalog;
  query?: LocationQueryRaw;
  locale?: string;
  empty: string;
}>();
</script>

<template>
  <p v-if="!phases.length" class="stats-message">{{ empty }}</p>
  <ol v-else class="insight-list">
    <li
      v-for="(phase, index) in phases"
      :key="`${phase.item?.id}:${phase.startDate}:${index}`">
      <RouterLink
        v-if="phase.item?.id"
        :to="itemLocation(kind, phase.item.id, query)"
        >{{ phase.item.name || phase.item.id }}</RouterLink
      >
      <strong v-else>{{
        phase.item?.name || `Unknown ${kind.singular.toLowerCase()}`
      }}</strong>
      <p class="insight-note">{{ phaseLabel(phase, locale) }}</p>
      <details v-if="phase.weeklyListens.length" class="insight-data">
        <summary>
          Weekly plays for {{ phase.item?.name || kind.singular.toLowerCase() }}
        </summary>
        <InsightChart
          :labels="phase.weeklyListens.map((_, week) => `Week ${week + 1}`)"
          :series="[{ label: 'Plays', values: phase.weeklyListens }]"
          :locale="locale" />
      </details>
    </li>
  </ol>
</template>
