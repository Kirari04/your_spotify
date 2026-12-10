<script setup lang="ts">
import type { MessageInitShape } from "@bufbuild/protobuf";
import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import {
  infiniteQueryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
} from "@tanstack/vue-query";
import { computed, nextTick, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import {
  expireSessionOn,
  historyClient,
  historyKey,
  refreshListeningData,
} from "../api";
import PageHero from "../components/PageHero.vue";
import SkeletonBlock from "../components/SkeletonBlock.vue";
import {
  ListHistoryRequestSchema,
  type HistoryListen,
  type SessionUser,
} from "../gen/yourspotify/v1/app_pb";
import StatsHint from "../onboarding/StatsHint.vue";
import {
  isSpotifyTrack,
  usePlaybackActions,
  type TrackAction,
} from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import { rememberReturn } from "../router";
import { useAccountPreferences } from "../settings/account";
import { useEmptyPeriod } from "../statistics/emptyPeriod";
import QueryState from "../statistics/QueryState.vue";
import HistoryRow from "./HistoryRow.vue";
import { listenDate, listenedAt, selectListen } from "./listens";
import {
  dateLocale,
  periodBounds,
  periodQuery,
  readPeriod,
  timeZoneOrLocal,
  weekStart,
  type Period,
} from "./period";
import PeriodSelector from "./PeriodSelector.vue";

const props = defineProps<{ user: SessionUser }>();
const { data: preferences } = useAccountPreferences();
const playback = usePlaybackActions(() => props.user);
const route = useRoute();
const router = useRouter();
const now = ref(new Date());
const timer = window.setInterval(() => {
  now.value = new Date();
}, 30_000);
const followPeriod = ref(true);
const selected = ref<string[]>([]);
const focusedId = ref<string>();
const listElement = ref<HTMLElement>();
const heading = ref<HTMLElement>();
const pager = ref<HTMLElement>();
const undo = ref<string[]>([]);
const message = ref("");
const failure = ref("");
let toastTimer: number | undefined;
let viewRevision = 0;

const zone = computed(() => timeZoneOrLocal(props.user.timezone));
const locale = computed(() => dateLocale(props.user.dateFormat));
const weekStartsOn = computed(() => weekStart(props.user.weekStartsOn));
const groupHistory = computed(
  () => preferences.value?.preferences?.groupHistory === true,
);
const dayFormat = computed(
  () =>
    new Intl.DateTimeFormat(locale.value, {
      dateStyle: "full",
      timeZone: zone.value,
    }),
);
const blockedUntil = computed(() => {
  if (!props.user.spotifyBlockedUntil) return;
  const until = timestampDate(props.user.spotifyBlockedUntil);
  if (until <= now.value) return;
  return new Intl.DateTimeFormat(locale.value, {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone: zone.value,
  }).format(until);
});
const viewerKey = computed(
  () => [...historyKey, props.user.id, zone.value] as const,
);
const period = computed(() => readPeriod(route.query, zone.value));
const removed = computed(() => route.query.removed === "1");
const bounds = computed(() =>
  followPeriod.value
    ? periodBounds(period.value, now.value, zone.value, weekStartsOn.value)
    : undefined,
);
const start = computed(() => bounds.value?.start.getTime());
const end = computed(() => bounds.value?.end.getTime());

function changePeriod(value: Period) {
  const filter = removed.value ? { removed: "1" } : {};
  void router.replace({ query: { ...filter, ...periodQuery(value) } });
}
const emptyState = useEmptyPeriod({
  period,
  now,
  zone,
  weekStartsOn,
  locale,
  changePeriod,
});

async function getHistory(
  request: MessageInitShape<typeof ListHistoryRequestSchema>,
  signal: AbortSignal,
) {
  try {
    return await historyClient.listHistory(request, { signal });
  } catch (error) {
    expireSessionOn(error);
    throw error;
  }
}

const latest = useQuery(
  computed(() => ({
    queryKey: [...viewerKey.value, "latest"],
    queryFn: ({ signal }: { signal: AbortSignal }) =>
      getHistory({ pageSize: 1 }, signal),
  })),
);
const last = computed(() => latest.data.value?.listens[0]);

const history = useInfiniteQuery(
  computed(() =>
    infiniteQueryOptions({
      queryKey: [
        ...viewerKey.value,
        "list",
        removed.value,
        start.value,
        end.value,
      ] as const,
      initialPageParam: "",
      queryFn: ({ pageParam, signal, queryKey }) => {
        const [, , , , removedOnly, startMs, endMs] = queryKey;
        return getHistory(
          {
            pageSize: 40,
            pageToken: pageParam,
            removedOnly,
            // The API uses exclusive bounds over millisecond-resolution plays.
            start:
              startMs === undefined
                ? undefined
                : timestampFromDate(new Date(startMs - 1)),
            end:
              endMs === undefined
                ? undefined
                : timestampFromDate(new Date(endMs)),
          },
          signal,
        );
      },
      getNextPageParam: (result) => result.nextPageToken || undefined,
    }),
  ),
);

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
} = history;
const listens = computed(
  () => data.value?.pages.flatMap((page) => page.listens) ?? [],
);
const dayHeadings = computed(() => {
  const headings = new Map<string, string>();
  if (!groupHistory.value) return headings;
  let previous: string | undefined;
  for (const listen of listens.value) {
    const date = listenDate(listen);
    if (!date) continue;
    const day = dayFormat.value.format(date);
    if (day !== previous) headings.set(listen.id, day);
    previous = day;
  }
  return headings;
});
const rowIds = computed(() => listens.value.map((listen) => listen.id));
const activeId = computed(() =>
  focusedId.value && rowIds.value.includes(focusedId.value)
    ? focusedId.value
    : rowIds.value[0],
);
const selection = computed(() =>
  selected.value.filter((id) => rowIds.value.includes(id)),
);

