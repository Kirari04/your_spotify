<script setup lang="ts">
import { computed } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import { settingsError } from "../settings/account";
import { useInstanceStatus } from "./maintenance";
import MergeDuplicatesPanel from "./MergeDuplicatesPanel.vue";
import { formatBytes, importQueue } from "./sections";

const instance = useInstanceStatus();
const status = instance.data;
const queue = computed(() =>
  status.value ? importQueue(status.value.imports) : undefined,
);
const checkedShare = computed(() => {
  const current = status.value;
  if (!current?.artists) return 0;
  return Math.min(
    (100 * Number(current.musicbrainzChecked)) / Number(current.artists),
    100,
  );
});
const backupDocs = "https://kirari04.github.io/your_spotify/backup.html";
</script>

<template>
  <div class="settings-panels">
    <section class="settings-panel" aria-labelledby="import-queue">
      <h2 id="import-queue">History imports</h2>
      <p class="settings-note">
        Imports from every account. Listeners upload and manage their own
        imports under
        <RouterLink to="/settings/imports">Settings → Imports</RouterLink>.
        Imports wait while the
        <RouterLink to="/admin/spotify">request limits</RouterLink> are reached.
      </p>
      <template v-if="instance.isPending.value">
        <p class="sr-only" role="status">Loading the import queue…</p>
        <div
          v-for="row in 2"
          :key="row"
          class="settings-skeleton-line"
          aria-hidden="true">
          <SkeletonBlock class="settings-skeleton-label" />
          <SkeletonBlock class="data-skeleton-count" />
        </div>
      </template>
      <template v-else-if="queue">
        <p v-if="!queue.rows.length" class="settings-status">
          No history imports yet.
        </p>
        <dl v-else class="data-list">
          <div
            v-for="row in queue.rows"
            :key="row.status"
            class="settings-line"
            :class="{ 'data-done': row.done }">
            <dt :class="{ 'settings-danger': row.status === 'failure' }">
              {{ row.label }}
            </dt>
            <dd class="num">{{ row.count.toLocaleString() }}</dd>
          </div>
        </dl>
      </template>
      <template v-else>
        <p class="settings-error" role="alert">
          {{
            settingsError(
              instance.error.value,
              "Could not load the import queue.",
            )
          }}
        </p>
        <button type="button" class="button" @click="instance.refetch()">
          Try again
        </button>
      </template>
    </section>

    <section class="settings-panel" aria-labelledby="genre-lookups">
      <h2 id="genre-lookups">Genre lookups</h2>
      <p class="settings-note">
        When Spotify lists no genres for an artist, a background worker asks
        MusicBrainz, about one artist a second. Genres feed the Taste page and
        your story.
      </p>
      <template v-if="instance.isPending.value">
        <div class="settings-skeleton-line" aria-hidden="true">
          <SkeletonBlock class="settings-skeleton-label" />
          <SkeletonBlock class="data-skeleton-count" />
        </div>
      </template>
      <template v-else-if="status">
        <div class="settings-line">
          <span>MusicBrainz lookups</span>
          <span :class="{ 'settings-id': !status.musicbrainzEnabled }">{{
            status.musicbrainzEnabled ? "On" : "Turned off"
          }}</span>
        </div>
        <template v-if="status.musicbrainzEnabled">
          <div class="data-meter">
            <span>Artists checked</span>
            <span class="num"
              >{{ status.musicbrainzChecked.toLocaleString() }} /
              {{ status.artists.toLocaleString() }}</span
            >
          </div>
          <progress
            class="settings-progress"
            aria-label="Artists checked on MusicBrainz"
            :value="checkedShare"
            max="100" />
        </template>
        <p v-else class="settings-status">
          The instance runs with <code>DISABLE_MUSICBRAINZ</code> set, so only
          genres from Spotify are used.
        </p>
      </template>
    </section>

    <MergeDuplicatesPanel />

    <section class="settings-panel settings-wide" aria-labelledby="backups">
      <h2 id="backups">Backups</h2>
      <p class="settings-note">
        The app does not make backups by itself. Stop the container and copy the
        data volume, or run <code>yourspotify backup DESTINATION</code>
        for a database snapshot while the app runs.
        <a :href="backupDocs" target="_blank" rel="noopener noreferrer"
          >How to back up and update</a
        >
      </p>
      <div v-if="status" class="settings-line">
        <span>Database on disk</span>
        <span class="num">{{ formatBytes(status.databaseBytes) }}</span>
      </div>
    </section>
  </div>
</template>

<style scoped>
.data-list {
  margin: 0;
}
.data-list dd {
  margin: 0;
}
.data-done {
  color: var(--muted);
}
.data-meter {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px;
  margin-top: 12px;
}
.data-skeleton-count {
  width: 3rem;
  height: 14px;
}
code {
  font-family: var(--font-num);
  font-size: 0.92em;
  overflow-wrap: anywhere;
}
</style>
