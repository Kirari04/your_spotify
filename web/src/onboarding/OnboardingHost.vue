<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import GettingStartedDialog from "./GettingStartedDialog.vue";
import HistoryReadyDialog from "./HistoryReadyDialog.vue";
import {
  automaticPrompt,
  endTour,
  onboardingState,
  OnboardingStep,
  promptEligible,
  replay,
  startTour,
  touring,
  useFinishStep,
  useOnboarding,
  type Prompt,
} from "./onboarding";
import StatsTour from "./StatsTour.vue";

defineProps<{ user: SessionUser }>();
const route = useRoute();
const router = useRouter();
const onboarding = useOnboarding();
const state = computed(() => onboardingState(onboarding.data.value));
const finish = useFinishStep();

/** The automatic prompt on screen. */
const open = ref<Prompt>();
/**
 * One automatic prompt opens per visit to a page. A prompt that could not be
 * saved as finished returns on a later visit.
 */
const closedThisVisit = ref(false);
/** Prompts whose finish is being saved. */
const finishing = ref(new Set<Prompt>());
const place = computed(() => ({
  name: route.name ? String(route.name) : undefined,
  tab: route.params.tab ? String(route.params.tab) : undefined,
  shared: Boolean(route.meta.sharedStatistics),
}));
const visit = computed(
  () => `${place.value.name ?? ""}/${place.value.tab ?? ""}`,
);

function update() {
  // Leaving the page a prompt belongs to closes it without finishing it.
  if (
    open.value &&
    !promptEligible(open.value, state.value, place.value, finishing.value)
  )
    open.value = undefined;
  if (open.value || closedThisVisit.value || replay.value || touring.value)
    return;
  open.value = automaticPrompt(state.value, place.value, finishing.value);
}
watch(visit, () => {
  closedThisVisit.value = false;
  if (touring.value && route.name !== "overview") endTour();
  // A replay belongs to the page it opened on.
  replay.value = undefined;
});
watch([state, place, replay, touring, closedThisVisit, finishing], update, {
  immediate: true,
});

watch(
  () => route.path,
  () => {
    if (onboarding.isStale.value) void onboarding.refetch();
  },
);

function closeAutomatic() {
  const prompt = open.value;
  if (!prompt) return;
  closedThisVisit.value = true;
  finishing.value = new Set([...finishing.value, prompt]);
  open.value = undefined;
  void finish
    .mutateAsync(
      prompt === "getting-started"
        ? OnboardingStep.GETTING_STARTED
        : OnboardingStep.HISTORY_READY,
    )
    .catch(() => {
      // The prompt returns on a later visit.
    })
    .finally(() => {
      finishing.value = new Set(
        [...finishing.value].filter((item) => item !== prompt),
      );
    });
}

async function explore() {
  if (open.value === "history-ready") closeAutomatic();
  replay.value = undefined;
  await router.push({ name: "overview", query: { period: "all" } });
  if (route.name === "overview") startTour();
}

const showing = computed(() => {
  if (replay.value === "getting-started") return "getting-started";
  if (replay.value === "history-ready" && state.value?.historyReady)
    return "history-ready";
  return open.value;
});
const replaying = computed(() => Boolean(replay.value));

function close() {
  if (replay.value) replay.value = undefined;
  else closeAutomatic();
}

onUnmounted(() => {
  replay.value = undefined;
  endTour();
});
</script>

<template>
  <GettingStartedDialog
    v-if="showing === 'getting-started'"
    :replaying="replaying"
    @close="close" />
  <HistoryReadyDialog
    v-else-if="showing === 'history-ready'"
    :user="user"
    :ready="state?.historyReady"
    @close="close"
    @explore="explore" />
  <StatsTour v-if="touring && route.name === 'overview'" />
</template>
