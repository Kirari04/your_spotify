<script setup lang="ts">
import {
  mdiAccountOutline,
  mdiAlbum,
  mdiBookOpenPageVariantOutline,
  mdiCalendarSyncOutline,
  mdiChartBar,
  mdiChevronUp,
  mdiClockOutline,
  mdiClose,
  mdiCogOutline,
  mdiDeleteRestore,
  mdiLogout,
  mdiCompassOutline,
  mdiDotsHorizontal,
  mdiHistory,
  mdiHomeOutline,
  mdiMagnify,
  mdiMusicNote,
  mdiTextBoxOutline,
  mdiAccountMultipleOutline,
} from "@mdi/js";
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
  DialogTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuPortal,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuRoot,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  RadioGroupItem,
  RadioGroupRoot,
} from "reka-ui";
import { computed, ref, watch } from "vue";
import { useRoute } from "vue-router";

import { useCatalogSearchShortcut } from "../catalog/catalog";
import CatalogSearchDialog from "../catalog/CatalogSearchDialog.vue";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { useSaveTheme } from "../settings/account";
import { theme } from "../theme";
import BrandMark from "./BrandMark.vue";
import Icon from "./Icon.vue";
import LoadingSpinner from "./LoadingSpinner.vue";

defineProps<{ user: SessionUser; loggingOut: boolean }>();
const emit = defineEmits<{ logout: [] }>();
const route = useRoute();
const { saveTheme } = useSaveTheme();
const themeError = ref("");
const searchOpen = ref(false);
const moreOpen = ref(false);
watch(
  () => route.fullPath,
  () => {
    moreOpen.value = false;
  },
);
useCatalogSearchShortcut(() => {
  searchOpen.value = true;
});

async function changeTheme(choice: unknown) {
  if (choice !== "system" && choice !== "light" && choice !== "dark") return;
  themeError.value = "";
  try {
    await saveTheme(choice);
  } catch {
    themeError.value = "Could not save your theme. Try again.";
  }
}

const groups = [
  {
    label: "",
    items: [
      {
        label: "Overview",
        to: "/overview",
        icon: mdiHomeOutline,
        enabled: true,
      },
      { label: "History", to: "/history", icon: mdiHistory, enabled: true },
      {
        label: "On this day",
        to: "/on-this-day",
        icon: mdiCalendarSyncOutline,
        enabled: true,
      },
    ],
  },
  {
    label: "Charts",
    items: [
      { label: "Songs", to: "/top/songs", icon: mdiMusicNote, enabled: true },
      {
        label: "Artists",
        to: "/top/artists",
        icon: mdiAccountOutline,
        enabled: true,
      },
      { label: "Albums", to: "/top/albums", icon: mdiAlbum, enabled: true },
    ],
  },
  {
    label: "Insights",
    items: [
      { label: "Habits", to: "/habits", icon: mdiClockOutline, enabled: true },
      { label: "Taste", to: "/taste", icon: mdiChartBar, enabled: true },
      {
        label: "Discoveries",
        to: "/discoveries",
        icon: mdiCompassOutline,
        enabled: true,
      },
      {
        label: "Your story",
        to: "/story",
        icon: mdiBookOpenPageVariantOutline,
        enabled: true,
      },
      { label: "Recap", to: "/recap", icon: mdiTextBoxOutline, enabled: true },
    ],
  },
  {
    label: "Collaborative",
    items: [
      {
        label: "Affinity",
        to: "/collaborative/affinity",
        icon: mdiAccountMultipleOutline,
        enabled: true,
      },
    ],
  },
];
const phoneGroups = groups
  .filter((group) => group.label !== "Charts")
  .map((group) => ({
    ...group,
    label: group.label || "Listening",
    items: group.items.filter((item) => item.to !== "/overview"),
  }));
const themes = [
  { value: "system", label: "System theme" },
  { value: "light", label: "Light mode" },
  { value: "dark", label: "Dark mode" },
] as const;