const trackIdsByListen = computed(
  () => new Map(listens.value.map((listen) => [listen.id, listen.trackId])),
);
const selectedTrackIds = computed(() =>
  selection.value.map((id) => trackIdsByListen.value.get(id) ?? ""),
);

function runTrackAction(
  listen: HistoryListen,
  action: TrackAction,
  opener?: HTMLElement,
) {
  void playback.run(
    action,
    selection.value.includes(listen.id)
      ? selectedTrackIds.value
      : [listen.trackId],
    opener,
  );
}

watch([start, end, removed, zone], () => {
  viewRevision++;
  selected.value = [];
  focusedId.value = undefined;
  closeToast();
});
watch(
  [pager, hasNextPage, isFetching, isFetchNextPageError],
  ([target, more, fetching, error], _, cleanup) => {
    if (!target || !more || fetching || error) return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry?.isIntersecting && !isFetching.value)
          void fetchNextPage({ cancelRefetch: false });
      },
      { rootMargin: "0px 0px 120px" },
    );
    observer.observe(target);
    cleanup(() => observer.disconnect());
  },
);

function focusRow(index: number) {
  const row =
    listElement.value?.querySelectorAll<HTMLElement>("[data-listen-id]")[index];
  (row ?? heading.value)?.focus();
}

function moveFocus(index: number, step: number) {
  const next = index + step;
  if (next >= 0 && next < listens.value.length) focusRow(next);
}

function dismissToast() {
  focusRow(rowIds.value.indexOf(activeId.value ?? ""));
  closeToast();
}

function select(id: string, event: MouseEvent | KeyboardEvent) {
  const mode = event.shiftKey
    ? "range"
    : event.ctrlKey || event.metaKey
      ? "add"
      : "single";
  selected.value = selectListen(rowIds.value, selection.value, id, mode);
}

function selectContext(id: string) {
  selected.value = selectListen(rowIds.value, selection.value, id, "context");
}

