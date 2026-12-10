<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import { settingsError } from "../settings/account";
import ConfirmAction from "../settings/ConfirmAction.vue";
import {
  lookupRunning,
  useISRCCommand,
  useISRCPreview,
  useISRCStatus,
  utcDate,
} from "./maintenance";

const statusQuery = useISRCStatus();
const { data: status } = statusQuery;
const cursor = ref("");
const previous = ref<string[]>([]);
const previewQuery = useISRCPreview(cursor);
const { data: preview } = previewQuery;
const command = useISRCCommand();
const { isPending: busy, error: commandError } = command;
const confirming = ref(false);
const mergeButton = ref<HTMLButtonElement>();
const previewHeading = ref<HTMLHeadingElement>();

const lookupStatus = computed(() => {
  const current = status.value;
  if (!current) return "";
  if (!current.lookupAvailable)
    return "Spotify lookups are unavailable on this instance.";
  const progress = `${current.checked.toLocaleString()} of ${(current.checked + current.remaining).toLocaleString()} songs checked`;
  const retryAt = utcDate(current.retryAt);
  switch (current.lookupState) {
    case "not-started":
      return "Not started";
    case "paused":
      return `Paused, ${progress}`;
    case "budget":
      return `Paused on this instance to stay within the request limits, not blocked by Spotify. Expected to resume around ${retryAt} UTC.`;
    case "rate-limited":
      return `Waiting for Spotify. Expected to resume around ${retryAt} UTC.`;
    case "reauth":
      return "The account running the lookup needs to reconnect to Spotify. Sign in again or restart with another admin account.";
    case "user-missing":
      return "The account running the lookup lost admin access. Restart with an admin account.";
    case "retry":
      return `The lookup hit a temporary error. Retrying around ${retryAt} UTC.`;
    default:
      return current.remaining
        ? progress
        : `All ${current.checked.toLocaleString()} eligible songs checked`;
  }
});
const active = computed(
  () => !!status.value && lookupRunning(status.value.lookupState),
);
const lookupButton = computed(() => {
  if (active.value) return "Pause";
  if (status.value?.lookupState === "paused") return "Resume";
  return status.value?.lookupState === "not-started" ? "Start" : "Restart";
});
const hasWork = computed(
  () =>
    !!(
      preview.value?.tracksToMerge ||
      preview.value?.isrcsToStore ||
      cursor.value
    ),
);
const result = computed(() => {
  const current = status.value;
  if (
    !current ||
    !(
      current.applying ||
      current.applyCompletedAt ||
      current.tracksMerged ||
      current.listensRepointed ||
      current.isrcsStored
    )
  )
    return "";
  const versions = current.tracksMerged === 1n ? "version" : "versions";
  const listens = current.listensRepointed === 1n ? "listen" : "listens";
  const codes = current.isrcsStored === 1n ? "ISRC" : "ISRCs";
  const counts = `${current.tracksMerged.toLocaleString()} ${versions} merged, ${current.listensRepointed.toLocaleString()} ${listens} moved, ${current.isrcsStored.toLocaleString()} ${codes} stored`;
  return current.applying
    ? `Merging in the background. ${counts}.`
    : `Last merge${current.applyCompletedAt ? ` ${utcDate(current.applyCompletedAt)} UTC` : ""} · ${counts}.`;
});

watch(status, (current, old) => {
  if (!current || !old) return;
  if (
    !current.applying &&
    (old.applying ||
      current.applyCompletedAt?.seconds !== old.applyCompletedAt?.seconds ||
      current.applyCompletedAt?.nanos !== old.applyCompletedAt?.nanos)
  ) {
    cursor.value = "";
    previous.value = [];
    void previewQuery.refetch();
  } else if (
    !current.applying &&
    !cursor.value &&
    current.checked !== old.checked
  ) {
    void previewQuery.refetch();
  }
});

async function changePage(next?: string) {
  if (next) {
    previous.value.push(cursor.value);
    cursor.value = next;
  } else {
    cursor.value = previous.value.pop() ?? "";
  }
  await nextTick();
  previewHeading.value?.focus();
}

async function run(action: "start" | "pause" | "apply") {
  try {
    await command.mutateAsync(action);
    if (action === "apply") {
      confirming.value = false;
      await nextTick();
      previewHeading.value?.focus();
    }
  } catch {
    // The panel or confirmation shows the mutation error.
  }
}

function closeConfirmation() {
  confirming.value = false;
  command.reset();
}

function listenCount(count: bigint) {
  return `${count.toLocaleString()} ${count === 1n ? "listen" : "listens"}`;
}
</script>

