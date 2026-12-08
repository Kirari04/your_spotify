<script setup lang="ts">
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  type InfiniteData,
} from "@tanstack/vue-query";
import { computed, nextTick, ref } from "vue";

import { expireSessionOn, fetchSession, queryClient, sessionKey } from "../api";
import type {
  HistoryImport,
  ListImportsResponse,
} from "../gen/yourspotify/v1/imports_pb";
import { dateLocale, timeZoneOrLocal } from "../history/period";
import ImportRow from "./ImportRow.vue";
import {
  blocksUpload,
  formats,
  importClient,
  shouldPoll,
  uploadImport,
  UploadError,
  validateFiles,
  type Format,
} from "./imports";

const { data: user } = useQuery({
  queryKey: sessionKey,
  queryFn: ({ signal }) => fetchSession(signal),
});
const key = computed(() => ["imports", user.value?.id] as const);
const locale = computed(() => dateLocale(user.value?.dateFormat));
const zone = computed(() => timeZoneOrLocal(user.value?.timezone ?? ""));
const {
  data,
  isPending,
  isError,
  isFetching,
  hasNextPage,
  fetchNextPage,
  refetch,
} = useInfiniteQuery({
  queryKey: key,
  enabled: computed(() => Boolean(user.value)),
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
    query.state.data?.pages.some((page) => page.imports.some(shouldPoll))
      ? 3_000
      : false,
  gcTime: 0,
});
const jobs = computed(
  () => data.value?.pages.flatMap((page) => page.imports) ?? [],
);
const unfinished = computed(() => jobs.value.find(blocksUpload));

const format = ref<Format>("privacy");
const files = ref<File[]>([]);
const picker = ref<HTMLInputElement>();
const historyHeading = ref<HTMLElement>();
const validation = computed(() => validateFiles(files.value));
const unfamiliarNames = computed(() =>
  files.value.some(
    (file) => !file.name.startsWith(formats[format.value].prefix),
  ),
);
const uploadError = ref("");
const actionError = ref("");
const uploadMessage = ref("");
const actionMessage = ref("");

function chooseFiles(event: Event) {
  files.value = Array.from((event.target as HTMLInputElement).files ?? []);
  uploadError.value = "";
  uploadMessage.value = "";
}

function resetFiles() {
  files.value = [];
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
    format: selectedFormat,
    files: selectedFiles,
  }: {
    format: Format;
    files: File[];
    queryKey: ImportKey;
  }) => uploadImport(selectedFormat, selectedFiles),
  onMutate: () => {
    uploadError.value = "";
    uploadMessage.value = "";
  },
  onSuccess: async (job, { queryKey }) => {
    resetFiles();
    uploadMessage.value = "Upload received.";
    await updateJob(queryKey, job);
  },
  onError: (error, { queryKey }) => {
    expireSessionOn(error);
    uploadError.value =
      error instanceof UploadError
        ? error.message
        : "Could not confirm the upload. Check import history before trying again.";
    void queryClient.invalidateQueries({ queryKey, exact: true });
  },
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
  onSuccess: async (job, { action, queryKey }) => {
    if (job) await updateJob(queryKey, job);
    else await queryClient.invalidateQueries({ queryKey, exact: true });
    if (action === "clear") {
      actionMessage.value = "Import cleared.";
      await nextTick();
      historyHeading.value?.focus();
    } else {
      actionMessage.value =
        action === "pause" ? "Import paused." : "Import resumed.";
    }
  },
  onError: (error, { action, queryKey }) => {
    expireSessionOn(error);
    actionError.value = `Could not ${action} this import. Try again.`;
    void queryClient.invalidateQueries({ queryKey, exact: true });
  },
});
const busy = computed(() => upload.isPending.value || manage.isPending.value);
const uploadDisabled = computed(
  () => busy.value || !data.value || Boolean(unfinished.value),
);

function submit() {
  if (uploadDisabled.value || !files.value.length || validation.value) return;
  upload.mutate({
    format: format.value,
    files: files.value,
    queryKey: key.value,
  });
}

function act(action: Action, id: string) {
  if (!busy.value) manage.mutate({ action, id, queryKey: key.value });
}
</script>

