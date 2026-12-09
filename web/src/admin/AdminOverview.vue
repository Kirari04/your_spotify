<script setup lang="ts">
import { computed } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import {
  settingsError,
  useAdminSettings,
  useAdminUsers,
} from "../settings/account";
import StatStrip from "../statistics/StatStrip.vue";
import { appVersion } from "../version";
import { localPause } from "./budget";
import {
  useISRCStatus,
  useInstanceStatus,
  useSpotifyUsage,
  useUpdateStatus,
  utcDate,
} from "./maintenance";
import { formatBytes, importQueue, lookupLabel, usedPercent } from "./sections";
import { updateNote } from "./update";

import "../statistics/styles.css";

const users = useAdminUsers();
const instance = useInstanceStatus();
const usage = useSpotifyUsage();
const isrc = useISRCStatus();
const settings = useAdminSettings();
const { state: update } = useUpdateStatus();
const available = computed(() =>
  update.value?.kind === "available" ? update.value : undefined,
);

const accounts = computed(() => users.data.value?.users);
const admins = computed(
  () => accounts.value?.filter(({ admin }) => admin).length ?? 0,
);
const reconnect = computed(
  () =>
    accounts.value?.filter((account) => account.spotifyReauthRequired).length ??
    0,
);
const stats = computed(() => {
  const status = instance.data.value;
  return [
    {
      label: "Accounts",
      value: accounts.value ? accounts.value.length.toLocaleString() : "–",
      note: accounts.value
        ? `${admins.value.toLocaleString()} ${admins.value === 1 ? "admin" : "admins"}`
        : undefined,
    },
    {
      label: "Stored listens",
      value: status ? status.listens.toLocaleString() : "–",
      note: status ? "Every account" : undefined,
    },
    {
      label: "Database",
      value: status ? formatBytes(status.databaseBytes) : "–",
      note: status ? "SQLite file and log" : undefined,
    },
    {
      label: "Version",
      value: appVersion || "–",
      note: updateNote(update.value),
    },
  ];
});

const budget = computed(() => usage.data.value?.budget);
const paused = computed(() => localPause(budget.value));
const verdict = computed(() => {
  const current = usage.data.value;
  if (!current) return "";
  if (current.block)
    return `Blocked by Spotify until around ${utcDate(current.block.until)} UTC.`;
  if (paused.value)
    return `Background work is paused at the ${paused.value} limit until around ${utcDate(budget.value?.resumesAt)} UTC.`;
  if (current.lastDay?.rateLimited)
    return `${current.lastDay.rateLimited.toLocaleString()} rate-limited requests in the last 24 hours.`;
  return "No blocks or rate limits in the last 24 hours.";
});

const queue = computed(() =>
  instance.data.value ? importQueue(instance.data.value.imports) : undefined,
);
const importSummary = computed(() => {
  const current = queue.value;
  if (!current) return "";
  const parts = [];
  if (current.active)
    parts.push(`${current.active.toLocaleString()} queued or running`);
  if (current.failed) parts.push(`${current.failed.toLocaleString()} failed`);
  return parts.length ? parts.join(" · ") : "Nothing waiting";
});
const genres = computed(() => {
  const status = instance.data.value;
  if (!status) return "";
  if (!status.musicbrainzEnabled) return "Turned off";
  return `${status.musicbrainzChecked.toLocaleString()} of ${status.artists.toLocaleString()} artists checked`;
});
const lookup = computed(() => {
  const status = isrc.data.value;
  if (!status) return "";
  if (!status.lookupAvailable) return "Unavailable";
  return lookupLabel(status.lookupState, status.remaining);
});
const onOff = (value?: boolean) => (value ? "On" : "Off");
</script>

