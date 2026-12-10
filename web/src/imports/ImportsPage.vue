<script setup lang="ts">
import { Code, ConnectError } from "@connectrpc/connect";
import {
  useInfiniteQuery,
  useMutation,
  type InfiniteData,
} from "@tanstack/vue-query";
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate } from "vue-router";

import { formatBytes } from "../admin/sections";
import { expireSessionOn, queryClient, refreshListeningData } from "../api";
import SkeletonBlock from "../components/SkeletonBlock.vue";
import { useScrollPagination } from "../components/useScrollPagination";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import type {
  HistoryImport,
  ListImportsResponse,
} from "../gen/yourspotify/v1/imports_pb";
import { dateLocale, timeZoneOrLocal } from "../history/period";
import { refreshOnboarding } from "../onboarding/onboarding";
import { refreshTrackingImportRanges } from "../settings/account";
import ImportRow from "./ImportRow.vue";
import {
  continueUpload,
  eligibleFiles,
  forgetUpload,
  formats,
  importClient,
  importPollInterval,
  isUnfinished,
  maxFiles,
  newUploadSession,
  queuedBehind,
  UploadError,
  validateFiles,
  type Format,
  type UploadSession,
} from "./imports";

const props = defineProps<{ user: SessionUser }>();
const key = computed(() => ["imports", props.user.id] as const);
const locale = computed(() => dateLocale(props.user.dateFormat));
const zone = computed(() => timeZoneOrLocal(props.user.timezone));
const imports = useInfiniteQuery({
  queryKey: key,
  initialPageParam: "",
  queryFn: async ({ pageParam, signal }) => {
    try {
      return await importClient.listImports(
        { limit: 25, beforeId: pageParam },
        { signal },
      );
    } catch (error) {
      expireSessionOn(error);
      throw error;
    }
  },
  getNextPageParam: (page) => page.nextBeforeId || undefined,
  refetchInterval: (query) =>
    importPollInterval(
      query.state.data?.pages.flatMap((page) => page.imports) ?? [],
      Date.now(),
    ),
  gcTime: 0,
});
const {
  data,
  isPending,
  isError,
  isFetching,
  isFetchingNextPage,
  isFetchNextPageError,
  hasNextPage,
  fetchNextPage,
  refetch,
} = imports;
const jobs = computed(
  () => data.value?.pages.flatMap((page) => page.imports) ?? [],
);
const unfinished = computed(() => jobs.value.some(isUnfinished));
watch(jobs, (current, previous) => {
  const pending = new Set(
    previous.filter((job) => job.status !== "success").map((job) => job.id),
  );
  if (current.some((job) => job.status === "success" && pending.has(job.id))) {
    void refreshListeningData(props.user.id);
    void refreshOnboarding(props.user.id);
    void refreshTrackingImportRanges(props.user.id);
  }
});

const format = ref<Format>("privacy");
const selected = ref<File[]>([]);
const includeRenamed = ref(false);
const picked = computed(() =>
  eligibleFiles(format.value, selected.value, includeRenamed.value),
);
const files = computed(() => picked.value.files);
const skipped = computed(() => picked.value.skipped);
const picker = ref<HTMLInputElement>();
const historyHeading = ref<HTMLElement>();
const validation = computed(() => validateFiles(files.value));
// Keep the selected files available for a retry.
const session = ref<UploadSession>();
let uploadController: AbortController | undefined;
onBeforeUnmount(() => uploadController?.abort());
const progress = computed(() => session.value?.progress);
const totalBytes = computed(() =>
  files.value.reduce((total, file) => total + file.size, 0),
);
const displayBytes = (bytes: number) => formatBytes(bytes, locale.value);
const uploadError = ref("");
const actionError = ref("");
const uploadMessage = ref("");
const actionMessage = ref("");

function chooseFiles(event: Event) {
  selected.value = Array.from((event.target as HTMLInputElement).files ?? []);
  includeRenamed.value = false;
  session.value = undefined;
  uploadError.value = "";
  uploadMessage.value = "";
}

function resetFiles() {
  selected.value = [];
  includeRenamed.value = false;
  session.value = undefined;
  if (picker.value) picker.value.value = "";
  uploadError.value = "";
  uploadMessage.value = "";
}

type ImportKey = typeof key.value;
async function updateJob(queryKey: ImportKey, job: HistoryImport) {
  await queryClient.cancelQueries({ queryKey, exact: true });
  queryClient.setQueryData<InfiniteData<ListImportsResponse, string>>(
    queryKey,
    (current) => {
      if (!current) return current;
      const exists = current.pages.some((page) =>
        page.imports.some((entry) => entry.id === job.id),
      );
      return {
        ...current,
        pages: current.pages.map((page, index) => {
          if (!exists && index === 0)
            return { ...page, imports: [job, ...page.imports] };
          return {
            ...page,
            imports: page.imports.map((entry) =>
              entry.id === job.id ? job : entry,
            ),
          };
        }),
      };
    },
  );
  void queryClient.invalidateQueries({ queryKey, exact: true });
}

