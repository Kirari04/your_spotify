<script setup lang="ts">
import { computed, ref } from "vue";

import type { UpdatePreferencesRequest } from "../gen/yourspotify/v1/account_pb";
import {
  settingsError,
  useAccountPreferences,
  useSavePreferences,
} from "./account";
import { dateFormats, weekdays, zones } from "./options";

const { data, isPending, isError, refetch } = useAccountPreferences();
const save = useSavePreferences();
const preferences = computed(() => data.value?.preferences);
const timezone = computed(() => preferences.value?.timezone ?? "");
const dateFormat = computed(() => preferences.value?.dateFormat || "default");
const weekStart = computed(() => preferences.value?.weekStartsOn ?? 1);
const metric = computed(() => preferences.value?.metric || "number");
const metrics = [
  { value: "number", label: "Count" },
  { value: "duration", label: "Duration" },
];

const panel = ref<"timezone" | "dates" | "metric">();
function change(
  section: NonNullable<typeof panel.value>,
  patch: Partial<UpdatePreferencesRequest>,
) {
  panel.value = section;
  void save.mutateAsync(patch).catch(() => {});
}
function changeSelection(
  event: Event,
  previous: string | number,
  field: "timezone" | "dateFormat" | "weekStartsOn",
) {
  const select = event.target as HTMLSelectElement;
  const value = select.value;
  select.value = String(previous);
  change(
    field === "timezone" ? "timezone" : "dates",
    field === "weekStartsOn"
      ? { weekStartsOn: Number(value) }
      : { [field]: value },
  );
}
const error = computed(
  () =>
    save.error.value &&
    settingsError(
      save.error.value,
      "Could not save your preference. Try again.",
    ),
);
</script>

<template>
  <div v-if="isError && !data" class="settings-panel">
    <p class="settings-error" role="alert">
      Could not load your statistics preferences.
    </p>
    <button class="button" type="button" @click="refetch()">Try again</button>
  </div>
  <p v-else-if="isPending" class="settings-panel settings-status" role="status">
    Loading statistics preferences…
  </p>
  <div v-else class="settings-panels">
    <section class="settings-panel" aria-labelledby="timezone">
      <h2 id="timezone">Time zone</h2>
      <p class="settings-note">
        Sets the local time used to display listens and calculate date ranges.
      </p>
      <label class="settings-line">
        Time zone
        <select
          class="settings-control"
          :value="timezone"
          :disabled="save.isPending.value"
          @change="changeSelection($event, timezone, 'timezone')">
          <option value="">Default time zone</option>
          <option
            v-if="timezone && !zones.includes(timezone)"
            :value="timezone">
            {{ timezone }}
          </option>
          <option v-for="zone in zones" :key="zone" :value="zone">
            {{ zone }}
          </option>
        </select>
      </label>
      <p
        v-if="panel === 'timezone' && error"
        class="settings-error"
        role="alert">
        {{ error }}
      </p>
    </section>

    <section class="settings-panel" aria-labelledby="dates">
      <h2 id="dates">Dates</h2>
      <label class="settings-line">
        Date format
        <select
          class="settings-control"
          :value="dateFormat"
          :disabled="save.isPending.value"
          @change="changeSelection($event, dateFormat, 'dateFormat')">
          <option value="default">Follow browser</option>
          <option
            v-if="
              dateFormat !== 'default' &&
              !dateFormats.some(({ code }) => code === dateFormat)
            "
            :value="dateFormat">
            {{ dateFormat }}
          </option>
          <option
            v-for="{ name, code } in dateFormats"
            :key="code"
            :value="code">
            {{ name }}
          </option>
        </select>
      </label>
      <label class="settings-line">
        First day of the week
        <select
          class="settings-control"
          :value="weekStart"
          :disabled="save.isPending.value"
          @change="changeSelection($event, weekStart, 'weekStartsOn')">
          <option v-for="{ name, day } in weekdays" :key="day" :value="day">
            {{ name }}
          </option>
        </select>
      </label>
      <p v-if="panel === 'dates' && error" class="settings-error" role="alert">
        {{ error }}
      </p>
    </section>

    <section class="settings-panel" aria-labelledby="measurement">
      <h2 id="measurement">Stat measurement</h2>
      <p class="settings-note">
        Rank top tracks, artists, and albums by play count or total listening
        time.
      </p>
      <div class="settings-line">
        <span>Measure by</span>
        <div
          class="settings-segmented"
          role="group"
          aria-label="Stat measurement">
          <button
            v-for="option in metrics"
            :key="option.value"
            class="button"
            type="button"
            :aria-pressed="metric === option.value"
            :disabled="save.isPending.value"
            @click="
              metric !== option.value &&
              change('metric', { metric: option.value })
            ">
            {{ option.label }}
          </button>
        </div>
      </div>
      <p v-if="panel === 'metric' && error" class="settings-error" role="alert">
        {{ error }}
      </p>
    </section>

    <section class="settings-panel" aria-labelledby="removed-listens">
      <h2 id="removed-listens">Removed listens</h2>
      <p class="settings-note">
        Review removed plays and restore them to your listening history.
      </p>
      <RouterLink
        class="button"
        :to="{ name: 'history', query: { removed: '1', period: 'all' } }"
        >View removed listens</RouterLink
      >
    </section>
  </div>
</template>
