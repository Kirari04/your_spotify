<script setup lang="ts">
import { computed } from "vue";
import { useRoute, useRouter } from "vue-router";

import PageHero from "../components/PageHero.vue";
import { timeZoneOrLocal } from "../history/period";
import { usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import PlaylistAction from "../playback/PlaylistAction.vue";
import { catalog, itemLocation } from "../statistics/model";
import QueryState from "../statistics/QueryState.vue";
import InsightSection from "./InsightSection.vue";
import InsightSkeleton from "./InsightSkeleton.vue";
import InsightSkeletonSection from "./InsightSkeletonSection.vue";
import StoryEras from "./StoryEras.vue";
import StoryFavorites from "./StoryFavorites.vue";
import {
  eraLabel,
  eraShare,
  monthIndex,
  monthLabel,
  quietWindows,
  topLocation,
} from "./storyModel";
import StoryPhaseRows from "./StoryPhaseRows.vue";
import { useStory, useStorySession } from "./storyQueries";

import "./story.css";

const route = useRoute();
const router = useRouter();
const context = useStorySession();
const { locale, day, user } = context;
const playback = usePlaybackActions(() => user.value);
const [songs, artists] = catalog;
const previewLimit = 10;
const fullLimit = 100;
const view = computed(() => {
  const requested = route.query.list;
  return requested === "forgotten" ||
    requested === "loyal" ||
    requested === "hooks"
    ? requested
    : undefined;
});
const quiet = computed(
  () =>
    quietWindows.find(({ value }) => value === route.query.since) ??
    quietWindows[1],
);
const category = computed(() =>
  route.query.tab === "artists" ? artists : songs,
);
const { data, isPending, isError, isPlaceholderData, refetch } = useStory(
  context,
  () => quiet.value.days,
  () => (view.value ? fullLimit : previewLimit + 1),
);
const responseZone = computed(() =>
  timeZoneOrLocal(data.value?.timezone || context.zone.value),
);
const lead = computed(() =>
  data.value?.artistEras.filter(({ era, artist }) => era && artist).at(-1),
);
const leadEra = computed(() => lead.value?.era);
const leadIsCurrent = computed(
  () =>
    leadEra.value &&
    monthIndex(leadEra.value.lastMonth) >= monthIndex(day.value) - 1,
);
const titles = {
  forgotten: "Forgotten favorites",
  loyal: "Always there",
  hooks: "Your hooks",
};
const title = computed(() => (view.value ? titles[view.value] : "Your story"));

const groups = computed(() => [
  {
    title: "Songs",
    loyalTitle: "Evergreen songs",
    catalog: songs,
    forgotten: data.value?.forgottenTracks ?? [],
    loyal: data.value?.loyalTracks ?? [],
  },
  {
    title: "Artists",
    loyalTitle: "Loyal artists",
    catalog: artists,
    forgotten: data.value?.forgottenArtists ?? [],
    loyal: data.value?.loyalArtists ?? [],
  },
]);
const favorites = computed(() =>
  groups.value.find((group) => group.catalog === category.value)!,
);
const yearlyHooks = computed(() =>
  [...(data.value?.hookYears ?? [])]
    .sort((a, b) => b.year - a.year)
    .map(({ year, hooks }) => ({ year, hooks: hooks.slice(0, 3) })),
);
const longest = computed(() =>
  Math.max(
    1,
    ...(view.value === "hooks"
      ? (data.value?.hooks ?? [])
      : yearlyHooks.value.flatMap(({ hooks }) => hooks)
    ).map(({ weeks }) => weeks),
  ),
);
// Never build a playlist from an answer that is about to be replaced.
const skeletonCount = (rows: unknown[], limit: number) =>
  Math.min(limit, Math.max(rows.length, 3));
const noForgotten = computed(
  () =>
    `Nothing you played 10 times or more has been quiet for ${quiet.value.label}.`,
);

function storyLocation(
  list?: typeof view.value,
  tab?: string,
  since: string = quiet.value.value,
) {
  return { name: "story", query: { since, list, tab } };
}

function yearLink(year: number) {
  const recap = { path: "/recap", query: { year: String(year) } };
  return router.resolve(recap).name === "not-found"
    ? {
        to: topLocation("songs", `${year}-01-01`, `${year}-12-31`),
        label: `Top songs of ${year}`,
      }
    : { to: recap, label: `Recap for ${year}` };
}
</script>

<template>
  <div class="stats-page story-page">
    <RouterLink v-if="view" :to="storyLocation()" class="story-back story-link"
      >← Your story</RouterLink
    >
    <PageHero
      class="story-lead story-artist-hero"
      :title="title"
      :cover="view ? undefined : lead?.artist?.imageUrl"
      :name="view ? undefined : lead?.artist?.name"
      :to="
        !view && lead?.artist?.id
          ? itemLocation(artists, lead.artist.id)
          : undefined
      "
      :loading="isPending && !view">
      <template v-if="!view && leadEra" #meta>
        {{
          leadIsCurrent
            ? `Your era since ${monthLabel(leadEra.firstMonth, locale)}`
            : `Your latest era, ${eraLabel(leadEra, locale)}`
        }}
        <template v-if="leadEra.totalListens">
          · {{ eraShare(leadEra, locale) }} of your listening</template
        >
        <template v-if="lead?.topTrack?.id">
          · mostly
          <RouterLink
            class="story-link"
            :to="itemLocation(songs, lead.topTrack.id)"
            >{{ lead.topTrack.name }}</RouterLink
          >
        </template>
      </template>
    </PageHero>
    <div v-if="isError" class="story-state">
      <QueryState failed subject="your story" @retry="refetch()" />
    </div>
    <QueryState v-else-if="isPending" pending subject="your story">
      <template #loading>
        <div class="insight-skeleton story-skeleton">
          <template v-if="!view">
            <InsightSkeletonSection title="Eras" class="story-rule">
              <InsightSkeleton kind="note" full />
              <InsightSkeleton kind="eras" />
            </InsightSkeletonSection>
            <InsightSkeletonSection
              title="Forgotten favorites"
              :controls="1"
              class="story-rule">
              <InsightSkeleton kind="note" full />
            </InsightSkeletonSection>
            <div class="stats-columns story-columns">
              <InsightSkeletonSection
                v-for="group in groups"
                :key="group.title"
                :title="group.title"
                :controls="1">
                <InsightSkeleton
                  kind="story"
                  :count="previewLimit"
                  :round="group.catalog === artists" />
              </InsightSkeletonSection>
            </div>
            <InsightSkeletonSection
              title="Your hooks over the years"
              :controls="1"
              class="story-rule">
              <InsightSkeleton kind="note" full />
              <InsightSkeleton kind="phases" :count="3" />
            </InsightSkeletonSection>
          </template>
          <InsightSkeletonSection
            v-else
            :title="view === 'hooks' ? 'Strongest phases' : category.label"
            :controls="1"
            class="story-rule">
            <InsightSkeleton
              :kind="view === 'hooks' ? 'phases' : 'story'"
              :count="previewLimit"
              :round="view !== 'hooks' && category === artists" />
          </InsightSkeletonSection>
        </div>
      </template>
    </QueryState>
    <div v-else class="story-body">
      <StoryEras v-if="!view && data" :story="data" :locale="locale" />
      <InsightSection
        v-if="!view || view === 'forgotten'"
        title="Forgotten favorites"
        class="story-rule">
        <template #controls>
          <nav class="story-controls" aria-label="Time since last play">
            <RouterLink
              v-for="window in quietWindows"
              :key="window.value"
              :to="
                storyLocation(
                  view,
                  view ? category.path : undefined,
                  window.value,
                )
              "
              :aria-current="quiet.value === window.value ? 'true' : undefined"
              >{{ window.label }}</RouterLink
            >
          </nav>
        </template>
        <p class="stats-message">
          Your most played songs and artists that you have not played for
          {{ quiet.label }}.
        </p>
        <p class="stats-sr-only" role="status">
          {{ isPlaceholderData ? "Loading forgotten favorites…" : "" }}
        </p>
      </InsightSection>
      <div v-if="!view" class="stats-columns story-columns">
        <InsightSection
          v-for="group in groups"
          :key="group.title"
          :title="group.title"
          :link="
            group.forgotten.length > previewLimit
              ? storyLocation('forgotten', group.catalog.path)
              : undefined
          "
          :link-label="`See all forgotten ${group.title.toLowerCase()}`">
          <template v-if="group.catalog === songs" #controls>
            <PlaylistAction
              :user="user"
              :pending="isPlaceholderData"
              :track-ids="
                group.forgotten
                  .slice(0, previewLimit)
                  .map(({ item }) => item?.id ?? '')
              "
              label="Create playlist from forgotten songs" />
          </template>
          <InsightSkeleton
            v-if="isPlaceholderData"
            kind="story"
            :count="skeletonCount(group.forgotten, previewLimit)"
            :round="group.catalog === artists" />
          <StoryFavorites
            :playback="playback"
            v-else-if="group.forgotten.length"
            :items="group.forgotten.slice(0, previewLimit)"
            :catalog="group.catalog"
            :locale="locale"
            :zone="responseZone" />
          <p v-else class="stats-message">{{ noForgotten }}</p>
        </InsightSection>
      </div>
      <InsightSection
        v-if="!view || view === 'hooks'"
        :title="view ? 'Strongest phases' : 'Your hooks over the years'"
        class="story-rule"
        :link="!view && data?.hooks.length ? storyLocation('hooks') : undefined"
        link-label="See all hooks">
        <template v-if="view === 'hooks'" #controls>
          <PlaylistAction
            :user="user"
            :pending="isPlaceholderData"
            :track-ids="(data?.hooks ?? []).map(({ item }) => item?.id ?? '')"
            label="Create playlist from your hooks" />
        </template>
        <p class="stats-message">
          The songs that took over, strongest first. The bars show how many
          weeks each song held you.
        </p>
        <template v-if="!view && yearlyHooks.length">
          <section
            v-for="{ year, hooks } in yearlyHooks"
            :key="year"
            class="story-year">
            <h3 class="num">
              <RouterLink
                class="story-link"
                :to="yearLink(year).to"
                :aria-label="yearLink(year).label"
                >{{ year }}</RouterLink
              >
            </h3>
            <StoryPhaseRows
              :playback="playback"
              :phases="hooks"
              :longest="longest"
              :locale="locale" />
          </section>
        </template>
        <QueryState
          v-else
          :pending="Boolean(view && isPlaceholderData)"
          :empty="!data?.hooks.length"
          subject="hooks"
          empty-text="No song has hooked you yet.">
          <template #loading>
            <InsightSkeleton
              kind="phases"
              :count="skeletonCount(data?.hooks ?? [], fullLimit)" />
          </template>
          <StoryPhaseRows
            :playback="playback"
            :phases="data?.hooks ?? []"
            :longest="longest"
            :locale="locale" />
        </QueryState>
      </InsightSection>
      <InsightSection
        v-if="!view || view === 'loyal'"
        title="Always there"
        class="story-rule">
        <p class="stats-message">
          The songs and artists you played in the most different months. The
          small bars show your plays in each year.
        </p>
      </InsightSection>
      <div v-if="!view" class="stats-columns story-columns">
        <InsightSection
          v-for="group in groups"
          :key="group.title"
          :title="group.loyalTitle"
          :link="
            group.loyal.length > previewLimit
              ? storyLocation('loyal', group.catalog.path)
              : undefined
          "
          :link-label="`See all ${group.loyalTitle.toLowerCase()}`">
          <template v-if="group.catalog === songs" #controls>
            <PlaylistAction
              :user="user"
              :pending="isPlaceholderData"
              :track-ids="
                group.loyal
                  .slice(0, previewLimit)
                  .map(({ item }) => item?.id ?? '')
              "
              label="Create playlist from evergreen songs" />
          </template>
          <StoryFavorites
            :playback="playback"
            v-if="group.loyal.length"
            :items="group.loyal.slice(0, previewLimit)"
            :catalog="group.catalog"
            :locale="locale"
            :zone="responseZone"
            :first-month="data?.firstMonth"
            :last-month="data?.lastMonth" />
          <p v-else class="stats-message">No listens yet.</p>
        </InsightSection>
      </div>
      <InsightSection
        v-if="view === 'forgotten' || view === 'loyal'"
        :title="category.label"
        class="story-rule">
        <template #controls>
          <PlaylistAction
            v-if="category === songs"
            :pending="isPlaceholderData"
            :user="user"
            :track-ids="
              (view === 'forgotten'
                ? favorites.forgotten
                : favorites.loyal
              ).map(({ item }) => item?.id ?? '')
            "
            :label="
              view === 'forgotten'
                ? 'Create playlist from forgotten songs'
                : 'Create playlist from evergreen songs'
            " />
          <nav class="story-controls" aria-label="Favorite category">
            <RouterLink
              v-for="option in [songs, artists]"
              :key="option.path"
              :to="storyLocation(view, option.path)"
              :aria-current="option.path === category.path ? 'true' : undefined"
              >{{ option.label }}</RouterLink
            >
          </nav>
        </template>
        <QueryState
          :pending="isPlaceholderData"
          :empty="!favorites[view].length"
          :subject="
            view === 'forgotten' ? 'forgotten favorites' : 'loyal favorites'
          "
          :empty-text="view === 'forgotten' ? noForgotten : 'No listens yet.'">
          <template #loading>
            <InsightSkeleton
              kind="story"
              :count="skeletonCount(favorites[view], fullLimit)"
              :round="category === artists" />
          </template>
          <StoryFavorites
            :playback="playback"
            :items="favorites[view]"
            :catalog="category"
            :locale="locale"
            :zone="responseZone"
            :first-month="data?.firstMonth"
            :last-month="data?.lastMonth" />
        </QueryState>
      </InsightSection>
    </div>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>

<style scoped>
.story-year {
  display: grid;
  grid-template-columns: 55px minmax(0, 1fr);
  gap: 12px;
  padding: 10px 0;
  border-block-end: 1px solid var(--line);
}
.story-year h3 {
  padding-top: 10px;
  font-size: 15px;
}
.story-state {
  margin-inline: 28px;
}
.story-skeleton > .stats-section {
  border-block-end: 0;
}
.story-body {
  animation: insight-fade 0.24s ease backwards;
}
@media (prefers-reduced-motion: reduce) {
  .story-body {
    animation: none;
  }
}
@media (max-width: 600px) {
  .story-year {
    grid-template-columns: minmax(0, 1fr);
    gap: 4px;
  }
  .story-state {
    margin-inline: 16px;
  }
}
</style>
