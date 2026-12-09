<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query";
import { computed, watch } from "vue";
import { RouterLink, type LocationQueryRaw } from "vue-router";

import type { AlbumTracklistEntry } from "../gen/yourspotify/v1/statistics_pb";
import { spotifyUrl } from "../history/listens";
import { isSpotifyTrack, type PlaybackActions } from "../playback/actions";
import { canPlayArtwork } from "../playback/artwork";
import PlayableNumber from "../playback/PlayableNumber.vue";
import TrackActionMenu from "../playback/TrackActionMenu.vue";
import { catalog, formatDuration, formatSpokenDuration } from "./model";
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

// Tracks on later discs carry the disc number, as in 2.1.
function trackNumber(track: AlbumTracklistEntry, index: number) {
  return `${track.disc > 1 ? `${track.disc}.` : ""}${track.number || index + 1}`;
}

function artists(track: AlbumTracklistEntry) {
  return track.artists.map((artist) => artist.name).filter(Boolean);
}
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
      <ol class="stats-ranked album-tracks" role="list">
        <li
          v-for="(track, index) in data?.tracks"
          :key="index"
          :class="{
            'stats-row-with-actions': playback?.enabled.value,
            'stats-row-playable playable-number-host': canPlayArtwork(
              playback,
              track.id,
            ),
          }">
          <!-- The play control takes the number's place, outside the row link. -->
          <span
            v-if="canPlayArtwork(playback, track.id)"
            class="stats-row stats-play-layer">
            <PlayableNumber
              class="stats-play"
              :number="trackNumber(track, index)"
              :name="track.name"
              :artists="artists(track)"
              :busy="playback?.playing.value"
              @play="playback?.run('play', [track.id])" />
          </span>
          <component
            :is="track.recordingId ? RouterLink : 'a'"
            class="stats-row"
            v-bind="
              track.recordingId
                ? { to: itemLocation(catalog[0], track.recordingId, query) }
                : {
                    href: spotifyUrl('track', track.id),
                    target: '_blank',
                    rel: 'noopener noreferrer',
                  }
            ">
            <span class="stats-row-rank num" aria-hidden="true">{{
              canPlayArtwork(playback, track.id)
                ? ""
                : trackNumber(track, index)
            }}</span>
            <span class="stats-row-name">
              <strong>{{ track.name || track.id || "Unknown track" }}</strong>
              <small v-if="artists(track).length">{{
                artists(track).join(", ")
              }}</small>
            </span>
            <span class="stats-row-value num">
              <span aria-hidden="true">{{
                formatDuration(track.durationMs, context.locale.value)
              }}</span>
              <span class="stats-sr-only">{{
                formatSpokenDuration(track.durationMs, context.locale.value)
              }}</span>
            </span>
          </component>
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
/* Without artwork the number takes the rank and cover columns, so titles
   line up with the ranking lists on the same page. */
.album-tracks .stats-row {
  grid-template-columns: calc(2ch + 46px) minmax(0, 1fr) max-content;
}
.album-tracks .stats-row-rank {
  text-align: center;
}
</style>
