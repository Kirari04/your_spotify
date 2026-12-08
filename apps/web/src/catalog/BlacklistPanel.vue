<script setup lang="ts">
import { mdiClose, mdiMagnify, mdiMusicNote } from "@mdi/js";
import { computed, nextTick, ref, useId } from "vue";

import Icon from "../components/Icon.vue";
import type { CatalogEntry } from "../gen/yourspotify/v1/catalog_pb";
import BlacklistConfirm from "./BlacklistConfirm.vue";
import { useBlacklist } from "./catalog";
import CatalogSearchDialog from "./CatalogSearchDialog.vue";

const title = useId();
const { data, isPending, isError, refetch } = useBlacklist();
const artists = computed(() => data.value?.artists ?? []);
const artistIds = computed(() => artists.value.map(({ id }) => id));
const searchOpen = ref(false);
const searchButton = ref<HTMLButtonElement>();
const selection = ref<{ artist: CatalogEntry; blacklisted: boolean }>();
let focusOnClose: HTMLElement | null = null;

function ask(artist: CatalogEntry, blacklisted: boolean, source?: Event) {
  focusOnClose =
    source?.currentTarget instanceof HTMLElement
      ? source.currentTarget
      : (searchButton.value ?? null);
  selection.value = { artist, blacklisted };
}

async function close(saved: boolean) {
  const target =
    saved && selection.value?.blacklisted ? searchButton.value : focusOnClose;
  selection.value = undefined;
  await nextTick();
  target?.focus();
}
</script>

<template>
  <section class="settings-panel" :aria-labelledby="title">
    <h2 :id="title">Blacklisted artists</h2>
    <p class="settings-note">
      Hide plays by selected primary artists from your overall statistics and
      listening history.
    </p>
    <p v-if="isError && !data" class="settings-error" role="alert">
      Could not load your blacklist.
    </p>
    <button
      v-if="isError && !data"
      type="button"
      class="button"
      @click="refetch()">
      Try again
    </button>
    <p v-else-if="isPending" class="settings-status" role="status">
      Loading blacklisted artists…
    </p>
    <template v-else>
      <button
        ref="searchButton"
        type="button"
        class="button blacklist-search"
        aria-haspopup="dialog"
        @click="searchOpen = true">
        <Icon :path="mdiMagnify" :size="19" /> Search artists
      </button>
      <p v-if="!artists.length" class="settings-status">
        You have not blacklisted any artists.
      </p>
      <ul v-else class="blacklist-rows">
        <li
          v-for="artist in artists"
          :key="artist.id"
          class="settings-line blacklist-row">
          <span class="blacklist-cover">
            <img v-if="artist.imageUrl" :src="artist.imageUrl" alt="" />
            <Icon v-else :path="mdiMusicNote" :size="18" />
          </span>
          <RouterLink
            :to="{
              name: 'stats-item',
              params: { item: 'artist', id: artist.id },
            }">
            {{ artist.name || artist.id }}
          </RouterLink>
          <button
            type="button"
            class="button blacklist-remove"
            :aria-label="`Unblacklist ${artist.name || artist.id}`"
            @click="ask(artist, true, $event)">
            <Icon :path="mdiClose" :size="20" />
          </button>
        </li>
      </ul>
    </template>
    <CatalogSearchDialog
      v-model:open="searchOpen"
      artists-only
      :excluded-artist-ids="artistIds"
      @select="ask($event, false)" />
    <BlacklistConfirm
      v-if="selection"
      :id="selection.artist.id"
      :name="selection.artist.name || selection.artist.id"
      :blacklisted="selection.blacklisted"
      @close="close" />
  </section>
</template>

<style scoped>
.blacklist-search {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}
.blacklist-rows {
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
}
.blacklist-row {
  flex-wrap: nowrap;
  justify-content: start;
}
.blacklist-row a {
  min-width: 0;
  margin-right: auto;
  overflow-wrap: anywhere;
}
.blacklist-cover {
  display: grid;
  flex: none;
  place-items: center;
  overflow: hidden;
  width: 42px;
  height: 42px;
  border-radius: 50%;
  background: var(--line);
  color: var(--muted);
}
.blacklist-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.blacklist-remove {
  display: grid;
  flex: none;
  place-items: center;
  padding: 4px 8px;
}
</style>