<template>
  <section
    class="settings-panel settings-wide"
    aria-labelledby="merge-duplicates">
    <h2 id="merge-duplicates">Merge duplicate songs</h2>
    <p class="settings-note">
      Spotify gives recordings different song IDs across albums, singles and
      compilations. The lookup finds their recording codes (ISRCs) in the
      background. Merging joins versions into the one with the most listens and
      preserves the album each listen came from.
    </p>

    <template v-if="statusQuery.isPending.value">
      <p class="sr-only" role="status">Loading merge status…</p>
      <div class="settings-skeleton-line" aria-hidden="true">
        <SkeletonBlock class="settings-skeleton-label" />
        <span class="lookup-state">
          <SkeletonBlock class="merge-skeleton-state" />
          <SkeletonBlock class="merge-skeleton-action" />
        </span>
      </div>
    </template>
    <template v-else-if="status">
      <div class="settings-line">
        <strong>Lookup on Spotify</strong>
        <div class="lookup-state">
          <span role="status">{{ lookupStatus }}</span>
          <button
            v-if="status.lookupAvailable"
            type="button"
            class="button"
            :disabled="busy"
            @click="run(active ? 'pause' : 'start')">
            <span class="stable-label">
              <span :aria-hidden="lookupButton !== 'Restart'">Restart</span>
              <span :aria-hidden="lookupButton === 'Restart'">{{
                lookupButton
              }}</span>
            </span>
          </button>
        </div>
      </div>
      <div v-if="status.checked" class="settings-line">
        <span>Lookup results</span>
        <span class="num"
          >{{ status.found.toLocaleString() }} with an ISRC ·
          {{ status.missing.toLocaleString() }} without</span
        >
      </div>
      <p v-if="result" class="settings-status" role="status">{{ result }}</p>
    </template>
    <div v-if="statusQuery.isError.value" class="settings-line">
      <p class="settings-error" role="alert">
        {{
          settingsError(statusQuery.error.value, "Could not load merge status.")
        }}
      </p>
      <button type="button" class="button" @click="statusQuery.refetch()">
        Retry status
      </button>
    </div>
    <p v-if="commandError && !confirming" class="settings-error" role="alert">
      {{
        settingsError(
          commandError,
          "Could not change the merge job. Try again.",
        )
      }}
    </p>

    <div class="preview-head">
      <h3 ref="previewHeading" tabindex="-1">Preview</h3>
      <button
        type="button"
        class="button"
        :disabled="previewQuery.isFetching.value"
        :aria-busy="previewQuery.isFetching.value"
        @click="previewQuery.refetch()">
        <span class="stable-label">
          <span :aria-hidden="previewQuery.isFetching.value"
            >Refresh preview</span
          >
          <span :aria-hidden="!previewQuery.isFetching.value">Refreshing…</span>
        </span>
      </button>
    </div>
    <template
      v-if="previewQuery.isPending.value && previewQuery.isFetching.value">
      <p class="sr-only" role="status">Loading merge preview…</p>
      <div aria-hidden="true">
        <div v-for="line in 3" :key="line" class="settings-skeleton-line">
          <SkeletonBlock class="settings-skeleton-label" />
          <SkeletonBlock class="merge-skeleton-count" />
        </div>
        <div v-for="group in 2" :key="group" class="merge-skeleton-group">
          <SkeletonBlock class="merge-skeleton-cover" />
          <span class="merge-title">
            <SkeletonBlock class="merge-skeleton-name" />
            <SkeletonBlock class="merge-skeleton-meta" />
          </span>
          <SkeletonBlock class="merge-skeleton-count" />
        </div>
      </div>
    </template>
    <p v-if="previewQuery.isError.value" class="settings-error" role="alert">
      {{
        settingsError(previewQuery.error.value, "Could not load merge preview.")
      }}
    </p>
    <div
      v-if="preview"
      class="merge-preview"
      :aria-busy="previewQuery.isFetching.value">
      <p v-if="!hasWork" class="settings-note">
        No duplicate versions or recording codes to apply yet.
      </p>
      <template v-else>
        <div class="settings-line">
          <span>Versions to merge on this page</span
          ><span class="num">{{ preview.tracksToMerge.toLocaleString() }}</span>
        </div>
        <div class="settings-line">
          <span>Listens to move on this page</span
          ><span class="num">{{
            preview.listensToRepoint.toLocaleString()
          }}</span>
        </div>
        <div class="settings-line">
          <span>ISRCs to store on this page</span
          ><span class="num">{{ preview.isrcsToStore.toLocaleString() }}</span>
        </div>
        <div class="settings-line">
          <span>Apply to the whole library</span>
          <button
            ref="mergeButton"
            type="button"
            class="button"
            :disabled="
              busy ||
              !status ||
              status.applying ||
              statusQuery.isError.value ||
              previewQuery.isError.value
            "
            @click="
              command.reset();
              confirming = true;
            ">
            Merge
          </button>
        </div>
      </template>
      <details
        v-for="group in preview.groups"
        :key="group.isrc"
        class="merge-group">
        <summary>
          <img
            v-if="group.primary?.coverUrl"
            :src="group.primary.coverUrl"
            alt=""
            loading="lazy" />
          <span class="merge-title">
            <strong>{{ group.primary?.name || group.isrc }}</strong>
            <small>{{
              [group.primary?.artist, group.primary?.album]
                .filter(Boolean)
                .join(" · ")
            }}</small>
          </span>
          <span class="num"
            >{{ listenCount(group.listensToRepoint) }} to move</span
          >
        </summary>
        <p class="settings-note merge-code">ISRC {{ group.isrc }}</p>
        <ul>
          <li
            v-for="track of group.primary
              ? [group.primary, ...group.secondaries]
              : group.secondaries"
            :key="track.id"
            class="settings-line">
            <span class="merge-title">
              <strong>{{ track.name || track.id }}</strong>
              <small v-if="track.artist || track.album">
                {{
                  [track.artist, track.album && `Album: ${track.album}`]
                    .filter(Boolean)
                    .join(" · ")
                }}
              </small>
            </span>
            <span class="merge-version">
              {{
                track.id === group.primary?.id
                  ? "Keep version"
                  : "Merge version"
              }}
              <small class="num">{{ listenCount(track.plays) }}</small>
            </span>
          </li>
        </ul>
        <p
          v-if="group.secondaryCount > group.secondaries.length"
          class="settings-note">
          {{
            (
              group.secondaryCount - BigInt(group.secondaries.length)
            ).toLocaleString()
          }}
          more versions in this group.
        </p>
      </details>
      <div
        v-if="previous.length || preview.nextIsrc"
        class="settings-actions pages">
        <button
          type="button"
          class="button"
          :disabled="!previous.length"
          @click="changePage()">
          Previous page
        </button>
        <button
          type="button"
          class="button"
          :disabled="!preview.nextIsrc"
          @click="changePage(preview.nextIsrc)">
          Next page
        </button>
      </div>
    </div>

    <ConfirmAction
      v-if="confirming"
      title="Merge duplicate songs?"
      description="This starts a background merge for every account using the recording codes known when the job runs. Versions are merged into the version with the most listens. A database backup is required to undo the merge."
      label="Merge songs"
      :invoker="mergeButton"
      :fallback-focus="() => previewHeading ?? null"
      :pending="busy"
      :error="
        commandError
          ? settingsError(commandError, 'Could not start the merge. Try again.')
          : ''
      "
      @confirm="run('apply')"
      @close="closeConfirmation" />
  </section>
