<script setup lang="ts">
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogOverlay,
  AlertDialogPortal,
  AlertDialogRoot,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "reka-ui";
import { computed } from "vue";

import type { HistoryImport } from "../gen/yourspotify/v1/imports_pb";
import { formats } from "./imports";

const props = defineProps<{
  job: HistoryImport;
  locale?: string;
  zone: string;
  busy: boolean;
  retryBlocked: boolean;
}>();
const emit = defineEmits<{ pause: []; retry: []; clear: [] }>();
const label = computed(() => {
  if (props.job.format === "privacy" || props.job.format === "full-privacy")
    return formats[props.job.format].label;
  return "Spotify export";
});
const status = computed(() => {
  switch (props.job.status) {
    case "queued":
      return "Queued";
    case "progress":
      return "In progress";
    case "paused":
      return "Paused";
    case "success":
      return "Complete";
    case "failure":
      return "Failed";
    case "failure-removed":
      return "Cleared";
    case "waiting":
      if (props.job.pauseReason === "reauth_required")
        return "Waiting for Spotify sign-in";
      if (props.job.pauseReason === "budget_exceeded")
        return "Waiting for the daily request budget";
      return "Waiting for Spotify";
    default:
      return "Status unavailable";
  }
});
const canPause = computed(() =>
  ["queued", "progress", "waiting"].includes(props.job.status),
);
const canRetry = computed(() =>
  ["paused", "failure"].includes(props.job.status),
);
const canClear = computed(() =>
  ["paused", "waiting", "failure"].includes(props.job.status),
);
const formatter = computed(
  () =>
    new Intl.DateTimeFormat(props.locale, {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone: props.zone,
    }),
);
const created = computed(() =>
  props.job.createdAt ? timestampDate(props.job.createdAt) : undefined,
);
const retryAt = computed(() =>
  props.job.retryAt ? timestampDate(props.job.retryAt) : undefined,
);
</script>

<template>
  <li class="job">
    <div class="summary">
      <h3>{{ label }}</h3>
      <time v-if="created" :datetime="created.toISOString()">
        {{ formatter.format(created) }}
      </time>
      <p class="job-status" :data-status="job.status">{{ status }}</p>
    </div>
    <div class="progress">
      <p v-if="job.total !== undefined">
        <span class="num">{{ job.position.toLocaleString(locale) }}</span>
        of
        <span class="num">{{ job.total.toLocaleString(locale) }}</span> entries
      </p>
      <p v-else-if="job.position">
        <span class="num">{{ job.position.toLocaleString(locale) }}</span>
        entries processed
      </p>
      <p v-else-if="job.status === 'progress'">Preparing import…</p>
      <progress
        v-if="job.total || job.status === 'progress'"
        :aria-label="`Progress for ${label}`"
        :max="job.total ? Number(job.total) : undefined"
        :value="job.total ? Number(job.position) : undefined" />
      <p v-if="job.status === 'waiting'" class="detail">
        <template v-if="job.pauseReason === 'reauth_required'">
          <a href="/oauth/spotify">Log in again with Spotify</a> to continue.
        </template>
        <template v-else-if="retryAt">
          Retries automatically on
          <time :datetime="retryAt.toISOString()">{{
            formatter.format(retryAt)
          }}</time
          >.
        </template>
        <template v-else
          >Resumes automatically when Spotify is available.</template
        >
      </p>
    </div>
    <div v-if="canPause || canRetry || canClear" class="actions">
      <button
        v-if="canPause || canRetry"
        class="button"
        type="button"
        :disabled="busy || (canRetry && retryBlocked)"
        @click="canPause ? emit('pause') : emit('retry')">
        {{ canPause ? "Pause" : job.status === "paused" ? "Resume" : "Retry" }}
      </button>
      <AlertDialogRoot v-if="canClear">
        <AlertDialogTrigger as-child>
          <button type="button" class="button clear" :disabled="busy">
            Clear
          </button>
        </AlertDialogTrigger>
        <AlertDialogPortal>
          <AlertDialogOverlay class="overlay" />
          <AlertDialogContent class="dialog">
            <AlertDialogTitle as="h2">Clear this import?</AlertDialogTitle>
            <AlertDialogDescription>
              Clear the {{ label.toLowerCase() }} upload to discard its files
              and stop further processing.
            </AlertDialogDescription>
            <div class="actions">
              <AlertDialogCancel class="button">Cancel</AlertDialogCancel>
              <AlertDialogAction class="button clear" @click="emit('clear')">
                Clear import
              </AlertDialogAction>
            </div>
          </AlertDialogContent>
        </AlertDialogPortal>
      </AlertDialogRoot>
    </div>
  </li>
</template>

<style scoped>
.job {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.15fr) auto;
  align-items: start;
  gap: 14px 22px;
  padding: 18px 0;
  border-bottom: 1px solid var(--line);
}
.summary h3 {
  font-size: 15px;
  margin-bottom: 3px;
}
.summary time,
.detail {
  color: var(--muted);
}
.job p {
  margin: 0;
}
.job .job-status {
  margin-top: 6px;
}
.job-status[data-status="failure"] {
  color: var(--down);
}
.job-status[data-status="success"] {
  color: var(--up);
}
.progress {
  display: grid;
  gap: 6px;
}
progress {
  display: block;
  width: 100%;
  height: 8px;
  accent-color: var(--up);
}
.detail a {
  color: var(--text);
  text-underline-offset: 3px;
}
.actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.clear {
  color: var(--down);
}
.overlay {
  position: fixed;
  inset: 0;
  background: #0008;
  z-index: 30;
}
.dialog {
  position: fixed;
  z-index: 31;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  width: min(420px, calc(100vw - 32px));
  max-height: calc(100dvh - 32px);
  overflow: auto;
  padding: 20px;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: var(--radius);
}
.dialog .actions {
  justify-content: flex-end;
}
@media (max-width: 700px) {
  .job {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