const upload = useMutation({
  mutationFn: ({
    session: current,
    queryKey,
    signal,
  }: {
    session: UploadSession;
    queryKey: ImportKey;
    signal: AbortSignal;
  }) => continueUpload(current, signal, (job) => void updateJob(queryKey, job)),
  onMutate: () => {
    uploadError.value = "";
    uploadMessage.value = "";
  },
  onSuccess: async (job, { queryKey, session: current }) => {
    forgetUpload(current);
    const waits = queuedBehind(job, jobs.value);
    resetFiles();
    uploadMessage.value = "Upload received.";
    if (job.status === "queued") {
      uploadMessage.value += waits
        ? " It will start after your earlier imports."
        : " The import is queued.";
    }
    await updateJob(queryKey, job);
  },
  onError: (error, { session: current, queryKey, signal }) => {
    if (signal.aborted) return;
    expireSessionOn(error);
    if (error instanceof UploadError) {
      uploadError.value =
        current.importId && !error.restart
          ? `${error.message} ${current.progress.files} of ${current.files.length} files were received (${displayBytes(current.progress.bytes)} saved).`
          : error.message;
    } else {
      uploadError.value =
        "Could not confirm the upload. Check import history before trying again.";
    }
    if (error instanceof UploadError && error.restart) {
      forgetUpload(current);
      session.value = undefined;
    }
    void queryClient.invalidateQueries({ queryKey, exact: true });
  },
});

function confirmLeavingUpload() {
  return (
    !upload.isPending.value ||
    window.confirm(
      "Leave this page and pause the upload? You can resume it in Imports.",
    )
  );
}

onBeforeRouteLeave(confirmLeavingUpload);
onBeforeRouteUpdate(
  (to) => to.params.tab === "imports" || confirmLeavingUpload(),
);
watch(upload.isPending, (pending, _, onCleanup) => {
  if (!pending) return;
  const beforeUnload = (event: BeforeUnloadEvent) => {
    event.preventDefault();
    event.returnValue = true;
  };
  window.addEventListener("beforeunload", beforeUnload);
  onCleanup(() => window.removeEventListener("beforeunload", beforeUnload));
});

type Action = "pause" | "retry" | "clear";
const manage = useMutation({
  mutationFn: async ({
    action,
    id,
  }: {
    action: Action;
    id: string;
    queryKey: ImportKey;
  }) => {
    if (action === "pause") return (await importClient.pauseImport({ id })).job;
    if (action === "retry") return (await importClient.retryImport({ id })).job;
    await importClient.deleteImport({ id });
  },
  onMutate: () => {
    actionError.value = "";
    actionMessage.value = "";
  },
  onSuccess: async (job, { action, id, queryKey }) => {
    if (job) await updateJob(queryKey, job);
    else await queryClient.invalidateQueries({ queryKey, exact: true });
    if (action === "clear") {
      const current = session.value;
      if (current?.importId === id) {
        uploadController?.abort();
        forgetUpload(current);
        session.value = undefined;
        uploadError.value = "";
      }
      actionMessage.value = "Import cleared.";
      await nextTick();
      historyHeading.value?.focus();
    } else if (action === "pause") {
      actionMessage.value = "Import paused.";
    } else {
      actionMessage.value =
        job?.status === "waiting"
          ? "Import will resume automatically when the wait ends."
          : "Import resumed.";
    }
  },
  onError: async (error, { action, queryKey }) => {
    expireSessionOn(error);
    const code = ConnectError.from(error).code;
    if (code === Code.Aborted) {
      actionError.value =
        "The import state changed. Check its current status before trying again.";
    } else if (code === Code.NotFound) {
      actionError.value = "This import is no longer available.";
    } else {
      actionError.value = `Could not ${action} this import. Try again.`;
    }
    await queryClient.invalidateQueries({ queryKey, exact: true });
  },
});
// Row actions stay available while files upload.
const busy = computed(() => manage.isPending.value);
const pageEnd = useScrollPagination(imports, () => !busy.value);
const pendingAction = computed(() =>
  manage.isPending.value ? manage.variables.value : undefined,
);
const uploadDisabled = computed(() => upload.isPending.value || !data.value);
const resumable = computed(() => Boolean(session.value?.importId));

function submit() {
  if (uploadDisabled.value || !files.value.length || validation.value) return;
  session.value ??= newUploadSession(props.user.id, format.value, files.value);
  uploadController = new AbortController();
  upload.mutate({
    session: session.value,
    queryKey: key.value,
    signal: uploadController.signal,
  });
}