</template>

<style scoped>
.lookup-state {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  color: var(--muted);
}
.preview-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-block: 18px 6px;
}
.preview-head h3 {
  margin: 0;
  font-size: 16px;
}
.merge-group {
  border-bottom: 1px solid var(--line);
}
.merge-group summary {
  display: flex;
  align-items: center;
  gap: 10px;
  padding-block: 10px;
  cursor: pointer;
}
.merge-group summary::after {
  content: "";
  width: 7px;
  height: 7px;
  border-right: 1px solid var(--muted);
  border-bottom: 1px solid var(--muted);
  transform: rotate(45deg);
}
.merge-group[open] summary::after {
  transform: rotate(225deg);
}
.merge-group img {
  width: 38px;
  height: 38px;
  border-radius: var(--radius);
  object-fit: cover;
}
.merge-title {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.merge-title small,
.merge-version small {
  display: block;
  color: var(--muted);
}
.merge-code {
  margin-block: 0;
  padding-inline-start: 18px;
}
.merge-version {
  text-align: end;
}
.merge-group ul {
  margin-block: 0;
  padding-inline-start: 18px;
}
.pages {
  margin-top: 12px;
}
.merge-preview[aria-busy="true"] {
  opacity: 0.6;
}
.merge-skeleton-state {
  width: 10rem;
  height: 14px;
}
.merge-skeleton-action {
  width: 4.5rem;
  height: 36px;
  border-radius: var(--radius);
}
.merge-skeleton-count {
  width: 3.5rem;
  height: 14px;
}
.merge-skeleton-group {
  display: flex;
  align-items: center;
  gap: 10px;
  padding-block: 10px;
  border-bottom: 1px solid var(--line);
}
.merge-skeleton-cover {
  flex: none;
  width: 38px;
  height: 38px;
  border-radius: var(--radius);
}
.merge-skeleton-name {
  width: min(70%, 14rem);
  height: 15px;
}
.merge-skeleton-meta {
  width: min(50%, 10rem);
  height: 12px;
  margin-top: 6px;
}
@media (prefers-reduced-motion: no-preference) {
  .merge-preview {
    transition: opacity var(--motion-standard) ease;
  }
  .merge-group summary::after {
    transition: transform var(--motion-standard) var(--ease-out);
  }
}
</style>
