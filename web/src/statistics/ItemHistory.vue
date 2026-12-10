<script setup lang="ts">
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useInfiniteQuery } from "@tanstack/vue-query";
import { computed, ref } from "vue";
import type { LocationQueryRaw } from "vue-router";

import { useScrollPagination } from "../components/useScrollPagination";
import type { HistoryListen } from "../gen/yourspotify/v1/app_pb";
import type { ItemHistoryCursor } from "../gen/yourspotify/v1/statistics_pb";
import {
  asListeningPeriod,
  catalog,
  formatDuration,
  type Catalog,
} from "./model";
import type { useStatistics } from "./queries";
import { useStatisticsLinks } from "./share";
import StatsSection from "./StatsSection.vue";
import StatsSkeleton from "./StatsSkeleton.vue";

const props = defineProps<{
  id: string;
  category: Catalog;
  context: ReturnType<typeof useStatistics>;
  recent: HistoryListen[];
  query: LocationQueryRaw;
}>();
const expanded = ref(false);
const { itemLocation } = useStatisticsLinks();

const history = useInfiniteQuery(
  computed(() => {
    const { context, category, id } = props;
    const [start, end] = context.requestBounds.value;
    return {
      queryKey: [
        ...context.sessionScope.value,
        "item-history",
        category.kind,
        id,
        start,
        end,
      ],
      enabled: expanded.value && context.enabled.value,
      initialPageParam: undefined as ItemHistoryCursor | undefined,
      getNextPageParam: (
        last: Awaited<ReturnType<typeof context.client.listItemHistory>>,
      ) => last.next,
      queryFn: ({
        signal,
        pageParam,
      }: {
        signal: AbortSignal;
        pageParam: ItemHistoryCursor | undefined;
      }) =>
        context.request(
          signal,
          context.client.listItemHistory(
            {
              kind: category.kind,
              id,
              before: pageParam,
              period: asListeningPeriod(start, end),
            },
            { signal },
          ),
        ),
    };
  }),
);
const pageEnd = useScrollPagination(
  history,
  () => expanded.value && props.context.enabled.value,
);
const loading = computed(
  () =>
    expanded.value &&
    (history.isPending.value || history.isFetchingNextPage.value),
);
const rows = computed(() =>
  expanded.value && history.data.value
    ? history.data.value.pages.flatMap((page) => page.listens)
    : props.recent,
);
const dates = computed(
  () =>
    new Intl.DateTimeFormat(props.context.locale.value, {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone: props.context.zone.value,
    }),
);
</script>

<template>
  <StatsSection title="Recent plays" class="stats-detail-section">
    <template #controls>
      <button
        class="button"
        type="button"
        :aria-expanded="expanded"
        @click="expanded = !expanded">
        {{ expanded ? "Show recent plays" : "Show full history" }}
      </button>
    </template>
    <ul class="item-history-list" role="list">
      <li v-for="row in rows" :key="row.id">
        <div>
          <RouterLink :to="itemLocation(catalog[0], row.trackId, query)">{{
            row.trackName
          }}</RouterLink>
          <small v-if="row.artists.length">{{
            row.artists.map((artist) => artist.name).join(", ")
          }}</small>
        </div>
        <span>{{ formatDuration(row.durationMs, context.locale.value) }}</span>
        <time
          v-if="row.playedAt"
          :datetime="timestampDate(row.playedAt).toISOString()">
          {{ dates.format(timestampDate(row.playedAt)) }}
        </time>
      </li>
    </ul>
    <div
      v-if="expanded && history.hasNextPage.value"
      ref="pageEnd"
      aria-hidden="true"></div>
    <p class="sr-only" role="status">
      {{ loading ? "Loading listening history…" : "" }}
    </p>
    <StatsSkeleton
      v-if="loading"
      kind="list"
      :count="history.isPending.value ? 6 : 3" />
    <template v-else-if="expanded && history.isError.value">
      <p class="stats-message" role="alert">
        Could not load listening history.
      </p>
      <button
        class="button"
        type="button"
        :disabled="history.isFetching.value"
        @click="
          history.isFetchNextPageError.value
            ? history.fetchNextPage({ cancelRefetch: false })
            : history.refetch()
        ">
        Try again
      </button>
    </template>
    <p v-else-if="!rows.length" class="stats-message">
      No plays in this period.
    </p>
  </StatsSection>
</template>

<style scoped>
.item-history-list {
  margin: 0;
  padding: 0;
  list-style: none;
}
.item-history-list li {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto auto;
  gap: 8px 20px;
  align-items: baseline;
  padding: 10px 0;
  border-bottom: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.item-history-list small {
  display: block;
  color: var(--muted);
}
.item-history-list time {
  font-variant-numeric: tabular-nums;
}
@media (max-width: 550px) {
  .item-history-list li {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .item-history-list time {
    grid-column: 1 / -1;
    color: var(--muted);
    font-size: 13px;
  }
}
</style>