<template>
  <div class="imports-page">
    <header>
      <h1>Import listening history</h1>
      <p>Bring past Spotify listens into Your Spotify.</p>
    </header>

    <section class="upload" aria-labelledby="upload-heading">
      <h2 id="upload-heading">Import data</h2>
      <p v-if="unfinished" class="notice">
        An import is active. Pause it or wait for it to finish before uploading
        more files.
      </p>
      <form @submit.prevent="submit">
        <fieldset :disabled="uploadDisabled">
          <legend>Spotify export format</legend>
          <div class="formats">
            <label v-for="(option, value) in formats" :key="value">
              <input
                v-model="format"
                type="radio"
                name="format"
                :value="value"
                @change="resetFiles" />
              {{ option.label }}
            </label>
          </div>
          <p id="file-guide" class="guide">
            Request {{ formats[format].label.toLowerCase() }} from
            <a
              href="https://www.spotify.com/account/privacy/"
              target="_blank"
              rel="noopener noreferrer"
              >Spotify account privacy</a
            >. Unzip your export and choose the JSON files beginning with
            <code>{{ formats[format].prefix }}</code
            >.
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
            aria-describedby="file-guide file-limits"
            :aria-invalid="Boolean(validation)"
            :aria-errormessage="validation ? 'file-error' : undefined"
            @change="chooseFiles" />
          <p id="file-limits" class="limits">Up to 50 files, 20 MB each.</p>
          <p v-if="validation" id="file-error" class="notice" role="alert">
            {{ validation }}
          </p>
          <template v-else-if="files.length">
            <p v-if="unfamiliarNames" class="notice">
              Some filenames differ from the expected prefix. Check that the
              selected export format matches your files.
            </p>
            <details class="files">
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
          </template>
          <button
            type="submit"
            class="button primary"
            :disabled="!files.length || Boolean(validation)">
            {{ upload.isPending.value ? "Uploading…" : "Upload files" }}
          </button>
        </fieldset>
      </form>
      <p v-if="uploadError" class="notice" role="alert">{{ uploadError }}</p>
      <p class="feedback" role="status">
        {{ upload.isPending.value ? "Uploading files…" : uploadMessage }}
      </p>
    </section>

    <section aria-labelledby="imports-heading">
      <h2 id="imports-heading" ref="historyHeading" tabindex="-1">
        Import history
      </h2>
      <p v-if="actionError" class="notice" role="alert">{{ actionError }}</p>
      <p class="feedback" role="status">{{ actionMessage }}</p>
      <p v-if="isError" class="notice" role="alert">
        Could not load import history.
        <button
          type="button"
          class="button"
          :disabled="isFetching"
          @click="refetch()">
          Try again
        </button>
      </p>
      <p v-else-if="isPending" role="status">Loading imports…</p>
      <p v-else-if="!jobs.length" class="muted">No imports yet.</p>
      <ul v-if="jobs.length" class="jobs">
        <ImportRow
          v-for="job in jobs"
          :key="job.id"
          :job="job"
          :locale="locale"
          :zone="zone"
          :busy="busy"
          :retry-blocked="Boolean(unfinished && unfinished.id !== job.id)"
          @pause="act('pause', job.id)"
          @retry="act('retry', job.id)"
          @clear="act('clear', job.id)" />
      </ul>
      <button
        v-if="hasNextPage"
        class="button older"
        type="button"
        :disabled="isFetching || busy"
        @click="fetchNextPage()">
        Load older imports
      </button>
    </section>
  </div>
</template>

<style scoped>
.imports-page {
  width: min(100%, 960px);
  padding: 28px;
}
header {
  margin-bottom: 30px;
}
h1 {
  font-size: clamp(26px, 4vw, 36px);
  line-height: 1.1;
  letter-spacing: -0.02em;
}
h2 {
  font-size: 19px;
  margin-bottom: 12px;
}
header p,
.guide,
.limits,
.muted {
  color: var(--muted);
}
.upload {
  margin-bottom: 32px;
  padding: 18px 20px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
}
fieldset {
  min-width: 0;
  padding: 0;
  margin: 0;
  border: 0;
}
.formats {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 16px;
}
.formats label {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-height: 32px;
}
.guide {
  max-width: 65ch;
  line-height: 1.5;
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
.notice {
  margin-block: 8px;
  overflow-wrap: anywhere;
}
.files {
  margin-bottom: 12px;
}
.files ul {
  max-height: 160px;
  overflow: auto;
  padding-inline-start: 22px;
  overflow-wrap: anywhere;
}
.feedback {
  margin: 0;
}
.feedback:not(:empty) {
  margin-top: 10px;
}
.jobs {
  list-style: none;
  margin: 0;
  padding: 0;
  border-top: 1px solid var(--line);
}
.older {
  margin-top: 12px;
}
.imports-page :deep(button:disabled) {
  opacity: 0.6;
}
@media (max-width: 900px) {
  .imports-page {
    padding: 20px 16px;
  }
}
</style>
