<script setup lang="ts">
import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/vue-query";
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import PageHero from "../components/PageHero.vue";
import SkeletonBlock from "../components/SkeletonBlock.vue";
import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import {
  asListeningPeriod,
  catalog,
  collaboratorIds,
  keepSubject,
  subjectKey,
} from "./model";
import { statisticsClient, statisticsRequest, useStatistics } from "./queries";
import QueryState from "./QueryState.vue";
import RankRows from "./RankRows.vue";
import { useStatisticsLinks } from "./share";
import StatsPeriod from "./StatsPeriod.vue";
import StatsSection from "./StatsSection.vue";
import StatsSkeleton from "./StatsSkeleton.vue";

const route = useRoute();
const router = useRouter();
const context = useStatistics("all", RankingMetric.LISTENS);
const { locale, query, user } = context;
const { itemLocation } = useStatisticsLinks();
const ids = computed(() => collaboratorIds(route.query.ids, user.value?.id));
const kind = computed(
  () => catalog.find((item) => item.path === route.params.kind) ?? catalog[0],
);
const minimum = computed(() => route.params.mode !== "average");
const selected = ref<string[]>([]);
const compareBy = ref<string>(kind.value.path);
const useMinimum = ref(minimum.value);

watch(
  [() => route.query.ids, () => user.value?.id, kind, minimum],
  ([, , category, min]) => {
    selected.value = ids.value;
    compareBy.value = category.path;
    useMinimum.value = min;
  },
  { immediate: true },
);

const collaborators = useQuery(
  computed(() => ({
    queryKey: [...context.sessionScope.value, "collaborators"],
    enabled: Boolean(user.value),
    staleTime: 0,
    queryFn: ({ signal }: { signal: AbortSignal }) =>
      statisticsRequest(
        signal,
        statisticsClient.listCollaborators({}, { signal }),
      ),
  })),
);

const people = computed(() =>
  (collaborators.data.value?.collaborators ?? []).filter(
    (person) => person.id !== user.value?.id,
  ),
);
const unavailable = computed(
  () =>
    collaborators.isError.value &&
    ConnectError.from(collaborators.error.value).code === Code.PermissionDenied,
);
const showingResults = computed(() => route.name === "stats-affinity-top");
const rankings = useQuery(
  computed(() => {
    const [start, end] = context.requestBounds.value;
    const userIds = [user.value?.id ?? "", ...ids.value];
    const catalogKind = kind.value.kind;
    const minimumMode = minimum.value;
    // Only a new period keeps the current comparison on screen.
    const subject = [
      ...context.sessionScope.value,
      "affinity",
      catalogKind,
      minimumMode,
      userIds,
    ];
    return {
      queryKey: [
        ...context.sessionScope.value,
        "affinity",
        start,
        end,
        catalogKind,
        minimumMode,
        userIds,
      ],
      enabled:
        Boolean(user.value) && showingResults.value && ids.value.length > 0,
      meta: { subject: subjectKey(subject) },
      placeholderData: keepSubject(subject),
      staleTime: 0,
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        statisticsRequest(
          signal,
          statisticsClient.getCollaborativeTop(
            {
              period: asListeningPeriod(start, end),
              kind: catalogKind,
              userIds,
              useMinimum: minimumMode,
              limit: 50,
            },
            { signal },
          ),
        ),
    };
  }),
);
const lead = computed(() =>
  showingResults.value ? rankings.data.value?.items[0] : undefined,
);
const modeLabel = computed(() => (minimum.value ? "Minima" : "Average"));
const rankingUnavailable = computed(
  () =>
    rankings.isError.value &&
    ConnectError.from(rankings.error.value).code === Code.PermissionDenied,
);
const participantNames = computed(() =>
  [
    "You",
    ...ids.value.map(
      (id) =>
        people.value.find((person) => person.id === id)?.displayName ??
        "Another listener",
    ),
  ].join(", "),
);

function compare() {
  if (!selected.value.length) return;
  void router.push({
    name: "stats-affinity-top",
    params: {
      kind: compareBy.value,
      mode: useMinimum.value ? "minima" : "average",
    },
    query: { ...query.value, ids: selected.value.join(",") },
  });
}
</script>

