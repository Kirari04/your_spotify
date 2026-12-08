<script setup lang="ts">
import {
  mdiDotsVertical,
  mdiMusicNote,
  mdiPlay,
  mdiPlaylistPlay,
  mdiPlaylistPlus,
} from "@mdi/js";
import {
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuLabel,
  ContextMenuPortal,
  ContextMenuRoot,
  ContextMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuRoot,
  DropdownMenuTrigger,
} from "reka-ui";
import { computed, ref, watch } from "vue";

import Icon from "../components/Icon.vue";
import type { HistoryListen } from "../gen/yourspotify/v1/app_pb";
import { isSpotifyTrack, type TrackAction } from "../playback/actions";
import { duration, listenDate, listenedAt, spotifyUrl } from "./listens";

const props = defineProps<{
  listen: HistoryListen;
  zone: string;
  locale?: string;
  now: Date;
  active: boolean;
  selected: boolean;
  optionCount: number;
  disabled: boolean;
  changing?: boolean;
  playback: boolean;
  playing: boolean;
}>();
const emit = defineEmits<{
  select: [event: MouseEvent | KeyboardEvent];
  context: [];
  activate: [];
  clear: [];
  change: [group: boolean];
  navigate: [step: number];
  playCover: [];
  trackAction: [action: TrackAction, opener?: HTMLElement];
}>();

const contextOpen = ref(false);
const row = ref<HTMLElement>();
const options = ref<HTMLButtonElement>();
const inActions = ref(false);
const failedCover = ref(false);
watch(
  () => props.listen.coverUrl,
  () => {
    failedCover.value = false;
  },
);
const trackUrl = computed(() => spotifyUrl("track", props.listen.trackId));
const coverCanPlay = computed(
  () => props.playback && isSpotifyTrack(props.listen.trackId),
);
const timestamp = computed(() => listenDate(props.listen)?.toISOString());
const played = computed(() =>
  listenedAt(props.listen, props.zone, props.now, props.locale),
);
const trackName = computed(() => props.listen.trackName || "Unknown track");
const action = computed(() => (props.listen.removed ? "Restore" : "Remove"));

function openContext(open: boolean) {
  if (open) {
    row.value?.focus({ preventScroll: true });
    emit("context");
  }
  contextOpen.value = open;
}

function leaveRow(event: FocusEvent) {
  if (
    !(
      event.relatedTarget instanceof Node &&
      row.value?.contains(event.relatedTarget)
    )
  )
    inActions.value = false;
}

function activateRow(event: FocusEvent) {
  if (event.target === row.value) inActions.value = false;
  emit("activate");
}

function click(event: MouseEvent) {
  if (event.detail === 0 || (event as PointerEvent).pointerType === "touch")
    return;
  if (event.target instanceof Element && event.target.closest("a, button"))
    return;
  (event.currentTarget as HTMLElement).focus({ preventScroll: true });
  emit("select", event);
}

function keydown(event: KeyboardEvent) {
  if (event.key === "Escape") {
    event.preventDefault();
    if (inActions.value) {
      inActions.value = false;
      row.value?.focus();
    } else {
      emit("clear");
    }
    return;
  }
  if (event.target !== event.currentTarget) return;
  switch (event.key) {
    case " ":
    case "Enter":
      event.preventDefault();
      emit("select", event);
      break;
    case "F10":
      if (event.shiftKey) {
        event.preventDefault();
        openContext(true);
      }
      break;
    case "ContextMenu":
      event.preventDefault();
      openContext(true);
      break;
    case "F2": {
      event.preventDefault();
      const actions = row.value?.querySelectorAll<HTMLElement>(
        ".names a[href], .album-cell a[href], button",
      );
      const firstAction = Array.from(actions ?? []).find(
        (control) => control.getClientRects().length,
      );
      if (firstAction) {
        inActions.value = true;
        firstAction.focus();
      }
      break;
    }
    case "ArrowUp":
    case "ArrowDown":
      event.preventDefault();
      emit("navigate", event.key === "ArrowUp" ? -1 : 1);
      break;
  }
}
</script>