function isActive(path: string) {
  if (path === "/history" && route.query.removed === "1") return false;
  if (path === "/collaborative/affinity") {
    return (
      route.name === "stats-affinity" || route.name === "stats-affinity-top"
    );
  }
  return route.path === path;
}
const removedLocation = {
  name: "history",
  query: { removed: "1", period: "all" },
};
const moreActive = computed(
  () =>
    route.name === "settings" ||
    route.query.removed === "1" ||
    phoneGroups.some((group) => group.items.some((item) => isActive(item.to))),
);
</script>

<template>
  <a class="skip" href="#main">Skip to content</a>
  <aside class="sidebar">
    <RouterLink class="brand" to="/history" aria-label="Your Spotify">
      <BrandMark />
      <span class="wide">Your Spotify</span>
    </RouterLink>
    <button
      class="search"
      type="button"
      aria-label="Search"
      aria-keyshortcuts="Control+k Meta+k"
      @click="searchOpen = true">
      <Icon :path="mdiMagnify" :size="18" />
      <span class="wide">Search</span><kbd class="wide shortcut">Ctrl+K</kbd>
    </button>
    <nav aria-label="Main" class="navigation">
      <div v-for="group in groups" :key="group.label" class="group">
        <div v-if="group.label" class="label group-label wide">
          {{ group.label }}
        </div>
        <template v-for="item in group.items" :key="item.to">
          <RouterLink
            v-if="item.enabled"
            :to="item.to"
            :aria-label="item.label"
            :aria-current="isActive(item.to) ? 'page' : undefined"
            :title="item.label"
            :class="['nav-item', { active: isActive(item.to) }]">
            <Icon :path="item.icon" :size="18" /><span class="wide">{{
              item.label
            }}</span>
          </RouterLink>
          <span
            v-else
            class="nav-item"
            role="link"
            aria-disabled="true"
            :aria-label="item.label"
            :title="item.label">
            <Icon :path="item.icon" :size="18" /><span class="wide">{{
              item.label
            }}</span>
          </span>
        </template>
      </div>
    </nav>
    <div class="footer">
      <DropdownMenuRoot>
        <DropdownMenuTrigger as-child>
          <button type="button" class="account" aria-label="Account">
            <span class="avatar" aria-hidden="true">
              <LoadingSpinner v-if="loggingOut" />
              <template v-else>{{
                (user.displayName || user.id).slice(0, 1).toUpperCase()
              }}</template>
            </span>
            <span class="username wide">{{ user.displayName || user.id }}</span>
            <Icon class="chevron wide" :path="mdiChevronUp" :size="20" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuPortal>
          <DropdownMenuContent
            class="menu"
            side="top"
            align="start"
            :side-offset="6">
            <DropdownMenuItem as-child class="menu-item">
              <RouterLink to="/settings">Settings</RouterLink>
            </DropdownMenuItem>
            <DropdownMenuItem as-child class="menu-item">
              <RouterLink :to="removedLocation">Removed listens</RouterLink>
            </DropdownMenuItem>
            <DropdownMenuSeparator class="menu-separator" />
            <DropdownMenuRadioGroup
              :model-value="theme"
              @update:model-value="changeTheme">
              <DropdownMenuRadioItem
                v-for="item in themes"
                :key="item.value"
                :value="item.value"
                class="menu-item">
                {{ item.label }}
              </DropdownMenuRadioItem>
            </DropdownMenuRadioGroup>
            <DropdownMenuSeparator class="menu-separator" />
            <DropdownMenuItem
              class="menu-item"
              :disabled="loggingOut"
              @select="emit('logout')"
              >{{ loggingOut ? "Logging out…" : "Log out" }}</DropdownMenuItem
            >
          </DropdownMenuContent>
        </DropdownMenuPortal>
      </DropdownMenuRoot>
    </div>
  </aside>

  <main id="main" class="content" tabindex="-1">
    <span v-if="loggingOut" class="sr-only" role="status">Logging out…</span>
    <p v-if="themeError && !moreOpen" class="status-strip" role="alert">
      {{ themeError }}
    </p>
    <slot />
  </main>

  <nav class="phone-bar" aria-label="Main">
    <RouterLink
      to="/overview"
      class="phone-button"
      :class="{ active: route.name === 'overview' }"
      :aria-current="route.name === 'overview' ? 'page' : undefined">
      <BrandMark />Overview
    </RouterLink>
    <RouterLink
      to="/top"
      class="phone-button"
      :class="{ active: route.name === 'stats-top' }"
      :aria-current="route.name === 'stats-top' ? 'page' : undefined">
      <Icon :path="mdiMusicNote" />Charts
    </RouterLink>
    <button type="button" class="phone-button" @click="searchOpen = true">
      <Icon :path="mdiMagnify" />Search
    </button>
    <DialogRoot v-model:open="moreOpen">
      <DialogTrigger as-child>
        <button
          type="button"
          class="phone-button"
          :class="{ active: moreActive }">
          <span class="phone-icon">
            <LoadingSpinner v-if="loggingOut" />
            <Icon v-else :path="mdiDotsHorizontal" />
          </span>
          More
        </button>
      </DialogTrigger>
      <DialogPortal>
        <DialogOverlay class="sheet-overlay" />
        <DialogContent class="sheet">
          <div class="sheet-head">
            <DialogTitle class="sheet-title">More</DialogTitle>
            <DialogClose class="icon-button sheet-close" aria-label="Close">
              <Icon :path="mdiClose" />
            </DialogClose>
          </div>
          <DialogDescription class="sr-only"
            >More pages, settings and your account.</DialogDescription
          >
          <nav aria-label="More pages" class="sheet-pages">
            <section v-for="group in phoneGroups" :key="group.label">
              <h3 class="label sheet-label">{{ group.label }}</h3>
              <div class="sheet-grid">
                <RouterLink
                  v-for="item in group.items.filter((entry) => entry.enabled)"
                  :key="item.to"
                  :to="item.to"
                  class="sheet-item"
                  :aria-current="isActive(item.to) ? 'page' : undefined"
                  @click="moreOpen = false">
                  <Icon :path="item.icon" :size="20" />{{ item.label }}
                </RouterLink>
              </div>
            </section>
          </nav>
          <section class="sheet-account">
            <h3 class="label sheet-label">
              {{ user.displayName || user.id }}
            </h3>
            <div class="sheet-grid">
              <RouterLink
                to="/settings"
                class="sheet-item"
                :aria-current="route.name === 'settings' ? 'page' : undefined"
                @click="moreOpen = false">
                <Icon :path="mdiCogOutline" :size="20" />Settings
              </RouterLink>
              <RouterLink
                :to="removedLocation"
                class="sheet-item"
                :aria-current="route.query.removed === '1' ? 'page' : undefined"
                @click="moreOpen = false">
                <Icon :path="mdiDeleteRestore" :size="20" />Removed listens
              </RouterLink>
            </div>
            <RadioGroupRoot
              :model-value="theme"
              class="sheet-theme"
              aria-label="Theme"
              @update:model-value="changeTheme">
              <RadioGroupItem
                v-for="item in themes"
                :key="item.value"
                :value="item.value"
                class="sheet-theme-item">
                {{ item.label }}
              </RadioGroupItem>
            </RadioGroupRoot>
            <p v-if="themeError" class="notice" role="alert">
              {{ themeError }}
            </p>
            <button
              type="button"
              class="sheet-item sheet-logout"
              :disabled="loggingOut"
              @click="emit('logout')">
              <Icon :path="mdiLogout" :size="20" />{{
                loggingOut ? "Logging out…" : "Log out"
              }}
            </button>
          </section>
        </DialogContent>
      </DialogPortal>
    </DialogRoot>
  </nav>
  <CatalogSearchDialog v-model:open="searchOpen" />
