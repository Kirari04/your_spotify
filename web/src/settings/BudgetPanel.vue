<script setup lang="ts">
import { computed, ref, watch } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import {
  settingsError,
  useAdminSettings,
  useSaveAdminSettings,
} from "./account";

const { data, isPending, refetch } = useAdminSettings();
const save = useSaveAdminSettings();
const draft = ref<string | number>("");
const saved = computed(() => data.value?.settings?.spotifyDailyBudget);
watch(
  saved,
  (value, previous) => {
    if (String(draft.value) === String(previous ?? ""))
      draft.value = String(value ?? "");
  },
  { immediate: true },
);

const minimum = 500;
const maximum = 0xffffffff;
const parsed = computed(() => Number(draft.value));
const valid = computed(
  () =>
    Number.isInteger(parsed.value) &&
    parsed.value >= minimum &&
    parsed.value <= maximum,
);
const canSave = computed(
  () => valid.value && parsed.value !== saved.value && !save.isPending.value,
);
const status = ref("");
function editBudget() {
  status.value = "";
  save.reset();
}
async function saveBudget() {
  if (!canSave.value) return;
  status.value = "";
  try {
    await save.mutateAsync({ spotifyDailyBudget: parsed.value });
    draft.value = String(saved.value ?? "");
    status.value = "Daily request budget saved.";
  } catch {
    // The form shows the mutation error.
  }
}
</script>

<template>
  <section class="settings-panel" aria-labelledby="daily-budget">
    <h2 id="daily-budget">Daily request budget</h2>
    <p class="settings-note">
      Background imports and duplicate lookups pause when Spotify requests reach
      this budget. Polling still runs and counts toward the total.
    </p>

    <template v-if="isPending">
      <p class="sr-only" role="status">Loading request budget…</p>
      <div class="settings-form budget-form" aria-hidden="true">
        <span class="settings-field">
          <SkeletonBlock class="settings-skeleton-label" />
          <SkeletonBlock class="settings-skeleton-control" />
        </span>
        <SkeletonBlock class="settings-skeleton-button" />
      </div>
    </template>
    <template v-else-if="saved === undefined">
      <p class="settings-error" role="alert">
        Could not load the request budget.
      </p>
      <button class="button" type="button" @click="refetch()">Try again</button>
    </template>
    <template v-else>
      <form class="settings-form budget-form" @submit.prevent="saveBudget">
        <label class="settings-field">
          Requests per day
          <input
            v-model="draft"
            type="number"
            class="settings-control num"
            :min="minimum"
            :max="maximum"
            step="1"
            required
            :readonly="save.isPending.value"
            :aria-invalid="!valid || undefined"
            :aria-describedby="
              !valid
                ? 'budget-hint'
                : save.error.value
                  ? 'budget-error'
                  : undefined
            "
            @input="editBudget" />
        </label>
        <button type="submit" class="button primary" :aria-disabled="!canSave">
          <span class="stable-label">
            <span :aria-hidden="save.isPending.value">Save budget</span>
            <span :aria-hidden="!save.isPending.value">Saving…</span>
          </span>
        </button>
      </form>
      <p v-if="!valid" id="budget-hint" class="settings-status">
        Enter a whole number between 500 and 4,294,967,295.
      </p>
      <p
        v-if="save.error.value"
        id="budget-error"
        class="settings-error"
        role="alert">
        {{
          settingsError(
            save.error.value,
            "Could not save the request budget. Try again.",
          )
        }}
      </p>
      <p v-else-if="status" class="settings-status" role="status">
        {{ status }}
      </p>
    </template>
  </section>
</template>

<style scoped>
.budget-form {
  max-width: 23rem;
}
.budget-form .settings-skeleton-label {
  height: 14px;
  margin-block: 3px;
}
</style>
