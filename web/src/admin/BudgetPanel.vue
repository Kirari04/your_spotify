<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import {
  settingsError,
  useAdminSettings,
  useSaveAdminSettings,
} from "../settings/account";
import { budgetLimits, type BudgetField } from "./budget";

const { data, isPending, refetch } = useAdminSettings();
const save = useSaveAdminSettings();
const saved = computed(() => data.value?.settings);
const draft = reactive<Record<BudgetField, string>>({
  spotifyHourlyBudget: "",
  spotifyDailyBudget: "",
});
for (const field of budgetLimits)
  watch(
    () => saved.value?.[field.key],
    (value, previous) => {
      // Keep an unsaved edit when the settings refresh.
      if (draft[field.key] === String(previous ?? ""))
        draft[field.key] = String(value ?? "");
    },
    { immediate: true },
  );

const maximum = 0xffffffff;
const parsed = (field: BudgetField) => Number(draft[field]);
const fieldValid = (field: (typeof budgetLimits)[number]) =>
  Number.isInteger(parsed(field.key)) &&
  parsed(field.key) >= field.minimum &&
  parsed(field.key) <= maximum;
const valid = computed(() => budgetLimits.every(fieldValid));
const changes = computed(() =>
  Object.fromEntries(
    budgetLimits
      .filter(({ key }) => parsed(key) !== saved.value?.[key])
      .map(({ key }) => [key, parsed(key)]),
  ),
);
const canSave = computed(
  () =>
    valid.value &&
    Object.keys(changes.value).length > 0 &&
    !save.isPending.value,
);
const hourlyExceedsDaily = computed(
  () =>
    valid.value && parsed("spotifyHourlyBudget") > parsed("spotifyDailyBudget"),
);
const status = ref("");
function edit() {
  status.value = "";
  save.reset();
}
async function saveLimits() {
  if (!canSave.value) return;
  status.value = "";
  try {
    await save.mutateAsync(changes.value);
    for (const { key } of budgetLimits)
      draft[key] = String(saved.value?.[key] ?? "");
    status.value = "Request limits saved.";
  } catch {
    // The form shows the mutation error.
  }
}
function describedBy(field: (typeof budgetLimits)[number]) {
  const ids = [`${field.key}-help`];
  if (!fieldValid(field)) ids.push(`${field.key}-hint`);
  else if (save.error.value) ids.push("budget-error");
  return ids.join(" ");
}
</script>

<template>
  <section class="settings-panel" aria-labelledby="request-limits">
    <h2 id="request-limits">Background request limits</h2>
    <p class="settings-note">
      History imports, duplicate lookups and catalog details pause here, on this
      instance, when Spotify requests from every source reach either limit.
      Playback polling and sign-in are never paused by these limits, so they
      keep working while background work waits. Paused work resumes on its own.
    </p>
    <p class="settings-note">
      Spotify does not publish its limits, so the defaults are cautious guesses
      and no value guarantees avoiding a Spotify block. Higher limits finish
      imports sooner and make a long block more likely.
    </p>

    <template v-if="isPending">
      <p class="sr-only" role="status">Loading request limits…</p>
      <div class="settings-form budget-form" aria-hidden="true">
        <span v-for="field in 2" :key="field" class="settings-field">
          <SkeletonBlock class="settings-skeleton-label" />
          <SkeletonBlock class="settings-skeleton-control" />
        </span>
        <SkeletonBlock class="settings-skeleton-button" />
      </div>
    </template>
    <template v-else-if="saved === undefined">
      <p class="settings-error" role="alert">
        Could not load the request limits.
      </p>
      <button class="button" type="button" @click="refetch()">Try again</button>
    </template>
    <template v-else>
      <form class="budget-form" @submit.prevent="saveLimits">
        <div
          v-for="field in budgetLimits"
          :key="field.key"
          class="budget-field">
          <label class="settings-field">
            {{ field.label }}
            <input
              v-model="draft[field.key]"
              type="number"
              class="settings-control num"
              :min="field.minimum"
              :max="maximum"
              step="1"
              required
              :readonly="save.isPending.value"
              :aria-invalid="!fieldValid(field) || undefined"
              :aria-describedby="describedBy(field)"
              @input="edit" />
          </label>
          <p :id="`${field.key}-help`" class="settings-note">
            {{ field.help }} Default {{ field.fallback.toLocaleString() }}.
          </p>
          <p
            v-if="!fieldValid(field)"
            :id="`${field.key}-hint`"
            class="settings-status">
            Enter a whole number between
            {{ field.minimum.toLocaleString() }} and 4,294,967,295.
          </p>
        </div>
        <button type="submit" class="button primary" :aria-disabled="!canSave">
          <span class="stable-label">
            <span :aria-hidden="save.isPending.value">Save limits</span>
            <span :aria-hidden="!save.isPending.value">Saving…</span>
          </span>
        </button>
      </form>
      <p v-if="hourlyExceedsDaily" class="settings-status">
        The hourly limit is above the daily limit, so only the daily limit
        applies.
      </p>
      <p
        v-if="save.error.value"
        id="budget-error"
        class="settings-error"
        role="alert">
        {{
          settingsError(
            save.error.value,
            "Could not save the request limits. Try again.",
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
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr));
  align-items: start;
  gap: 12px 20px;
  max-width: 44rem;
}
.budget-form .button {
  justify-self: start;
  grid-column: 1 / -1;
}
.budget-field .settings-note,
.budget-field .settings-status {
  margin: 6px 0 0;
}
.budget-form .settings-skeleton-label {
  height: 14px;
  margin-block: 3px;
}
</style>