</template>

<style scoped>
.skip {
  position: fixed;
  top: 8px;
  left: 8px;
  z-index: 30;
  padding: 8px 12px;
  background: var(--surface);
  transform: translateY(-150%);
}
.skip:focus {
  transform: none;
}
.sidebar {
  position: fixed;
  inset: 0 auto 0 0;
  z-index: 1;
  width: 212px;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  scrollbar-width: none;
  background: var(--rail);
  border-right: 1px solid var(--line);
  padding: 16px 12px 12px;
}
.brand {
  --logo-size: 26px;
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 2px 8px 16px;
  font-size: 17px;
  font-weight: 800;
  letter-spacing: -0.01em;
  text-decoration: none;
}
.search {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: transparent;
  color: var(--muted);
  padding: 7px 10px;
  margin-bottom: 14px;
  cursor: pointer;
}
.shortcut {
  margin-left: auto;
  font: 12px var(--font-num);
  border: 1px solid var(--line);
  border-radius: var(--radius-s);
  padding: 0 4px;
}
.navigation {
  width: 100%;
}
.group + .group {
  margin-top: 14px;
}
.group-label {
  margin: 0 8px 4px;
}
.nav-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 8px;
  border-radius: 5px;
  color: color-mix(in srgb, var(--text) 82%, transparent);
  font-size: 14px;
  text-decoration: none;
}
a.nav-item:hover {
  color: var(--text);
  background: color-mix(in srgb, var(--text) 6%, transparent);
}
.nav-item.active {
  color: var(--text);
  background: color-mix(in srgb, var(--tint) 18%, transparent);
}
.nav-item[aria-disabled="true"] {
  color: var(--muted);
}
.search:disabled,
.nav-item[aria-disabled="true"],
.phone-button:disabled {
  opacity: 0.72;
}
.footer {
  margin-top: auto;
  padding-top: 14px;
  width: 100%;
}
.account {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 10px 8px 2px;
  border: none;
  border-top: 1px solid var(--line);
  background: none;
  text-align: left;
  cursor: pointer;
}
.avatar {
  width: 26px;
  height: 26px;
  flex: none;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--line);
  font-size: 12px;
  font-weight: 600;
}
.username {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.chevron {
  margin-left: auto;
  color: var(--muted);
  flex: none;
}
.phone-bar {
  display: none;
}
.content {
  min-height: 100dvh;
  padding-left: 212px;
}
.content:focus {
  outline: none;
}

.search:hover,
.account:hover,
.account[data-state="open"] {
  color: var(--text);
  background: color-mix(in srgb, var(--text) 6%, transparent);
}
.search:active,
.account:active,
.nav-item:active,
.phone-button:active {
  background: color-mix(in srgb, var(--tint) 18%, transparent);
}

@media (prefers-reduced-motion: no-preference) {
  .search,
  .account,
  .nav-item,
  .phone-button {
    transition:
      background-color var(--motion-fast) ease,
      color var(--motion-fast) ease;
  }
  .chevron {
    transition: rotate var(--motion-standard) var(--ease-out);
  }
  .account[data-state="open"] .chevron {
    rotate: 180deg;
  }
}

@media (max-width: 1100px) {
  .sidebar {
    width: 64px;
    padding: 16px 8px 12px;
    align-items: center;
  }
  .content {
    padding-left: 64px;
  }
  .brand {
    --logo-size: 27px;
    margin: 2px 0 14px;
  }
  .wide {
    display: none;
  }
  .search {
    justify-content: center;
    border: 0;
    margin-bottom: 10px;
  }
  .nav-item {
    justify-content: center;
    padding: 8px;
  }
  .account {
    justify-content: center;
    padding: 10px 0 2px;
  }
}

@media (max-width: 900px) {
  .sidebar {
    display: none;
  }
  .content {
    padding: 0 0 calc(64px + env(safe-area-inset-bottom));
  }
  .phone-bar {
    position: fixed;
    inset: auto 0 0;
    z-index: 10;
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    padding: 4px 0 calc(4px + env(safe-area-inset-bottom));
    background: var(--rail);
    border-top: 1px solid var(--line);
  }
  .phone-button {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 2px;
    justify-content: center;
    min-height: 48px;
    padding: 4px 0;
    border: 0;
    color: var(--muted);
    background: transparent;
    font-size: 12px;
    cursor: pointer;
    text-decoration: none;
  }
  .phone-button.active {
    color: var(--text);
  }
  .active svg {
    color: var(--tint);
  }
  .phone-icon {
    display: grid;
    place-items: center;
    width: 24px;
    height: 24px;
  }
}
</style>

<style>
/* Portalled, so these rules cannot be scoped. */
.sheet-overlay {
  position: fixed;
  inset: 0;
  z-index: 20;
  background: rgb(0 0 0 / 50%);
}
.sheet {
  position: fixed;
  inset: auto 0 0;
  z-index: 21;
  max-height: min(85dvh, 720px);
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 0 16px calc(16px + env(safe-area-inset-bottom));
  padding-inline: max(16px, env(safe-area-inset-left))
    max(16px, env(safe-area-inset-right));
  background: var(--surface);
  color: var(--text);
  border-top: 1px solid var(--line);
  border-radius: 14px 14px 0 0;
  box-shadow: var(--overlay-shadow);
}
.sheet:focus {
  outline: none;
}
.sheet-head {
  position: sticky;
  top: 0;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 0 -4px 4px;
  padding: 12px 4px 8px;
  background: var(--surface);
}
.sheet-title {
  font-size: 17px;
  font-weight: 700;
}
.sheet-close {
  width: 40px;
  height: 40px;
}
.sheet-label {
  margin: 14px 4px 6px;
  font-weight: 400;
  overflow-wrap: anywhere;
}
.sheet-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px;
}
.sheet-item {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 48px;
  padding: 8px 12px;
  border: 0;
  border-radius: var(--radius);
  background: transparent;
  color: inherit;
  font-size: 15px;
  text-align: left;
  text-decoration: none;
  cursor: pointer;
  -webkit-tap-highlight-color: transparent;
}
.sheet-item svg {
  flex: none;
  color: var(--muted);
}
.sheet-item[aria-current="page"] {
  background: color-mix(in srgb, var(--tint) 18%, transparent);
}
.sheet-item[aria-current="page"] svg {
  color: var(--tint);
}
.sheet-item:active:not(:disabled) {
  background: color-mix(in srgb, var(--text) 9%, transparent);
}
.sheet-item:focus-visible,
.sheet-theme-item:focus-visible {
  outline-offset: -2px;
}
.sheet-theme {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  margin-top: 12px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  overflow: hidden;
}
.sheet-theme-item {
  min-height: 44px;
  padding: 6px 4px;
  border: 0;
  background: transparent;
  color: inherit;
  font-size: 13px;
  cursor: pointer;
}
.sheet-theme-item + .sheet-theme-item {
  border-left: 1px solid var(--line);
}
.sheet-theme-item[data-state="checked"] {
  color: var(--bg);
  background: var(--text);
}
.sheet-logout {
  width: 100%;
  margin-top: 8px;
  color: var(--down);
}
.sheet-logout svg {
  color: currentColor;
}
.sheet-logout:disabled {
  opacity: 0.72;
  cursor: default;
}
@media (hover: hover) {
  .sheet-item:hover:not(:disabled) {
    background: color-mix(in srgb, var(--text) 6%, transparent);
  }
}
@media (prefers-reduced-motion: no-preference) {
  .sheet[data-state="open"] {
    animation: sheet-in 240ms var(--ease-out) both;
  }
  .sheet[data-state="closed"] {
    animation: sheet-out 160ms ease-in both;
  }
  .sheet-overlay[data-state="open"] {
    animation: sheet-fade 240ms ease-out both;
  }
  .sheet-overlay[data-state="closed"] {
    animation: sheet-fade 160ms ease-in reverse both;
  }
}
@keyframes sheet-in {
  from {
    transform: translateY(100%);
  }
}
@keyframes sheet-out {
  to {
    transform: translateY(100%);
  }
}
@keyframes sheet-fade {
  from {
    opacity: 0;
  }
}
</style>