function act(action: Action, id: string) {
  if (!busy.value) manage.mutate({ action, id, queryKey: key.value });
}
</script>

<template>
  <div class="settings-panels">
    <section
      class="settings-panel settings-wide"
      aria-labelledby="upload-heading">
      <h2 id="upload-heading">Import data</h2>
      <p v-if="unfinished" class="settings-note queue-note">
        New uploads join the queue and start after your current imports.
      </p>
      <form @submit.prevent="submit">
        <fieldset :disabled="uploadDisabled">
          <legend>Spotify export format</legend>
          <div class="settings-segmented formats">
            <label
              v-for="(option, value) in formats"
              :key="value"
              class="button">
              <input
                v-model="format"
                type="radio"
                name="format"
                :value="value"
                @change="resetFiles" />
              {{ option.label }}
            </label>
          </div>
          <p id="file-guide" class="settings-note guide">
            Request {{ formats[format].label.toLowerCase() }} from
            <a
              href="https://www.spotify.com/account/privacy/"
              target="_blank"
              rel="noopener noreferrer"
              >Spotify account privacy</a
            >. Unzip your export and choose its JSON files. Files beginning with
            <code>{{ formats[format].prefix }}</code> are imported.
          </p>
          <label for="import-files" class="picker-label"
            >Spotify JSON files</label
          >
          <input
            id="import-files"
            ref="picker"
            class="picker"
            type="file"
            accept=".json,application/json"
            multiple
            :aria-describedby="`file-guide file-limits${validation ? ' file-error' : ''}`"
            :aria-invalid="Boolean(validation)"
            @change="chooseFiles" />
          <p id="file-limits" class="limits">
            Up to {{ maxFiles }} files and 1 GiB total. Interrupted uploads can
            resume from the last saved chunk.
          </p>
          <label v-if="picked.canIncludeRenamed" class="renamed-option">
            <input
              v-model="includeRenamed"
              type="checkbox"
              :disabled="resumable" />
            These are renamed {{ formats[format].label.toLowerCase() }} files
          </label>
          <p
            v-if="validation"
            id="file-error"
            class="settings-error"
            role="alert">
            {{ validation }}
          </p>
          <template v-else>
            <p v-if="selected.length && !files.length" class="settings-note">
              No files match the selected export format.
            </p>
            <details v-if="files.length" class="files">
              <summary>
                {{ files.length }}
                {{ files.length === 1 ? "file" : "files" }} selected
              </summary>
              <ul>
                <li v-for="(file, index) in files" :key="index">
                  {{ file.name }}
                </li>
              </ul>
            </details>
            <details v-if="skipped.length" class="files">
              <summary>
                {{ skipped.length }}
                {{ skipped.length === 1 ? "file" : "files" }} will be skipped
              </summary>
              <ul>
                <li v-for="(file, index) in skipped" :key="index">
                  {{ file.name }}
                </li>
              </ul>
            </details>
          </template>
          <button
            type="submit"
            class="button primary"
            :disabled="!files.length || Boolean(validation)">
            <span class="stable-label">
              <span :aria-hidden="upload.isPending.value">{{
                resumable ? "Resume upload" : "Upload files"
              }}</span>
              <span :aria-hidden="!upload.isPending.value">{{
                session?.resume ? "Uploading…" : "Preparing…"
              }}</span>
            </span>
          </button>
        </fieldset>
      </form>
      <progress
        v-if="upload.isPending.value && session?.resume && progress"
        class="upload-progress"
        aria-label="Upload progress"
        :max="totalBytes || 1"
        :value="progress.bytes" />
      <p v-if="uploadError" class="settings-error" role="alert">
        {{ uploadError }}
      </p>
      <p class="settings-status feedback" role="status">
        <template v-if="upload.isPending.value && !session?.resume">
          Checking the selected files…
        </template>
        <template v-else-if="upload.isPending.value && progress">
          Uploading files… {{ progress.files }} of {{ files.length }} sent ({{
            displayBytes(progress.bytes)
          }}
          of {{ displayBytes(totalBytes) }})
        </template>
        <template v-else>{{ uploadMessage }}</template>
      </p>
    </section>

    <section
      class="settings-panel settings-wide"
      aria-labelledby="imports-heading">
      <h2 id="imports-heading" ref="historyHeading" tabindex="-1">
        Import history
      </h2>
      <p v-if="actionError" class="settings-error" role="alert">
        {{ actionError }}
      </p>
      <p class="settings-status feedback" role="status">{{ actionMessage }}</p>
      <div v-if="isError && !isFetchNextPageError" class="list-error">
        <p class="settings-error" role="alert">
          Could not load import history.
        </p>
        <button
          type="button"
          class="button"
          :disabled="isFetching"
          @click="refetch()">
          Try again
        </button>
      </div>
      <template v-else-if="isPending">
        <p class="sr-only" role="status">Loading imports…</p>
        <ul class="jobs" aria-hidden="true">
          <li v-for="row in 3" :key="row" class="job-skeleton">
            <span>
              <SkeletonBlock class="skeleton-title" />
              <SkeletonBlock class="skeleton-date" />
              <SkeletonBlock class="skeleton-status" />
            </span>
            <span class="skeleton-progress">
              <SkeletonBlock class="skeleton-count" />
              <SkeletonBlock class="skeleton-bar" />
            </span>
            <SkeletonBlock class="skeleton-action" />
          </li>
        </ul>
      </template>
      <p v-else-if="!jobs.length" class="muted">No imports yet.</p>
      <ul v-if="jobs.length" class="jobs">
        <ImportRow
          v-for="job in jobs"
          :key="job.id"
          :job="job"
          :locale="locale"
          :zone="zone"
          :busy="busy"
          :pending="
            pendingAction?.id === job.id ? pendingAction.action : undefined
          "
          :queued-behind="queuedBehind(job, jobs)"
          :admin="props.user.admin"
          @pause="act('pause', job.id)"
          @retry="act('retry', job.id)"
          @clear="act('clear', job.id)" />
      </ul>
      <div v-if="hasNextPage" ref="pageEnd" aria-hidden="true"></div>
      <p
        :class="isFetchingNextPage ? 'settings-status' : 'sr-only'"
        role="status">
        {{ isFetchingNextPage ? "Loading imports…" : "" }}
      </p>
      <div
        v-if="isFetchNextPageError && !isFetchingNextPage"
        class="list-error">
        <p class="settings-error" role="alert">Could not load older imports.</p>
        <button
          class="button"
          type="button"
          :disabled="isFetching || busy"
          @click="fetchNextPage({ cancelRefetch: false })">
          Try again
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.limits,
.muted {
  color: var(--muted);
}
fieldset {
  min-width: 0;
  padding: 0;
  margin: 0;
  border: 0;
}
legend {
  margin-bottom: 6px;
}
.formats label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-weight: 600;
}
.formats label:has(:checked) {
  background: color-mix(in srgb, var(--text) 12%, transparent);
}
.formats label:has(:disabled) {
  opacity: 0.6;
  cursor: default;
}
.guide {
  max-width: 65ch;
  margin-top: 12px;
}
.guide a {
  color: var(--text);
  text-underline-offset: 3px;
}
.guide code {
  overflow-wrap: anywhere;
}
.picker-label {
  display: block;
  margin-bottom: 5px;
  font-weight: 600;
}
.picker {
  display: block;
  width: min(100%, 430px);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--bg);
}
.picker::file-selector-button {
  padding: 8px 10px;
  margin-inline-end: 8px;
  color: var(--text);
  background: var(--surface);
  border: 0;
  border-inline-end: 1px solid var(--line);
  font: inherit;
}
.limits {
  margin: 5px 0 12px;
}
.renamed-option {
  display: block;
  margin-bottom: 12px;
}
.files {
  margin-bottom: 12px;
}
.queue-note {
  margin-block: 0 12px;
}
.upload-progress {
  display: block;
  width: min(100%, 430px);
  height: 8px;
  margin-top: 12px;
  accent-color: var(--up);
}
.files ul {
  max-height: 160px;
  overflow: auto;
  padding-inline-start: 22px;
  overflow-wrap: anywhere;
}
.feedback {
  margin-bottom: 8px;
}
.feedback:empty {
  margin: 0;
}
.list-error {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin: 12px 0;
}
.list-error p {
  margin: 0;
}
.jobs {
  list-style: none;
  margin: 0;
  padding: 0;
  border-top: 1px solid var(--line);
}
.job-skeleton {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.15fr) auto;
  align-items: start;
  gap: 14px 22px;
  padding: 18px 0;
  border-bottom: 1px solid var(--line);
}
.job-skeleton:last-child {
  border-bottom: 0;
}
.skeleton-title {
  width: min(80%, 11rem);
  height: 16px;
  margin-block: 2px 6px;
}
.skeleton-date {
  width: min(60%, 9rem);
  height: 14px;
  margin-block: 3px;
}
.skeleton-status {
  width: 5rem;
  height: 14px;
  margin-top: 9px;
}
.skeleton-progress {
  display: grid;
  gap: 9px;
  padding-top: 3px;
}
.skeleton-count {
  width: min(70%, 12rem);
  height: 14px;
}
.skeleton-bar {
  height: 8px;
  border-radius: 999px;
}
.skeleton-action {
  width: 4.75rem;
  height: 36px;
  border-radius: var(--radius);
}
@media (max-width: 700px) {
  .job-skeleton {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