<template>
  <div class="stats-page">
    <PageHero
      class="affinity-hero"
      title="Affinity"
      :name="lead?.name"
      :cover="lead?.imageUrl"
      :class="{
        'stats-artist-hero': kind.detail === 'artist',
        'stats-busy': rankings.isPlaceholderData.value,
      }"
      :loading="showingResults && ids.length > 0 && rankings.isPending.value"
      :empty="
        showingResults ? undefined : 'Compare your listening with other people.'
      ">
      <template #controls><StatsPeriod :context="context" /></template>
      <template v-if="lead" #meta>
        <RouterLink
          v-if="lead.id"
          class="stats-hero-link"
          :to="itemLocation(kind, lead.id, query)"
          >The {{ kind.singular.toLowerCase() }} you share most</RouterLink
        >
        · {{ participantNames }} · {{ modeLabel }}
      </template>
    </PageHero>

    <component :is="showingResults ? 'details' : 'div'" class="affinity-setup">
      <summary v-if="showingResults">Edit comparison</summary>
      <form class="affinity-form" @submit.prevent="compare">
        <StatsSection title="Who">
          <p>{{ user?.displayName || "Your account" }} (you)</p>
          <QueryState
            subject="listeners"
            :pending="collaborators.isPending.value"
            :failed="collaborators.isError.value && !unavailable"
            :empty="!people.length"
            :empty-text="
              unavailable
                ? 'Affinity is unavailable for this account.'
                : 'No other listeners are available to compare.'
            "
            @retry="collaborators.refetch()">
            <template #loading>
              <div class="affinity-people">
                <SkeletonBlock
                  v-for="width in [96, 72, 112]"
                  :key="width"
                  class="affinity-person-skeleton"
                  :style="{ inlineSize: `${width}px` }" />
              </div>
            </template>
            <div
              class="affinity-people"
              role="group"
              aria-label="Other listeners">
              <label v-for="person in people" :key="person.id">
                <input v-model="selected" type="checkbox" :value="person.id" />
                {{ person.displayName || person.id }}
              </label>
            </div>
          </QueryState>
        </StatsSection>
        <StatsSection title="Compare">
          <div class="affinity-options">
            <label
              >Compare by
              <select v-model="compareBy" class="button">
                <option
                  v-for="category in catalog"
                  :key="category.path"
                  :value="category.path">
                  {{ category.label }}
                </option>
              </select>
            </label>
            <label
              >Mode
              <select v-model="useMinimum" class="button">
                <option :value="true">Minima</option>
                <option :value="false">Average</option>
              </select>
            </label>
            <button
              type="submit"
              class="button primary"
              :disabled="!selected.length || unavailable">
              Compare
            </button>
          </div>
          <p class="stats-note">
            {{
              useMinimum
                ? "Minima ranks by the smallest listening share among the selected people."
                : "Average ranks by the mean listening share across the selected people."
            }}
          </p>
          <p v-if="!selected.length && people.length" class="stats-note">
            Pick at least one other person.
          </p>
        </StatsSection>
      </form>
    </component>

    <StatsSection
      v-if="showingResults"
      :title="`Shared ${kind.label.toLowerCase()}`"
      class="affinity-results"
      :busy="rankings.isPlaceholderData.value">
      <QueryState
        subject="shared rankings"
        :pending="ids.length > 0 && rankings.isPending.value"
        :failed="rankings.isError.value && !rankingUnavailable"
        :empty="!rankings.data.value?.items.length"
        :empty-text="
          rankingUnavailable
            ? 'These listeners are unavailable for comparison.'
            : ids.length
              ? 'No listening to compare in this period.'
              : 'Pick at least one other person to compare.'
        "
        @retry="rankings.refetch()">
        <template #loading>
          <StatsSkeleton
            kind="rows"
            :count="10"
            :round="kind.detail === 'artist'"
            affinity />
        </template>
        <RankRows
          :query="query"
          :items="rankings.data.value?.items ?? []"
          :catalog="kind"
          :locale="locale"
          affinity />
      </QueryState>
    </StatsSection>
  </div>
</template>

<style scoped>
.affinity-hero :deep(.title-row:has(+ .empty)) {
  margin-bottom: 8px;
}

.affinity-hero :deep(.empty) {
  font-size: 15px;
  font-weight: 400;
}

.affinity-setup,
.affinity-results {
  border-block-start: 1px solid var(--line);
}

.affinity-setup summary {
  padding: 10px 28px;
  color: var(--muted);
  cursor: pointer;
}

@media (max-width: 900px) {
  .affinity-setup summary {
    padding-inline: 16px;
  }
}

.affinity-people,
.affinity-options {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 18px;
}

.affinity-people label,
.affinity-options label {
  display: flex;
  gap: 8px;
  align-items: center;
}

.affinity-person-skeleton {
  block-size: 1lh;
}

.affinity-options button:disabled {
  opacity: 0.5;
}
</style>