const update = useMutation({
  mutationFn: async ({
    ids,
    restore,
  }: {
    ids: string[];
    restore: boolean;
    offerUndo: boolean;
    index?: number;
  }) => {
    const action = restore
      ? historyClient.restoreListens
      : historyClient.removeListens;
    await action({ listenIds: ids });
  },
  onMutate: () => {
    failure.value = "";
    return { viewRevision };
  },
  onSuccess: async (_, action, before) => {
    await refreshListeningData(props.user.id);
    if (before.viewRevision !== viewRevision) return;
    selected.value = [];
    if (action.offerUndo)
      announce(
        action.ids.length === 1
          ? "Listen removed"
          : `${action.ids.length} listens removed`,
        action.ids,
      );
    else
      announce(
        action.ids.length === 1
          ? "Listen restored"
          : `${action.ids.length} listens restored`,
      );
    await nextTick();
    if (
      before.viewRevision === viewRevision &&
      document.activeElement === document.body
    ) {
      const index =
        action.index ?? rowIds.value.findIndex((id) => action.ids.includes(id));
      focusRow(Math.min(index, rowIds.value.length - 1));
    }
  },
  onError: (error, action, before) => {
    expireSessionOn(error);
    if (before?.viewRevision !== viewRevision) return;
    failure.value = action.restore
      ? "Could not restore the listens"
      : "Could not remove the listens";
    if (action.restore && action.index === undefined)
      announce("Listen removal can still be undone", action.ids);
  },
});

const changingIds = computed(
  () =>
    new Set(update.isPending.value ? (update.variables.value?.ids ?? []) : []),
);
// Varied widths keep placeholder rows from reading as a uniform block.
const skeletonRows = [
  [72, 48, 64, 70],
  [56, 62, 48, 62],
  [84, 40, 72, 66],
  [64, 54, 58, 70],
  [48, 44, 80, 62],
  [76, 58, 52, 66],
];

function closeToast() {
  window.clearTimeout(toastTimer);
  undo.value = [];
  message.value = "";
  failure.value = "";
}

function announce(text: string, undoIds: string[] = []) {
  undo.value = undoIds;
  message.value = text;
  scheduleToastDismissal();
}

function scheduleToastDismissal() {
  window.clearTimeout(toastTimer);
  if (!message.value) return;
  toastTimer = window.setTimeout(() => {
    if (document.activeElement?.closest(".history-toast")) return;
    undo.value = [];
    message.value = "";
  }, 6000);
}

function changeListens(listen: HistoryListen, group: boolean) {
  if (update.isPending.value) return;
  const picked =
    group && selection.value.includes(listen.id)
      ? selection.value
      : [listen.id];
  if (picked.length > 100) {
    failure.value = "Select 100 listens or fewer.";
    return;
  }
  update.mutate({
    ids: picked,
    restore: listen.removed,
    offerUndo: !listen.removed,
    index: rowIds.value.findIndex((id) => picked.includes(id)),
  });
}

function undoRemoval() {
  if (!undo.value.length || update.isPending.value) return;
  update.mutate({ ids: undo.value, restore: true, offerUndo: false });
}

onUnmounted(() => {
  viewRevision++;
  window.clearInterval(timer);
  window.clearTimeout(toastTimer);
});
</script>

