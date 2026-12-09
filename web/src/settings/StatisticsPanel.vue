<script setup lang="ts">
import { Code, ConnectError } from "@connectrpc/connect";
import { computed, ref } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import type { UpdatePreferencesRequest } from "../gen/yourspotify/v1/account_pb";
import { preferredSpan, windows } from "../history/period";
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

const defaultPeriod = computed(() =>
  preferredSpan(preferences.value?.statsPeriod),
);
const topItems = computed(() => preferences.value?.topItems || 10);
const groupHistory = computed(() => preferences.value?.groupHistory ?? true);
const periodChoices = [
  ...windows.map((option) => ({ value: option.id, label: option.name })),
  { value: "all", label: "All time" },
];
const topChoices = Array.from({ length: 46 }, (_, index) => index + 5);

type SelectPreference =
  | "timezone"
  | "dateFormat"
  | "weekStartsOn"
  | "statsPeriod"
  | "topItems";
const changed = ref<SelectPreference | "metric" | "groupHistory">();
function change(
  field: NonNullable<typeof changed.value>,
  patch: Partial<UpdatePreferencesRequest>,
) {
  if (save.isPending.value) return;
  changed.value = field;
  void save.mutateAsync(patch).catch(() => {});
}
function changeSelection(
  event: Event,
  previous: string | number,
  field: SelectPreference,
) {
  const select = event.target as HTMLSelectElement;
  const value = select.value;
  select.value = String(previous);
  if (value === String(previous)) return;
  change(
    field,
    field === "weekStartsOn" || field === "topItems"
      ? { [field]: Number(value) }
      : { [field]: value },
  );
}
const sections = {
  timezone: ["timezone"],
  dates: ["dateFormat", "weekStartsOn"],
  measurement: ["metric"],
  display: ["statsPeriod", "topItems", "groupHistory"],
} as const;
function saving(section: keyof typeof sections) {
  return (
    save.isPending.value &&
    (sections[section] as readonly string[]).includes(changed.value ?? "")
  );
}
const skeletonLines = [1, 2, 1, 3, 0];
const error = computed(
  () =>
    save.error.value &&
    settingsError(
      save.error.value,
      "Could not save your preference. Try again.",
    ),
);
const invalidPreference = computed(
  () =>
    save.error.value &&
    ConnectError.from(save.error.value).code === Code.InvalidArgument,
);
</script>