<template>
  <StatStrip
    class="overview-strip"
    :stats="stats"
    :busy="users.isPending.value || instance.isPending.value" />
  <p v-if="instance.isError.value" class="settings-error overview-error">
    {{
      settingsError(instance.error.value, "Could not load the instance status.")
    }}
    <button type="button" class="button" @click="instance.refetch()">
      Try again
    </button>
  </p>

  <p v-if="available" class="overview-update" role="status">
    <span
      >Version {{ available.version }} is available. This instance runs
      {{ appVersion }}.</span
    >
    <a
      class="button"
      :href="available.url"
      target="_blank"
      rel="noopener noreferrer"
      >See what's new</a
    >
  </p>

  <div class="settings-panels">
    <section class="settings-panel" aria-labelledby="overview-spotify">
      <h2 id="overview-spotify">Spotify requests</h2>
      <template v-if="usage.data.value">
        <p
          class="settings-note"
          :class="{ 'settings-danger': usage.data.value.block }">
          {{ verdict }}
        </p>
        <template v-if="budget">
          <div class="overview-meter">
            <span>Rolling hour</span>
            <span class="num"
              >{{ budget.hourlyUsed.toLocaleString() }} /
              {{ budget.hourlyLimit.toLocaleString() }}</span
            >
          </div>
          <progress
            class="settings-progress"
            aria-label="Hourly request limit used"
            :value="usedPercent(budget.hourlyUsed, budget.hourlyLimit)"
            max="100" />
          <div class="overview-meter">
            <span>Last 24 hours</span>
            <span class="num"
              >{{ budget.used.toLocaleString() }} /
              {{ budget.dailyLimit.toLocaleString() }}</span
            >
          </div>
          <progress
            class="settings-progress"
            aria-label="Daily request limit used"
            :value="usedPercent(budget.used, budget.dailyLimit)"
            max="100" />
        </template>
      </template>
      <div v-else-if="usage.isPending.value" aria-hidden="true">
        <SkeletonBlock class="settings-skeleton-note" />
        <SkeletonBlock class="overview-skeleton-meter" />
        <SkeletonBlock class="overview-skeleton-meter" />
      </div>
      <p v-else class="settings-error" role="alert">
        {{ settingsError(usage.error.value, "Could not load request use.") }}
      </p>
      <RouterLink class="button overview-link" to="/admin/spotify"
        >Open Spotify &amp; limits</RouterLink
      >
    </section>

    <section class="settings-panel" aria-labelledby="overview-work">
      <h2 id="overview-work">Background work</h2>
      <dl class="overview-list">
        <div class="settings-line">
          <dt>History imports</dt>
          <dd>
            <SkeletonBlock
              v-if="instance.isPending.value"
              class="overview-skeleton-value" />
            <template v-else>{{ importSummary || "–" }}</template>
          </dd>
        </div>
        <div class="settings-line">
          <dt>Duplicate lookup</dt>
          <dd>
            <SkeletonBlock
              v-if="isrc.isPending.value"
              class="overview-skeleton-value" />
            <template v-else>{{ lookup || "–" }}</template>
          </dd>
        </div>
        <div class="settings-line">
          <dt>Genre lookups (MusicBrainz)</dt>
          <dd>
            <SkeletonBlock
              v-if="instance.isPending.value"
              class="overview-skeleton-value" />
            <template v-else>{{ genres || "–" }}</template>
          </dd>
        </div>
      </dl>
      <RouterLink class="button overview-link" to="/admin/data"
        >Open Data &amp; maintenance</RouterLink
      >
    </section>

    <section class="settings-panel" aria-labelledby="overview-users">
      <h2 id="overview-users">Users</h2>
      <dl class="overview-list">
        <div class="settings-line">
          <dt>Accounts</dt>
          <dd class="num">{{ accounts?.length.toLocaleString() ?? "–" }}</dd>
        </div>
        <div class="settings-line">
          <dt>Admins</dt>
          <dd class="num">{{ accounts ? admins.toLocaleString() : "–" }}</dd>
        </div>
        <div class="settings-line">
          <dt>Waiting for a Spotify sign-in</dt>
          <dd class="num">
            {{ accounts ? reconnect.toLocaleString() : "–" }}
          </dd>
        </div>
      </dl>
      <p v-if="users.isError.value" class="settings-error" role="alert">
        {{ settingsError(users.error.value, "Could not load accounts.") }}
      </p>
      <RouterLink class="button overview-link" to="/admin/users"
        >Manage users</RouterLink
      >
    </section>

    <section class="settings-panel" aria-labelledby="overview-features">
      <h2 id="overview-features">Features</h2>
      <dl class="overview-list">
        <div class="settings-line">
          <dt>New registrations</dt>
          <dd>
            {{
              settings.data.value
                ? onOff(settings.data.value.settings?.allowRegistrations)
                : "–"
            }}
          </dd>
        </div>
        <div class="settings-line">
          <dt>Affinity comparisons</dt>
          <dd>
            {{
              settings.data.value
                ? onOff(settings.data.value.settings?.allowAffinity)
                : "–"
            }}
          </dd>
        </div>
      </dl>
      <p v-if="settings.isError.value" class="settings-error" role="alert">
        {{
          settingsError(
            settings.error.value,
            "Could not load instance settings.",
          )
        }}
      </p>
      <RouterLink class="button overview-link" to="/admin/features"
        >Open Features</RouterLink
      >
    </section>
  </div>
</template>

<style scoped>
.overview-strip {
  border-top: 0;
}
.overview-error {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  margin: 0;
  padding: 12px 28px;
  border-bottom: 1px solid var(--line);
}
.overview-update {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
  margin: 0;
  padding: 12px 28px;
  border-bottom: 1px solid var(--line);
  background: var(--notice-bg);
  color: var(--notice-text);
}
.overview-meter {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px;
}
.overview-list {
  margin: 0 0 4px;
}
.overview-list dt {
  min-width: 0;
}
.overview-list dd {
  margin: 0;
  color: var(--muted);
  text-align: end;
}
.overview-link {
  margin-top: 12px;
}
.overview-skeleton-meter {
  height: 7px;
  margin-block: 14px;
  border-radius: 999px;
}
.overview-skeleton-value {
  width: 8rem;
  height: 14px;
}
@media (max-width: 900px) {
  .overview-error,
  .overview-update {
    padding-inline: 16px;
  }
}
</style>