<template>
  <ContextMenuRoot
    :open="contextOpen"
    :press-open-delay="300"
    @update:open="openContext">
    <ContextMenuTrigger as-child>
      <div
        ref="row"
        class="history-grid history-row"
        :data-listen-id="listen.id"
        role="row"
        :aria-selected="selected"
        :aria-busy="changing || undefined"
        :tabindex="active ? 0 : -1"
        @focusin="activateRow"
        @focusout="leaveRow"
        @click="click"
        @keydown="keydown">
        <div role="gridcell" class="cover-cell">
          <component
            :is="coverCanPlay ? 'button' : trackUrl ? 'a' : 'span'"
            class="row-cover"
            v-bind="
              coverCanPlay
                ? {
                    type: 'button',
                    'aria-label': `Play ${trackName} on Spotify`,
                    'aria-disabled': playing,
                  }
                : {
                    href: trackUrl,
                    target: trackUrl ? '_blank' : undefined,
                    rel: trackUrl ? 'noopener noreferrer' : undefined,
                    'aria-label': trackUrl
                      ? `Open ${trackName} in Spotify`
                      : undefined,
                  }
            "
            :tabindex="
              coverCanPlay && inActions ? 0 : trackUrl ? -1 : undefined
            "
            @click.stop="coverCanPlay && !playing && $emit('playCover')">
            <img
              v-if="listen.coverUrl && !failedCover"
              :src="listen.coverUrl"
              alt=""
              loading="lazy"
              @error="failedCover = true" />
            <Icon v-else :path="mdiMusicNote" :size="18" />
            <Icon v-if="trackUrl" class="play" :path="mdiPlay" :size="22" />
          </component>
        </div>
        <div role="gridcell" class="names">
          <div class="truncate track-name" :title="trackName">
            <RouterLink
              v-if="listen.trackId"
              :to="{
                name: 'stats-item',
                params: { item: 'song', id: listen.trackId },
              }"
              :tabindex="inActions ? 0 : -1"
              >{{ trackName }}</RouterLink
            >
            <template v-else>{{ trackName }}</template>
          </div>
          <div
            v-if="listen.artists.length"
            class="subtitle truncate"
            :title="listen.artists.map((artist) => artist.name).join(', ')">
            <template v-for="(artist, index) in listen.artists" :key="index">
              <template v-if="index > 0">, </template>
              <RouterLink
                v-if="artist.id"
                :to="{
                  name: 'stats-item',
                  params: { item: 'artist', id: artist.id },
                }"
                :tabindex="inActions ? 0 : -1"
                >{{ artist.name }}</RouterLink
              >
              <template v-else>{{ artist.name }}</template>
            </template>
          </div>
          <div class="subtitle phone-date num">
            <time :datetime="timestamp">{{ played }}</time>
          </div>
        </div>
        <div
          role="gridcell"
          class="album-cell truncate"
          :title="listen.albumName">
          <RouterLink
            v-if="listen.albumId"
            :to="{
              name: 'stats-item',
              params: { item: 'album', id: listen.albumId },
            }"
            :tabindex="inActions ? 0 : -1"
            >{{ listen.albumName }}</RouterLink
          >
          <template v-else>{{ listen.albumName }}</template>
        </div>
        <div role="gridcell" class="duration-cell num">
          {{ duration(listen.durationMs) }}
        </div>
        <div role="gridcell" class="date-cell num">
          <time :datetime="timestamp">{{ played }}</time>
        </div>
        <div role="gridcell" class="options-cell">
          <DropdownMenuRoot>
            <DropdownMenuTrigger as-child>
              <button
                ref="options"
                type="button"
                class="icon-button options"
                :tabindex="inActions ? 0 : -1"
                :aria-label="`Options for ${trackName}`">
                <Icon :path="mdiDotsVertical" :size="20" />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuPortal>
              <DropdownMenuContent
                class="menu"
                align="end"
                :collision-padding="8">
                <DropdownMenuLabel class="menu-label">
                  {{
                    playback && optionCount > 1
                      ? `${optionCount} listens selected`
                      : trackName
                  }}
                </DropdownMenuLabel>
                <template v-if="playback">
                  <DropdownMenuItem
                    class="menu-item"
                    :disabled="playing"
                    @select="emit('trackAction', 'play', options)">
                    <Icon :path="mdiPlay" :size="18" /> Play
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    class="menu-item"
                    :disabled="playing"
                    @select="emit('trackAction', 'queue', options)">
                    <Icon :path="mdiPlaylistPlay" :size="18" /> Add to queue
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    class="menu-item"
                    @select="emit('trackAction', 'playlist', options)">
                    <Icon :path="mdiPlaylistPlus" :size="18" /> Add to playlist
                  </DropdownMenuItem>
                </template>
                <DropdownMenuItem v-if="trackUrl" as-child class="menu-item">
                  <a :href="trackUrl" target="_blank" rel="noopener noreferrer"
                    >Open in Spotify</a
                  >
                </DropdownMenuItem>
                <DropdownMenuItem
                  :class="['menu-item', { destructive: !listen.removed }]"
                  :disabled="disabled"
                  @select="emit('change', false)"
                  >{{ action }} listen</DropdownMenuItem
                >
              </DropdownMenuContent>
            </DropdownMenuPortal>
          </DropdownMenuRoot>
        </div>
      </div>
    </ContextMenuTrigger>

    <ContextMenuPortal>
      <ContextMenuContent class="menu" :collision-padding="8">
        <ContextMenuLabel class="menu-label">
          {{ optionCount > 1 ? `${optionCount} listens selected` : trackName }}
        </ContextMenuLabel>
        <template v-if="playback">
          <ContextMenuItem
            class="menu-item"
            :disabled="playing"
            @select="emit('trackAction', 'play', row)">
            <Icon :path="mdiPlay" :size="18" /> Play
          </ContextMenuItem>
          <ContextMenuItem
            class="menu-item"
            :disabled="playing"
            @select="emit('trackAction', 'queue', row)">
            <Icon :path="mdiPlaylistPlay" :size="18" /> Add to queue
          </ContextMenuItem>
          <ContextMenuItem
            class="menu-item"
            @select="emit('trackAction', 'playlist', row)">
            <Icon :path="mdiPlaylistPlus" :size="18" /> Add to playlist
          </ContextMenuItem>
        </template>
        <ContextMenuItem
          v-if="trackUrl && optionCount === 1"
          as-child
          class="menu-item">
          <a :href="trackUrl" target="_blank" rel="noopener noreferrer"
            >Open in Spotify</a
          >
        </ContextMenuItem>
        <ContextMenuItem
          :class="['menu-item', { destructive: !listen.removed }]"
          :disabled="disabled"
          @select="emit('change', true)"
          >{{ action }}
          {{
            optionCount > 1 ? `${optionCount} listens` : "listen"
          }}</ContextMenuItem
        >
      </ContextMenuContent>
    </ContextMenuPortal>
  </ContextMenuRoot>
