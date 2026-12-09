<script setup lang="ts">
import { Code, ConnectError } from "@connectrpc/connect";
import { mdiAccountMultipleOutline, mdiCheck, mdiPlus } from "@mdi/js";
import { useQuery } from "@tanstack/vue-query";
import {
  RadioGroupItem,
  RadioGroupRoot,
  ToggleGroupItem,
  ToggleGroupRoot,
} from "reka-ui";
import { computed, onBeforeUnmount, shallowRef, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import AccountAvatar from "../components/AccountAvatar.vue";
import { accountName } from "../components/accountIdentity";
import Icon from "../components/Icon.vue";
import LoadingSpinner from "../components/LoadingSpinner.vue";
import PageHero from "../components/PageHero.vue";
import SkeletonBlock from "../components/SkeletonBlock.vue";
import {
  RankingMetric,
  type RankedItem,
} from "../gen/yourspotify/v1/statistics_pb";
import { rangeLabel } from "../history/period";
import { usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import {
  affinityLocation,
  affinityModes,
  affinitySummary,
  comparablePeople,
  comparisonDelay,
  largestShare,
  noOverlap,
  periodPhrase,
  personColor,
  preselection,
  readAffinity,
  visibleItems,
  type AffinityChoice,
} from "./affinity";
import { emptyPeriod, type EmptyState } from "./emptyPeriod";
import { asListeningPeriod, catalog, keepSubject, subjectKey } from "./model";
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
const playback = usePlaybackActions(() => user.value);
const { itemLocation } = useStatisticsLinks();

const choice = computed(() =>
  readAffinity(route.params, route.query, user.value?.id),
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
const ownName = computed(() =>
  user.value ? accountName(user.value) : "Your account",
);
function personName(id: string) {
  if (id === user.value?.id) return "You";
  const person = people.value.find((item) => item.id === id);
  return person?.displayName.trim() || "Another listener";
}
function avatarName(id: string) {
  return id === user.value?.id ? ownName.value : personName(id);
}
function personImage(id: string) {
  if (id === user.value?.id) return user.value?.imageUrl;
  return people.value.find((item) => item.id === id)?.imageUrl;
}
const color = (id: string) => personColor(id, user.value?.id, people.value);

// Every change is a new address, so a comparison can be shared, reloaded
// and stepped through with back and forward.
let edited = false;
function change(next: Partial<AffinityChoice>) {
  edited = true;
  void router.push(
    affinityLocation({ ...choice.value, ...next }, { ...route.query }),
  );
}
function choosePeople(value: unknown) {
  const ids = Array.isArray(value) ? value.map(String) : [];
  change({ ids: comparablePeople(ids, people.value) });
}
function chooseKind(value: unknown) {
  const kind = catalog.find((item) => item.path === value);
  if (kind) change({ kind });
}
function chooseMode(value: unknown) {
  if (value === "minima" || value === "average") change({ mode: value });
}

let offered = false;
watch(
  people,
  (list) => {
    if (!collaborators.isSuccess.value) return;
    const ids = preselection(list, choice.value.ids, offered);
    offered = true;
    if (ids) {
      void router.replace(
        affinityLocation({ ...choice.value, ids }, { ...route.query }),
      );
    }
  },
  { immediate: true },
);

const label = computed(() =>
  rangeLabel(
    context.period.value,
    context.now.value,
    context.zone.value,
    context.weekStartsOn.value,
    locale.value,
  ),
);
const phrase = computed(() => periodPhrase(context.period.value, label.value));

// What the page should show now. It is only asked for once the address has
// stopped changing for a moment, so quick clicks ask once.
const wanted = computed(() => {
  if (!collaborators.isSuccess.value) return undefined;
  const ids = comparablePeople(choice.value.ids, people.value);
  if (!ids.length) return undefined;
  const [start, end] = context.requestBounds.value;
  return {
    start,
    end,
    ids,
    kind: choice.value.kind,
    mode: choice.value.mode,
    phrase: phrase.value,
  };
});
type Request = NonNullable<typeof wanted.value>;
const requestKey = (request?: Request) =>
  request
    ? subjectKey([
        request.start,
        request.end,
        request.kind.path,
        request.mode,
        request.ids,
      ])
    : "";
const openedPeriod = subjectKey([query.value]);
const settled = shallowRef<Request>();
let timer = 0;
watch(
  () => requestKey(wanted.value),
  () => {
    window.clearTimeout(timer);
    const delay = comparisonDelay({
      edited: edited || subjectKey([query.value]) !== openedPeriod,
      comparable: Boolean(wanted.value),
    });
    if (!delay) {
      settled.value = wanted.value;
      return;
    }
    timer = window.setTimeout(() => {
      settled.value = wanted.value;
    }, delay);
  },
  { immediate: true },
);
onBeforeUnmount(() => window.clearTimeout(timer));
const waiting = computed(
  () => requestKey(wanted.value) !== requestKey(settled.value),
);

const rankings = useQuery(
  computed(() => {
    const request = settled.value;
    // Any earlier comparison of this viewer stays on screen while the next
    // one loads.
    const subject = [...context.sessionScope.value, "affinity"];
    return {
      queryKey: [
        ...subject,
        request?.start,
        request?.end,
        request?.kind.kind,
        request?.mode,
        request?.ids,
      ],
      enabled: Boolean(user.value && request),
      meta: { subject: subjectKey(subject) },
      placeholderData: keepSubject(subject),
      staleTime: 0,
      queryFn: async ({ signal }: { signal: AbortSignal }) => {
        const response = await statisticsRequest(
          signal,
          statisticsClient.getCollaborativeTop(
            {
              period: asListeningPeriod(request!.start, request!.end),
              kind: request!.kind.kind,
              userIds: [user.value?.id ?? "", ...request!.ids],
              useMinimum: request!.mode === "minima",
              limit: 50,
            },
            { signal },
          ),
        );
        return { request: request!, response };
      },
    };
  }),
);
const result = computed(() =>
  settled.value ? rankings.data.value : undefined,
);
const shown = computed(() => result.value?.request);
const shownKind = computed(() => shown.value?.kind ?? choice.value.kind);
const items = computed(() =>
  result.value
    ? visibleItems(result.value.response.items, result.value.request.mode)
    : [],
);
const largest = computed(() => largestShare(items.value));
const lead = computed(() => items.value[0]);
const busy = computed(
  () =>
    Boolean(result.value) &&
    (waiting.value || rankings.isPlaceholderData.value),
);
const firstLoad = computed(
  () => Boolean(settled.value) && !result.value && !rankings.isError.value,
);
const rankingUnavailable = computed(
  () =>
    rankings.isError.value &&
    ConnectError.from(rankings.error.value).code === Code.PermissionDenied,
);
const summary = computed(() =>
  shown.value && result.value
    ? affinitySummary({
        names: shown.value.ids.map(personName),
        shared: result.value.response.sharedCount,
        kind: shown.value.kind,
        phrase: shown.value.phrase,
        locale: locale.value,
      })
    : "",
);
const emptyState = computed<EmptyState | undefined>(() => {
  if (!shown.value || !result.value) return undefined;
  const wider = emptyPeriod(context.period.value, {
    now: context.now.value,
    zone: context.zone.value,
    weekStartsOn: context.weekStartsOn.value,
    locale: locale.value,
  }).actions[0];
  const state = noOverlap({
    names: shown.value.ids.map(personName),
    kind: shown.value.kind,
    mode: shown.value.mode,
    phrase: shown.value.phrase,
    played: result.value.response.items.length > 0,
    wider,
    locale: locale.value,
  });
  return {
    title: state.title,
    detail: state.detail,
    actions: state.actions.map((action) => ({
      label: action.label,
      select: () =>
        "period" in action
          ? context.changePeriod(action.period)
          : change(action.choice),
    })),
  };
});
const sectionTitle = computed(() => {
  const things = shownKind.value.label.toLowerCase();
  return (shown.value?.mode ?? choice.value.mode) === "average"
    ? `Blended ${things}`
    : `Shared ${things}`;
});
const modeDescription = computed(
  () =>
    affinityModes.find((mode) => mode.id === choice.value.mode)!.description,
);

function plays(value: bigint) {
  return `${value.toLocaleString(locale.value)} ${value === 1n ? "play" : "plays"}`;
}
function listenerTitle(item: RankedItem, index: number) {
  const listener = item.listeners[index];
  const share = listener.share.toLocaleString(locale.value, {
    style: "percent",
    maximumFractionDigits: 1,
  });
  const whose = listener.userId === user.value?.id ? "your" : "their";
  return `${personName(listener.userId)}: ${plays(listener.listens)}, ${share} of ${whose} listening`;
}
function barWidth(share: number) {
  if (!largest.value || share <= 0) return "0%";
  // A listen always shows, however small next to the largest share.
  return `${Math.max((share / largest.value) * 100, 4)}%`;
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
        'stats-artist-hero': shownKind.detail === 'artist',
        'stats-busy': busy,
      }"
      :loading="firstLoad"
      empty="Compare your listening with other people.">
      <template #controls><StatsPeriod :context="context" /></template>
      <template v-if="lead && shown" #meta>
        <RouterLink
          v-if="lead.id"
          class="stats-hero-link"
          :to="itemLocation(shown.kind, lead.id, query)"
          >{{
            shown.mode === "minima"
              ? `The ${shown.kind.singular.toLowerCase()} you share most`
              : "Top of your blend"
          }}</RouterLink
        >
        · {{ ["You", ...shown.ids.map(personName)].join(", ") }}
      </template>
    </PageHero>

    <section class="affinity-controls" aria-label="Comparison">
      <div class="affinity-field affinity-people-field">
        <span id="affinity-people-label" class="affinity-label">People</span>
        <QueryState
          subject="listeners"
          :pending="collaborators.isPending.value"
          :failed="collaborators.isError.value && !unavailable"
          :empty="!people.length"
          :empty-text="
            unavailable
              ? 'Affinity is unavailable for this account.'
              : 'No one else on this instance to compare with yet.'
          "
          @retry="collaborators.refetch()">
          <template #loading>
            <div class="affinity-people">
              <SkeletonBlock
                v-for="width in [84, 96, 72, 112]"
                :key="width"
                class="affinity-person-skeleton"
                :style="{ inlineSize: `${width}px` }" />
            </div>
          </template>
          <div class="affinity-people">
            <span
              class="affinity-person affinity-you"
              :title="`${ownName} (you) is always included`"
              :style="{ '--person': color(user?.id ?? '') }">
              <AccountAvatar :name="ownName" :src="user?.imageUrl" :size="24" />
              <span class="affinity-person-name">You</span>
            </span>
            <ToggleGroupRoot
              type="multiple"
              class="affinity-people-group"
              aria-labelledby="affinity-people-label"
              :model-value="choice.ids"
              @update:model-value="choosePeople">
              <ToggleGroupItem
                v-for="person in people"
                :key="person.id"
                :value="person.id"
                class="affinity-person"
                :style="{ '--person': color(person.id) }">
                <AccountAvatar
                  :name="personName(person.id)"
                  :src="person.imageUrl"
                  :size="24" />
                <span class="affinity-person-name">{{
                  personName(person.id)
                }}</span>
                <Icon
                  class="affinity-person-mark"
                  :path="choice.ids.includes(person.id) ? mdiCheck : mdiPlus"
                  :size="16" />
              </ToggleGroupItem>
            </ToggleGroupRoot>
          </div>
        </QueryState>
      </div>

      <div v-if="people.length" class="affinity-options">
        <div class="affinity-field">
          <span id="affinity-kind-label" class="affinity-label">Compare</span>
          <RadioGroupRoot
            class="affinity-segments"
            orientation="horizontal"
            aria-labelledby="affinity-kind-label"
            :model-value="choice.kind.path"
            @update:model-value="chooseKind">
            <RadioGroupItem
              v-for="item in catalog"
              :key="item.path"
              :value="item.path"
              class="affinity-segment">
              {{ item.label }}
            </RadioGroupItem>
          </RadioGroupRoot>
        </div>
        <div class="affinity-field">
          <span id="affinity-mode-label" class="affinity-label">Rank</span>
          <div class="affinity-mode">
            <RadioGroupRoot
              class="affinity-segments"
              orientation="horizontal"
              aria-labelledby="affinity-mode-label"
              aria-describedby="affinity-mode-description"
              :model-value="choice.mode"
              @update:model-value="chooseMode">
              <RadioGroupItem
                v-for="mode in affinityModes"
                :key="mode.id"
                :value="mode.id"
                class="affinity-segment">
                {{ mode.label }}
              </RadioGroupItem>
            </RadioGroupRoot>
            <p id="affinity-mode-description" class="affinity-hint">
              {{ modeDescription }}
            </p>
          </div>
        </div>
      </div>
    </section>

    <StatsSection
      v-if="settled || result"
      :title="sectionTitle"
      class="affinity-results"
      :busy="busy">
      <template #controls>
        <span v-if="busy" class="affinity-updating" aria-hidden="true">
          <LoadingSpinner /> Updating
        </span>
      </template>
      <QueryState
        subject="shared rankings"
        :pending="firstLoad"
        :failed="rankings.isError.value && !rankingUnavailable"
        :empty="!items.length"
        :empty-state="rankingUnavailable ? undefined : emptyState"
        :heading-level="3"
        empty-text="These listeners are unavailable for comparison."
        @retry="rankings.refetch()">
        <template #loading>
          <StatsSkeleton
            kind="rows"
            :count="8"
            :round="shownKind.detail === 'artist'" />
        </template>
        <p class="affinity-summary" role="status">{{ summary }}</p>
        <RankRows
          class="affinity-rows"
          :playback="playback"
          :query="query"
          :items="items"
          :catalog="shownKind"
          :locale="locale">
          <template #value="{ item }">
            <span v-if="item.listeners.length" class="affinity-listeners">
              <span
                v-for="(listener, index) in item.listeners"
                :key="listener.userId"
                class="affinity-listener"
                :title="listenerTitle(item, index)"
                :style="{ '--person': color(listener.userId) }">
                <AccountAvatar
                  :name="avatarName(listener.userId)"
                  :src="personImage(listener.userId)"
                  :size="16" />
                <span class="affinity-bar" aria-hidden="true">
                  <span
                    :style="{ inlineSize: barWidth(listener.share) }"></span>
                </span>
                <span class="affinity-plays num" aria-hidden="true">{{
                  listener.listens.toLocaleString(locale)
                }}</span>
                <span class="stats-sr-only"
                  >{{ personName(listener.userId) }}:
                  {{ plays(listener.listens) }}.</span
                >
              </span>
            </span>
            <span v-else class="stats-row-value num">{{
              plays(item.total?.listens ?? 0n)
            }}</span>
          </template>
        </RankRows>
      </QueryState>
    </StatsSection>
    <section
      v-else-if="people.length && collaborators.isSuccess.value"
      class="stats-empty affinity-prompt"
      aria-labelledby="affinity-prompt-title">
      <span class="stats-empty-icon"
        ><Icon :path="mdiAccountMultipleOutline" :size="22"
      /></span>
      <h2 id="affinity-prompt-title" class="stats-empty-title">
        Who do you want to compare with?
      </h2>
      <p>
        Pick one or more people above. What you listen to in common shows up
        here straight away.
      </p>
    </section>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>

<style scoped>
.affinity-hero :deep(.hero-body:has(> .empty)) {
  padding-top: 0;
}

.affinity-hero :deep(.empty) {
  font-size: 15px;
  font-weight: 400;
}

.affinity-controls {
  display: grid;
  gap: 14px;
  padding: 18px 28px;
  border-block: 1px solid var(--line);
}

.affinity-options {
  display: flex;
  flex-wrap: wrap;
  gap: 14px 36px;
}

.affinity-field {
  display: grid;
  grid-template-columns: 72px minmax(0, 1fr);
  align-items: start;
  column-gap: 12px;
  min-width: 0;
}

.affinity-options .affinity-field {
  grid-template-columns: auto minmax(0, 1fr);
}

.affinity-label {
  display: flex;
  align-items: center;
  min-height: 36px;
  color: var(--muted);
  font-size: 13px;
  font-weight: 600;
}

.affinity-options .affinity-field:first-child .affinity-label {
  min-width: 72px;
}

.affinity-people {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}

/* The chips wrap together with "You" as one row. */
.affinity-people-group {
  display: contents;
}

.affinity-person {
  --person: var(--series-1);
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  max-width: 100%;
  min-height: 36px;
  padding: 0 12px 0 5px;
  border: 1px solid var(--line);
  border-radius: 999px;
  background: var(--surface);
  color: var(--text);
  font: inherit;
  font-size: 14px;
  cursor: pointer;
  -webkit-tap-highlight-color: transparent;
}

.affinity-person :deep(.account-avatar) {
  box-shadow: 0 0 0 2px var(--surface);
}

.affinity-person-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.affinity-person-mark {
  flex: none;
  margin-inline-start: -2px;
  color: var(--muted);
}

.affinity-person[data-state="on"],
.affinity-you {
  border-color: color-mix(in srgb, var(--person) 60%, var(--line));
  background: color-mix(in srgb, var(--person) 14%, var(--surface));
}

.affinity-person[data-state="on"] :deep(.account-avatar),
.affinity-you :deep(.account-avatar) {
  box-shadow:
    0 0 0 2px var(--surface),
    0 0 0 4px var(--person);
}

.affinity-person[data-state="on"] .affinity-person-mark {
  color: var(--text);
}

.affinity-you {
  padding-inline-end: 14px;
  font-weight: 600;
  cursor: default;
}

.affinity-person:focus-visible,
.affinity-segment:focus-visible {
  outline: 2px solid color-mix(in srgb, var(--text) 55%, var(--tint));
  outline-offset: 2px;
}

@media (hover: hover) {
  .affinity-person:not(.affinity-you):hover {
    border-color: color-mix(in srgb, var(--person) 60%, var(--line));
  }
  .affinity-segment:not([data-state="checked"]):hover {
    color: var(--text);
    background: color-mix(in srgb, var(--text) 9%, transparent);
  }
}

.affinity-person-skeleton {
  block-size: 36px;
  border-radius: 999px;
}

/* A segmented control, drawn like the theme choice in the account menu */
.affinity-segments {
  display: inline-grid;
  grid-auto-columns: minmax(0, 1fr);
  grid-auto-flow: column;
  gap: 2px;
  padding: 2px;
  border-radius: var(--radius);
  background: color-mix(in srgb, var(--text) 6%, transparent);
}

.affinity-segment {
  min-width: 0;
  min-height: 32px;
  padding: 4px 14px;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  color: var(--muted);
  font: inherit;
  font-size: 13px;
  white-space: nowrap;
  cursor: pointer;
  -webkit-tap-highlight-color: transparent;
}

.affinity-segment[data-state="checked"] {
  background: var(--text);
  color: var(--bg);
}

.affinity-mode {
  display: grid;
  justify-items: start;
  gap: 6px;
  min-width: 0;
}

.affinity-hint {
  max-width: 46ch;
  margin: 0;
  color: var(--muted);
  font-size: 13px;
  line-height: 1.4;
}

.affinity-updating {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--muted);
  font-size: 12px;
}

.affinity-summary {
  margin: -4px 0 10px;
  color: var(--muted);
  font-size: 14px;
}

.affinity-listeners {
  display: grid;
  gap: 3px;
  min-width: 132px;
}

.affinity-listener {
  display: grid;
  grid-template-columns: 16px minmax(48px, 1fr) 4ch;
  align-items: center;
  gap: 6px;
  color: var(--muted);
  font-size: 12px;
}

.affinity-listener :deep(.account-avatar) {
  box-shadow: 0 0 0 1.5px var(--person);
  font-size: 9px;
}

.affinity-bar {
  height: 6px;
  overflow: hidden;
  border-radius: 3px;
  background: color-mix(in srgb, var(--text) 8%, transparent);
}

.affinity-bar > span {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--person);
}

.affinity-plays {
  text-align: end;
}

.affinity-prompt {
  border-block-end: 1px solid var(--line);
}

@media (prefers-reduced-motion: no-preference) {
  .affinity-person,
  .affinity-segment {
    transition:
      background-color var(--motion-fast) ease,
      border-color var(--motion-fast) ease,
      color var(--motion-fast) ease;
  }
  .affinity-bar > span {
    transition: inline-size 320ms var(--ease-out);
  }
}

@media (pointer: coarse) {
  .affinity-label {
    min-height: 44px;
  }
  .affinity-person {
    min-height: 44px;
  }
  .affinity-segment {
    min-height: 40px;
  }
}

@media (max-width: 900px) {
  .affinity-controls {
    padding: 16px;
  }
}

@media (max-width: 640px) {
  .affinity-field,
  .affinity-options .affinity-field {
    grid-template-columns: minmax(0, 1fr);
    row-gap: 6px;
  }
  .affinity-label {
    min-height: 0;
  }
  .affinity-options {
    display: grid;
  }
  .affinity-segments {
    display: grid;
  }
  .affinity-mode {
    justify-items: stretch;
  }
  /* The bars move under the name, so long names keep their room. */
  .affinity-rows :deep(.stats-row) {
    grid-template-columns: 2ch 34px minmax(0, 1fr);
    row-gap: 6px;
  }
  /* The play layer stretches its rows over the same height, so the
     artwork stays over the cover. */
  .affinity-rows :deep(.stats-row-rank),
  .affinity-rows :deep(.stats-row-cover) {
    grid-row: span 2;
  }
  .affinity-listeners {
    grid-column: 3 / -1;
    min-width: 0;
    max-width: 260px;
  }
}
</style>