<template>
  <PageHero
    title="History"
    :name="last?.trackName || (last ? 'Unknown track' : undefined)"
    :cover="last?.coverUrl"
    :to="
      last?.trackId
        ? { name: 'stats-item', params: { item: 'song', id: last.trackId } }
        : undefined
    "
    :loading="latest.isPending.value"
    :empty="
      latest.isError.value
        ? 'Could not load the latest listen'
        : 'Nothing played yet'
    ">
    <template #controls>
      <PeriodSelector
        :model-value="period"
        :now="now"
        :zone="zone"
        :locale="locale"
        :week-starts-on="weekStartsOn"
        @update:model-value="changePeriod" />
    </template>
    <template v-if="last" #meta>
      <template v-if="listenDate(last)"
        >Last played {{ listenedAt(last, zone, now, locale) }}</template
      >
      <template v-if="last.artists.length"
        >{{ listenDate(last) ? " · " : ""
        }}{{ last.artists.map((artist) => artist.name).join(", ") }}</template
      >
    </template>
  </PageHero>
  <div v-if="user.spotifyReauthRequired || blockedUntil" role="status">
    <p v-if="user.spotifyReauthRequired" class="status-strip">
      Spotify needs you to log in again before new plays can be fetched.
      <a href="/oauth/spotify" @click="rememberReturn(route.fullPath)"
        >Log in again</a
      >
    </p>
    <p v-if="blockedUntil" class="status-strip">
      Spotify is blocking requests until {{ blockedUntil }}. New plays are
      fetched after that.
    </p>
  </div>
  <StatsHint v-if="!removed" :has-plays="Boolean(last)" />
  <p v-if="latest.isError.value && !isError" class="status-strip">
    <button type="button" class="button" @click="latest.refetch()">
      Retry latest listen
    </button>
  </p>

  <section class="history-section" aria-labelledby="listens-heading">
    <div class="section-head">
      <h2 id="listens-heading" ref="heading" tabindex="-1">
        {{ removed ? "Removed listens" : "Listens" }}
      </h2>
      <div class="section-controls">
        <RouterLink v-if="removed" to="/history">Back to Listens</RouterLink>
        <label class="period-check">
          <input v-model="followPeriod" type="checkbox" />
          Only this period
        </label>
      </div>
    </div>

    <p id="listens-help" class="sr-only">
      Use the up and down arrow keys to move between listens. Press Space to
      select, F2 to access links, or Shift+F10 to open the listen menu.
    </p>
    <div
      ref="listElement"
      role="grid"
      aria-labelledby="listens-heading"
      aria-describedby="listens-help"
      aria-multiselectable="true"
      :aria-busy="isFetching">
      <div class="history-grid table-head" role="row">
        <div role="columnheader"><span class="sr-only">Cover</span></div>
        <div role="columnheader">Title</div>
        <div role="columnheader" class="album-cell">Album name</div>
        <div role="columnheader" class="duration-cell">Duration</div>
        <div role="columnheader" class="date-cell">Listened at</div>
        <div role="columnheader" class="options-cell">
          <span class="sr-only">Options</span>
        </div>
      </div>
      <template v-if="isPending">
        <div
          v-for="(widths, row) in skeletonRows"
          :key="row"
          class="history-grid skeleton-row"
          aria-hidden="true">
          <SkeletonBlock class="skeleton-cover" />
          <span class="skeleton-names">
            <SkeletonBlock
              class="skeleton-title"
              :style="{ width: `${widths[0]}%` }" />
            <SkeletonBlock
              class="skeleton-subtitle"
              :style="{ width: `${widths[1]}%` }" />
            <SkeletonBlock class="skeleton-subtitle skeleton-phone-date" />
          </span>
          <span class="album-cell">
            <SkeletonBlock
              class="skeleton-text"
              :style="{ width: `${widths[2]}%` }" />
          </span>
          <span class="duration-cell">
            <SkeletonBlock class="skeleton-text skeleton-duration" />
          </span>
          <span class="date-cell">
            <SkeletonBlock
              class="skeleton-text"
              :style="{ width: `${widths[3]}%` }" />
          </span>
          <span class="options-cell"></span>
        </div>
      </template>
      <template v-for="(listen, index) in listens" :key="listen.id">
        <div v-if="dayHeadings.has(listen.id)" class="history-day" role="row">
          <div role="gridcell" aria-colspan="6">
            {{ dayHeadings.get(listen.id) }}
          </div>
        </div>
        <HistoryRow
          :listen="listen"
          :zone="zone"
          :locale="locale"
          :now="now"
          :active="listen.id === activeId"
          :selected="selection.includes(listen.id)"
          :option-count="selection.includes(listen.id) ? selection.length : 1"
          :disabled="update.isPending.value"
          :changing="changingIds.has(listen.id)"
          :playback="
            playback.enabled.value &&
            (selection.includes(listen.id)
              ? selectedTrackIds.some(isSpotifyTrack)
              : isSpotifyTrack(listen.trackId))
          "
          :playing="playback.playing.value"
          @play-cover="playback.run('play', [listen.trackId])"
          @track-action="
            (action, opener) => runTrackAction(listen, action, opener)
          "
          @select="select(listen.id, $event)"
          @context="selectContext(listen.id)"
          @activate="focusedId = listen.id"
          @clear="selected = []"
          @change="changeListens(listen, $event)"
          @navigate="moveFocus(index, $event)" />
      </template>
      <template v-if="isFetchingNextPage">
        <div
          v-for="row in 2"
          :key="`more-${row}`"
          class="history-grid skeleton-row"
          aria-hidden="true">
          <SkeletonBlock class="skeleton-cover" />
          <span class="skeleton-names">
            <SkeletonBlock class="skeleton-title" />
            <SkeletonBlock class="skeleton-subtitle" />
            <SkeletonBlock class="skeleton-subtitle skeleton-phone-date" />
          </span>
          <span class="album-cell">
            <SkeletonBlock class="skeleton-text" />
          </span>
          <span class="duration-cell">
            <SkeletonBlock class="skeleton-text skeleton-duration" />
          </span>
          <span class="date-cell">
            <SkeletonBlock class="skeleton-text" />
          </span>
          <span class="options-cell"></span>
        </div>
      </template>
    </div>
    <p v-if="isPending" role="status" class="sr-only">Loading listens…</p>
    <div
      v-else-if="isError && !isFetchNextPageError"
      class="empty-state"
      role="alert">
      <span>Could not load the listens.</span>
      <button type="button" class="button" @click="refetch()">Try again</button>
    </div>
    <QueryState
      v-else-if="
        !listens.length &&
        !removed &&
        followPeriod &&
        period.kind !== 'all' &&
        (last || latest.isError.value)
      "
      subject="listens"
      empty
      :empty-state="emptyState"
      :heading-level="3" />
    <div
      v-else-if="
        !listens.length &&
        !removed &&
        !last &&
        !latest.isPending.value &&
        !latest.isError.value
      "
      class="empty-state first-plays">
      <p>
        Nothing played yet. Your Spotify records new plays automatically a few
        minutes after you listen. Import your Spotify data export to bring in
        older plays.
      </p>
      <RouterLink to="/settings/imports" class="button"
        >Import past listens</RouterLink
      >
    </div>
    <p
      v-else-if="!listens.length && (removed || last || latest.isError.value)"
      class="empty-state">
      {{
        removed ? "No removed listens in this period." : "Nothing played yet."
      }}
    </p>
    <div v-if="hasNextPage || isFetchNextPageError" ref="pager" class="pager">
      <p v-if="isFetchNextPageError" role="alert">
        Could not load more listens.
      </p>
      <button
        type="button"
        class="button pager-button"
        :disabled="isFetching"
        :aria-busy="isFetchingNextPage"
        @click="fetchNextPage({ cancelRefetch: false })">
        {{
          isFetchingNextPage
            ? "Loading listens…"
            : isFetchNextPageError
              ? "Try again"
              : "Load more"
        }}
      </button>
    </div>
  </section>

  <PlaybackFeedback :actions="playback" />
  <Transition name="history-toast">
    <div
      v-if="message || failure"
      class="history-toast"
      @focusout="scheduleToastDismissal"
      @keydown.esc.stop="dismissToast">
      <div v-if="message" role="status">{{ message }}</div>
      <div v-if="failure" role="alert">{{ failure }}</div>
      <button
        v-if="undo.length"
        type="button"
        class="button"
        :disabled="update.isPending.value"
        @click="undoRemoval">
        Undo
      </button>
      <button
        type="button"
        aria-label="Dismiss message"
        class="icon-button"
        @click="dismissToast">
        ×
      </button>
    </div>
  </Transition>