</template>

<style scoped>
.history-row {
  min-height: 52px;
  font-size: 16px;
  padding: 6px 0;
  border-bottom: 1px solid color-mix(in srgb, var(--line) 70%, transparent);
  border-radius: var(--radius);
  user-select: none;
}
.history-row[aria-selected="true"] {
  background: color-mix(in srgb, var(--text) 12%, transparent);
}
.history-row:hover[aria-selected="false"] {
  background: color-mix(in srgb, var(--text) 6%, transparent);
}
.history-row[aria-busy="true"] {
  opacity: 0.5;
  cursor: progress;
}
.row-cover {
  position: relative;
  display: grid;
  place-items: center;
  height: 40px;
  width: 40px;
  padding: 0;
  border: 0;
  overflow: hidden;
  border-radius: var(--radius-s);
  background: var(--line);
  color: var(--muted);
}
.row-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.play {
  position: absolute;
  color: var(--text);
  opacity: 0;
}
.history-row:hover .play,
.row-cover:focus-visible .play {
  opacity: 1;
}
.history-row:hover .row-cover img,
.row-cover:focus-visible img {
  filter: brightness(0.55);
}
.history-row a {
  text-decoration: none;
}
.history-row a:hover {
  text-decoration: underline;
  text-underline-offset: 3px;
}
.truncate {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.track-name {
  margin-bottom: 2px;
}
.subtitle {
  color: var(--muted);
}
.phone-date {
  display: none;
  font-size: 14px;
}
@media (prefers-reduced-motion: no-preference) {
  .history-row {
    transition:
      background-color var(--motion-fast) ease,
      opacity var(--motion-standard) ease;
  }
  .play,
  .row-cover img {
    transition:
      opacity var(--motion-fast) ease,
      filter var(--motion-fast) ease;
  }
}
.options {
  width: 32px;
  height: 32px;
  color: var(--muted);
}

@media (max-width: 900px) {
  .phone-date {
    display: block;
  }
}
</style>
