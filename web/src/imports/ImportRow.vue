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
import { rememberImports } from "../router";
import { formats, importFailureMessage, isUnfinished } from "./imports";

const props = defineProps<{
  job: HistoryImport;
  locale?: string;
  zone: string;
  busy: boolean;
  pending?: "pause" | "retry" | "clear";
  // An older import of the account runs first.
  queuedBehind: boolean;
  // Admins get a link to the request limits.
  admin?: boolean;
}>();
const emit = defineEmits<{ pause: []; retry: []; clear: [] }>();
const label = computed(() => {
  if (props.job.format === "privacy" || props.job.format === "full-privacy")
    return formats[props.job.format].label;
  return "Spotify export";
});
const status = computed(() => {
  switch (props.job.status) {
    case "uploading":
      return "Uploading files";
    case "queued":
      return props.queuedBehind ? "Queued after an earlier import" : "Queued";
    case "progress":
      return "In progress";
    case "paused":
      return props.job.failureReason === "missing_legacy_uploads"
        ? "Upload unavailable"
        : "Paused";
    case "success":
      return "Complete";
    case "failure":
      return "Failed";
    case "failure-removed":
      if (props.job.failureReason === "upload_incomplete")
        return "Upload expired";
      return ["invalid_upload", "planning_limit"].includes(
        props.job.failureReason,
      )
        ? "Failed and cleared"
        : "Cleared";
    case "waiting":
      if (props.job.pauseReason === "reauth_required")
        return "Waiting for Spotify sign-in";
      if (props.job.pauseReason === "budget_exceeded")
        return "Paused to stay within the request limits";
      if (props.job.pauseReason === "temporary_failure")
        return "Waiting to retry after a temporary error";
      return "Waiting for Spotify";
    default:
      return "Status unavailable";
  }
});
const failure = computed(() => importFailureMessage(props.job.failureReason));
const canPause = computed(() => isUnfinished(props.job));
const canRetry = computed(
  () =>
    props.job.failureReason !== "invalid_upload" &&
    props.job.failureReason !== "missing_legacy_uploads" &&
    ["paused", "failure"].includes(props.job.status),
);
const canClear = computed(() =>
  ["paused", "waiting", "failure", "uploading"].includes(props.job.status),
);
const primaryLabel = computed(() =>
  canPause.value ? "Pause" : props.job.status === "paused" ? "Resume" : "Retry",
);
const pendingLabel = computed(() =>
  canPause.value
    ? "Pausing…"
    : props.job.status === "paused"
      ? "Resuming…"
      : "Retrying…",
);
const primaryPending = computed(
  () => props.pending === "pause" || props.pending === "retry",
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
  <li class="job" :aria-busy="Boolean(pending)">
    <div class="summary">
      <h3>{{ label }}</h3>
      <time v-if="created" :datetime="created.toISOString()">
        {{ formatter.format(created) }}
      </time>
      <p
        class="job-status"
        :class="{ failed: failure || job.status === 'failure' }"
        :data-status="job.status">
        {{ status }}
      </p>
    </div>
    <div class="progress">
      <template v-if="job.status === 'uploading'">
        <p>
          <span class="num">{{ job.files.toLocaleString(locale) }}</span>
          of
          <span class="num">{{
            job.expectedFiles.toLocaleString(locale)
          }}</span>
          files received
        </p>
        <progress
          :aria-label="`Upload progress for ${label}`"
          :max="job.expectedFiles || 1"
          :value="job.files" />
      </template>
      <p v-else-if="job.total !== undefined">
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
      <p v-if="failure" class="detail">{{ failure }}</p>
      <p v-if="job.status === 'waiting'" class="detail">
        <template v-if="job.pauseReason === 'reauth_required'">
          <a href="/oauth/spotify" @click="rememberImports"
            >Log in again with Spotify</a
          >
          to continue.
        </template>
        <template v-else-if="retryAt">
          Scheduled to retry on
          <time :datetime="retryAt.toISOString()">{{
            formatter.format(retryAt)
          }}</time
          >.
          <template v-if="job.pauseReason === 'budget_exceeded'">
            This is a pause on this instance, not a Spotify block. It can resume
            sooner if
            <template v-if="admin"
              >you raise the
              <RouterLink to="/admin/spotify">request limits</RouterLink> in
              Admin.</template
            >
            <template v-else>an admin raises the request limits.</template>
          </template>
        </template>
        <template v-else>Resumes automatically.</template>
      </p>
    </div>
    <div v-if="canPause || canRetry || canClear" class="actions">
      <button
        v-if="canPause || canRetry"
        class="button"
        type="button"
        :disabled="busy"
        @click="canPause ? emit('pause') : emit('retry')">
        <span class="stable-label">
          <span :aria-hidden="primaryPending">{{ primaryLabel }}</span>
          <span :aria-hidden="!primaryPending">{{ pendingLabel }}</span>
        </span>
      </button>
      <AlertDialogRoot v-if="canClear">
        <AlertDialogTrigger as-child>
          <button type="button" class="button clear" :disabled="busy">
            <span class="stable-label">
              <span :aria-hidden="pending === 'clear'">Clear</span>
              <span :aria-hidden="pending !== 'clear'">Clearing…</span>
            </span>
          </button>
        </AlertDialogTrigger>
        <AlertDialogPortal>
          <AlertDialogOverlay class="overlay" />
          <AlertDialogContent class="dialog">
            <AlertDialogTitle as="h2">Clear this import?</AlertDialogTitle>
            <AlertDialogDescription>
              Clear the {{ label.toLowerCase() }} upload to discard its files
              and stop further processing. Listens already imported will stay in
              your history.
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
.job:last-child {
  border-bottom: 0;
}
.job[aria-busy="true"] .summary,
.job[aria-busy="true"] .progress {
  opacity: 0.65;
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
.job-status.failed {
  color: var(--down);
}
.job-status[data-status="success"] {
  color: var(--up);
}
.progress {
  display: grid;
  gap: 6px;
}
@media (prefers-reduced-motion: no-preference) {
  .summary,
  .progress,
  .job-status {
    transition:
      opacity var(--motion-standard) ease,
      color var(--motion-standard) ease;
  }
  .overlay {
    animation: import-fade var(--motion-standard) ease-out;
  }
  .dialog {
    animation: import-rise var(--motion-standard) var(--ease-out);
  }
}
@keyframes import-fade {
  from {
    opacity: 0;
  }
}
@keyframes import-rise {
  from {
    opacity: 0;
    transform: translate(-50%, calc(-50% + 6px));
  }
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
