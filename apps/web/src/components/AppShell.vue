<script setup lang="ts">
import {
  mdiAccountOutline,
  mdiAlbum,
  mdiBookOpenPageVariantOutline,
  mdiCalendarSyncOutline,
  mdiChartBar,
  mdiChevronUp,
  mdiClockOutline,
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
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuRoot,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "reka-ui";
import { ref } from "vue";
import { useRoute } from "vue-router";

import { useCatalogSearchShortcut } from "../catalog/catalog";
import CatalogSearchDialog from "../catalog/CatalogSearchDialog.vue";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { useSaveTheme } from "../settings/account";
import { theme } from "../theme";
import Icon from "./Icon.vue";

defineProps<{ user: SessionUser; loggingOut: boolean }>();
const emit = defineEmits<{ logout: [] }>();
const route = useRoute();
const { saveTheme } = useSaveTheme();
const themeError = ref("");
const searchOpen = ref(false);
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
        enabled: false,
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
      { label: "Habits", to: "/habits", icon: mdiClockOutline, enabled: false },
      { label: "Taste", to: "/taste", icon: mdiChartBar, enabled: false },
      {
        label: "Discoveries",
        to: "/discoveries",
        icon: mdiCompassOutline,
        enabled: false,
      },
      {
        label: "Your story",
        to: "/story",
        icon: mdiBookOpenPageVariantOutline,
        enabled: false,
      },
      { label: "Recap", to: "/recap", icon: mdiTextBoxOutline, enabled: false },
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
</script>

<template>
  <a class="skip" href="#main">Skip to content</a>
  <aside class="sidebar">
    <RouterLink class="brand" to="/history" aria-label="Your Spotify">
      <span class="wide">Your Spotify</span
      ><span class="compact" aria-hidden="true">YS</span>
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
            <span class="avatar" aria-hidden="true">{{
              (user.displayName || user.id).slice(0, 1).toUpperCase()
            }}</span>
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
              >Log out</DropdownMenuItem
            >
          </DropdownMenuContent>
        </DropdownMenuPortal>
      </DropdownMenuRoot>
    </div>
  </aside>

  <main id="main" class="content" tabindex="-1">
    <p v-if="themeError" class="status-strip" role="alert">{{ themeError }}</p>
    <slot />
  </main>

  <nav class="phone-bar" aria-label="Main">
    <RouterLink
      to="/overview"
      class="phone-button"
      :class="{ active: route.name === 'overview' }">
      <Icon :path="mdiHomeOutline" />Overview
    </RouterLink>
    <RouterLink
      to="/top"
      class="phone-button"
      :class="{ active: route.name === 'stats-top' }">
      <Icon :path="mdiMusicNote" />Charts
    </RouterLink>
    <button type="button" class="phone-button" @click="searchOpen = true">
      <Icon :path="mdiMagnify" />Search
    </button>
    <DropdownMenuRoot>
      <DropdownMenuTrigger as-child>
        <button
          type="button"
          class="phone-button"
          :class="{ active: route.name === 'history' }">
          <Icon :path="mdiDotsHorizontal" />More
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuPortal>
        <DropdownMenuContent
          class="menu"
          side="top"
          align="end"
          :side-offset="6">
          <template v-for="group in phoneGroups" :key="group.label">
            <DropdownMenuLabel v-if="group.label" class="menu-label">{{
              group.label
            }}</DropdownMenuLabel>
            <template v-for="item in group.items" :key="item.to">
              <DropdownMenuItem v-if="item.enabled" class="menu-item" as-child>
                <RouterLink
                  :to="item.to"
                  :aria-current="isActive(item.to) ? 'page' : undefined"
                  >{{ item.label }}</RouterLink
                >
              </DropdownMenuItem>
              <DropdownMenuItem v-else class="menu-item" disabled>{{
                item.label
              }}</DropdownMenuItem>
            </template>
          </template>
          <DropdownMenuSeparator class="menu-separator" />
          <DropdownMenuItem as-child class="menu-item">
            <RouterLink to="/settings">Settings</RouterLink>
          </DropdownMenuItem>
          <DropdownMenuItem as-child class="menu-item">
            <RouterLink :to="removedLocation">Removed listens</RouterLink>
          </DropdownMenuItem>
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
            >Log out</DropdownMenuItem
          >
        </DropdownMenuContent>
      </DropdownMenuPortal>
    </DropdownMenuRoot>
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
  display: block;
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
.compact,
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
    margin: 2px 0 14px;
  }
  .wide {
    display: none;
  }
  .compact {
    display: inline;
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
    padding: 4px 0;
    border: 0;
    color: var(--muted);
    background: transparent;
    font-size: 12px;
    cursor: pointer;
  }
  .phone-button.active {
    color: var(--text);
  }
  .active svg {
    color: var(--tint);
  }
}
</style>