</template>

<style>
.history-day {
  padding: 12px 0 6px;
  color: var(--muted);
  font-size: 13px;
  font-weight: 600;
}
.history-grid {
  display: grid;
  grid-template-columns: 40px minmax(0, 3fr) minmax(0, 2fr) 120px 232px 32px;
  column-gap: 16px;
  align-items: center;
}
.history-grid > * {
  min-width: 0;
}

@media (max-width: 1100px) {
  .history-grid {
    grid-template-columns: 40px minmax(0, 1fr) 120px 232px 32px;
  }
  .history-grid .album-cell {
    display: none;
  }
}

@media (max-width: 900px) {
  .history-grid {
    grid-template-columns: 40px minmax(0, 1fr);
  }
  .history-grid .duration-cell,
  .history-grid .date-cell,
  .history-grid .options-cell {
    display: none;
  }
}
</style>

<style scoped>
.history-section {
  padding: 18px 28px 22px;
  min-width: 0;
}
.section-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 18px;
  min-height: 36px;
  margin-bottom: 12px;
}
.section-head h2 {
  font-size: 15px;
  font-weight: 600;
}
.section-controls {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-left: auto;
}
.period-check {
  display: flex;
  align-items: center;
  min-height: 42px;
  cursor: pointer;
  font-size: 16px;
}
.period-check input {
  width: 18px;
  height: 18px;
  margin: 0 12px;
  accent-color: var(--text);
}
.table-head {
  padding: 8px 0;
  border-bottom: 1px solid var(--line);
  color: var(--muted);
  font-size: 12px;
  font-weight: 500;
}
.skeleton-row {
  min-height: 52px;
  border-bottom: 1px solid var(--line);
}
.skeleton-row {
  padding: 6px 0;
  border-bottom-color: color-mix(in srgb, var(--line) 70%, transparent);
}
.skeleton-cover {
  height: 40px;
  width: 40px;
}
.skeleton-names {
  display: grid;
  gap: 8px;
  padding-block: 3px;
}
.skeleton-title {
  height: 14px;
  max-width: 260px;
}
.skeleton-subtitle {
  height: 12px;
  max-width: 180px;
}
.skeleton-text {
  height: 14px;
  width: 70%;
  max-width: 200px;
}
.skeleton-title,
.skeleton-subtitle,
.skeleton-text {
  min-width: 40px;
}
.skeleton-duration {
  width: 40px;
  min-width: 0;
}
.skeleton-phone-date {
  display: none;
  width: 96px;
}
.pager-button {
  min-width: 10rem;
}
.empty-state,
.pager {
  margin: 16px 0 0;
  color: var(--muted);
}
.empty-state .button {
  margin-left: 8px;
}
.first-plays p {
  max-width: 60ch;
  margin: 0 0 12px;
  line-height: 1.5;
}
.first-plays .button {
  margin-left: 0;
}
.pager {
  text-align: center;
}
.history-toast {
  position: fixed;
  z-index: 15;
  top: 16px;
  left: 50%;
  transform: translateX(-50%);
  display: flex;
  align-items: center;
  gap: 12px;
  max-width: calc(100vw - 32px);
  width: max-content;
  padding: 8px 12px;
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  box-shadow: 0 8px 24px #0004;
}
.history-toast .icon-button {
  min-width: 28px;
  min-height: 28px;
  font-size: 18px;
}
@media (max-width: 900px) {
  .history-section {
    padding: 16px;
  }
  .skeleton-phone-date {
    display: block;
  }
}
@media (prefers-reduced-motion: no-preference) {
  .history-toast-enter-active {
    transition:
      opacity var(--motion-standard) ease-out,
      translate var(--motion-standard) var(--ease-out);
  }
  .history-toast-leave-active {
    transition: opacity var(--motion-fast) ease-in;
  }
  .history-toast-enter-from {
    translate: 0 -6px;
  }
}
.history-toast-enter-from,
.history-toast-leave-to {
  opacity: 0;
}
</style>