<template>
  <div v-if="isError && !data" class="settings-panel">
    <p class="settings-error" role="alert">
      Could not load your statistics preferences.
    </p>
    <button class="button" type="button" @click="refetch()">Try again</button>
  </div>
  <div v-else-if="isPending" class="settings-panels">
    <div
      v-for="(lines, panel) in skeletonLines"
      :key="panel"
      class="settings-panel"
      aria-hidden="true">
      <SkeletonBlock class="settings-skeleton-heading" />
      <SkeletonBlock v-if="lines < 2" class="settings-skeleton-note" />
      <div v-for="line in lines" :key="line" class="settings-skeleton-line">
        <SkeletonBlock class="settings-skeleton-label" />
        <SkeletonBlock class="settings-skeleton-control" />
      </div>
      <SkeletonBlock v-if="!lines" class="settings-skeleton-button" />
    </div>
    <p class="sr-only" role="status">Loading statistics preferences…</p>
  </div>
  <div v-else class="settings-panels">
    <section
      class="settings-panel"
      aria-labelledby="timezone"
      :aria-busy="saving('timezone')">
      <h2 id="timezone">Time zone</h2>
      <p class="settings-note">
        Sets the local time used to display listens and calculate date ranges.
      </p>
      <label class="settings-line">
        Time zone
        <select
          class="settings-control"
          :value="timezone"
          :aria-disabled="save.isPending.value"
          :aria-invalid="
            changed === 'timezone' && invalidPreference ? true : undefined
          "
          :aria-describedby="
            changed === 'timezone' && error ? 'timezone-error' : undefined
          "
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
        v-if="changed === 'timezone' && error"
        id="timezone-error"
        class="settings-error"
        role="alert">
        {{ error }}
      </p>
    </section>

    <section
      class="settings-panel"
      aria-labelledby="dates"
      :aria-busy="saving('dates')">
      <h2 id="dates">Dates</h2>
      <label class="settings-line">
        Date format
        <select
          class="settings-control"
          :value="dateFormat"
          :aria-disabled="save.isPending.value"
          :aria-invalid="
            changed === 'dateFormat' && invalidPreference ? true : undefined
          "
          :aria-describedby="
            changed === 'dateFormat' && error ? 'dates-error' : undefined
          "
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
          :aria-disabled="save.isPending.value"
          :aria-invalid="
            changed === 'weekStartsOn' && invalidPreference ? true : undefined
          "
          :aria-describedby="
            changed === 'weekStartsOn' && error ? 'dates-error' : undefined
          "
          @change="changeSelection($event, weekStart, 'weekStartsOn')">
          <option v-for="{ name, day } in weekdays" :key="day" :value="day">
            {{ name }}
          </option>
        </select>
      </label>
      <p
        v-if="(changed === 'dateFormat' || changed === 'weekStartsOn') && error"
        id="dates-error"
        class="settings-error"
        role="alert">
        {{ error }}
      </p>
    </section>

    <section
      class="settings-panel"
      aria-labelledby="measurement"
      :aria-busy="saving('measurement')">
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
          aria-label="Stat measurement"
          :aria-describedby="
            changed === 'metric' && error ? 'metric-error' : undefined
          ">
          <button
            v-for="option in metrics"
            :key="option.value"
            class="button"
            type="button"
            :aria-pressed="metric === option.value"
            :aria-disabled="save.isPending.value"
            @click="
              metric !== option.value &&
              change('metric', { metric: option.value })
            ">
            {{ option.label }}
          </button>
        </div>
      </div>
      <p
        v-if="changed === 'metric' && error"
        id="metric-error"
        class="settings-error"
        role="alert">
        {{ error }}
      </p>
    </section>

    <section
      class="settings-panel"
      aria-labelledby="statistics-display"
      :aria-busy="saving('display')">
      <h2 id="statistics-display">Statistics display</h2>
      <label class="settings-line">
        Default statistics period
        <select
          class="settings-control"
          :value="defaultPeriod"
          :aria-disabled="save.isPending.value"
          :aria-describedby="
            changed === 'statsPeriod' && error ? 'display-error' : undefined
          "
          @change="changeSelection($event, defaultPeriod, 'statsPeriod')">
          <option
            v-for="choice in periodChoices"
            :key="choice.value"
            :value="choice.value">
            {{ choice.label }}
          </option>
        </select>
      </label>
      <label class="settings-line">
        Items in summary rankings
        <select
          class="settings-control"
          :value="topItems"
          :aria-disabled="save.isPending.value"
          :aria-describedby="
            changed === 'topItems' && error ? 'display-error' : undefined
          "
          @change="changeSelection($event, topItems, 'topItems')">
          <option v-if="!topChoices.includes(topItems)" :value="topItems">
            {{ topItems }}
          </option>
          <option v-for="count in topChoices" :key="count" :value="count">
            {{ count }}
          </option>
        </select>
      </label>
      <div class="settings-line">
        <span>Group history by day</span>
        <button
          class="button group-switch"
          type="button"
          role="switch"
          aria-label="Group history by day"
          :aria-checked="groupHistory"
          :aria-disabled="save.isPending.value"
          :aria-describedby="
            changed === 'groupHistory' && error ? 'display-error' : undefined
          "
          @click="change('groupHistory', { groupHistory: !groupHistory })">
          {{ groupHistory ? "On" : "Off" }}
        </button>
      </div>
      <p
        v-if="
          (changed === 'statsPeriod' ||
            changed === 'topItems' ||
            changed === 'groupHistory') &&
          error
        "
        id="display-error"
        class="settings-error"
        role="alert">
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

<style scoped>
.group-switch {
  min-width: 4rem;
}
</style>
