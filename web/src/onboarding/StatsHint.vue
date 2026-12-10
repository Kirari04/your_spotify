<script setup lang="ts">
import { mdiChartBar, mdiClose } from "@mdi/js";
import { computed, ref } from "vue";

import Icon from "../components/Icon.vue";
import {
  onboardingState,
  OnboardingStep,
  showsStatsHint,
  useFinishStep,
  useOnboarding,
} from "./onboarding";

/** A light pointer to the statistics for accounts that never imported. */
const props = defineProps<{ hasPlays: boolean }>();
const onboarding = useOnboarding();
const finish = useFinishStep();
const hidden = ref(false);
const visible = computed(
  () =>
    !hidden.value &&
    showsStatsHint(onboardingState(onboarding.data.value), props.hasPlays),
);

function done() {
  hidden.value = true;
  void finish.mutateAsync(OnboardingStep.STATS_HINT).catch(() => {
    // The hint returns on a later visit.
  });
}
</script>

<template>
  <aside v-if="visible" class="status-strip stats-hint" aria-label="Your stats">
    <Icon :path="mdiChartBar" :size="18" />
    <span
      >Your first plays are in. Charts and insights fill in as you listen.</span
    >
    <RouterLink to="/overview" class="stats-hint-link" @click="done"
      >See your stats</RouterLink
    >
    <button
      type="button"
      class="icon-button stats-hint-close"
      aria-label="Dismiss the stats suggestion"
      @click="done">
      <Icon :path="mdiClose" :size="18" />
    </button>
  </aside>
</template>

<style scoped>
.stats-hint {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 12px;
}
.stats-hint-link {
  font-weight: 600;
  text-underline-offset: 3px;
}
.stats-hint-close {
  margin-left: auto;
}
</style>
