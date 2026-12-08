<script setup lang="ts">
import PeriodSelector from "../history/PeriodSelector.vue";
import type { useStatistics } from "./queries";

defineProps<{ context: ReturnType<typeof useStatistics> }>();
</script>

<template>
  <PeriodSelector
    :model-value="context.period.value"
    :now="context.now.value"
    :zone="context.zone.value"
    :week-starts-on="context.weekStartsOn.value"
    :locale="context.locale.value"
    @update:model-value="context.changePeriod" />
</template>
