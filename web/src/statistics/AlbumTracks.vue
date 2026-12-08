<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query";
import { computed, watch } from "vue";
import type { LocationQueryRaw } from "vue-router";

import { spotifyUrl } from "../history/listens";
import { isSpotifyTrack, type PlaybackActions } from "../playback/actions";
import TrackActionMenu from "../playback/TrackActionMenu.vue";
import { catalog, formatDuration } from "./model";
import type { useStatistics } from "./queries";
import QueryState from "./QueryState.vue";
import { useStatisticsLinks } from "./share";
import StatsSection from "./StatsSection.vue";
import StatsSkeleton from "./StatsSkeleton.vue";

const props = defineProps<{
  id: string;
  context: ReturnType<typeof useStatistics>;
  query: LocationQueryRaw;
  // Owner-only track actions. Shared pages leave them out.
  playback?: PlaybackActions;
}>();
const emit = defineEmits<{ refreshed: [] }>();
const { itemLocation } = useStatisticsLinks();
const { data, dataUpdatedAt, isPending, isError, refetch } = useQuery(
  computed(() => {
    const { context, id } = props;
    return {
      queryKey: [...context.sessionScope.value, "album-tracklist", id],
      enabled: context.enabled.value,
      staleTime: 0,
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        context.request(
          signal,
          context.client.getAlbumTracklist({ albumId: id }, { signal }),
        ),
    };
  }),
);
watch(dataUpdatedAt, () => {
  if (!props.context.shared && data.value?.complete) emit("refreshed");
});
</script>

<template>
  <StatsSection title="Album tracklist" class="stats-detail-section">
    <QueryState
      subject="album tracklist"
      :pending="isPending"
      :failed="isError"
      :empty="!data?.tracks.length"
      empty-text="No tracks are available for this release."
      @retry="refetch()">
      <template #loading><StatsSkeleton kind="list" :count="8" /></template>
      <p v-if="!data?.complete" class="stats-message">
        Showing tracks available in the local catalog.
      </p>
      <ol
        class="release-tracks"
        :class="{ 'release-tracks-actions': playback?.enabled.value }"
        role="list">
        <li v-for="(track, index) in data?.tracks" :key="index">
          <span class="num" aria-hidden="true"
            >{{ track.disc > 1 ? `${track.disc}.` : ""
            }}{{ track.number || index + 1 }}</span
          >
          <div>
            <RouterLink
              v-if="track.recordingId"
              :to="itemLocation(catalog[0], track.recordingId, query)">
              {{ track.name || track.id }}
            </RouterLink>
            <a
              v-else
              :href="spotifyUrl('track', track.id)"
              target="_blank"
              rel="noopener noreferrer">
              {{ track.name || track.id }}
            </a>
            <small v-if="track.artists.some((artist) => artist.name)">
              {{
                track.artists
                  .map((artist) => artist.name)
                  .filter(Boolean)
                  .join(", ")
              }}
            </small>
          </div>
          <span class="num">{{
            formatDuration(track.durationMs, context.locale.value)
          }}</span>
          <template v-if="playback?.enabled.value">
            <TrackActionMenu
              v-if="isSpotifyTrack(track.id)"
              :name="track.name || 'Unknown track'"
              :playing="playback.playing.value"
              @action="
                (action, opener) => playback?.run(action, [track.id], opener)
              " />
            <span v-else aria-hidden="true"></span>
          </template>
        </li>
      </ol>
    </QueryState>
  </StatsSection>
</template>

<style scoped>
.release-tracks {
  list-style: none;
  padding: 0;
  margin: 0;
}
.release-tracks li {
  display: grid;
  grid-template-columns: 2rem minmax(0, 1fr) auto;
  gap: 12px;
  align-items: start;
  padding: 10px 0;
  border-bottom: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.release-tracks-actions li {
  grid-template-columns: 2rem minmax(0, 1fr) auto 40px;
  align-items: center;
}
.release-tracks small {
  display: block;
  color: var(--muted);
}
</style>
