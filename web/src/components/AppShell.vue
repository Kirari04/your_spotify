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
  mdiShieldAccountOutline,
  mdiSpotify,
  mdiTextBoxOutline,
  mdiCircleHalfFull,
  mdiAccountMultipleOutline,
  mdiWeatherNight,
  mdiWhiteBalanceSunny,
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
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuRoot,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  RadioGroupItem,
  RadioGroupRoot,
} from "reka-ui";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useRoute } from "vue-router";

import { useUpdateStatus } from "../admin/maintenance";
import { showsAdmin } from "../admin/sections";
import { useCatalogSearchShortcut } from "../catalog/catalog";
import CatalogSearchDialog from "../catalog/CatalogSearchDialog.vue";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { useSaveTheme } from "../settings/account";
import { theme } from "../theme";
import AccountAvatar from "./AccountAvatar.vue";
import {
  accountName,
  accountStatus,
  stepTheme,
  type ThemeChoice,
} from "./accountIdentity";
import BrandMark from "./BrandMark.vue";
import Icon from "./Icon.vue";
import LoadingSpinner from "./LoadingSpinner.vue";

const props = defineProps<{ user: SessionUser; loggingOut: boolean }>();
const emit = defineEmits<{ logout: [] }>();
const name = computed(() => accountName(props.user));
const status = computed(() => accountStatus(props.user));
const isAdmin = computed(() => showsAdmin(props.user));
// Admins see a mark on the admin entry while a newer release is out.
const { state: update } = useUpdateStatus();
const adminNotice = computed(() =>
  update.value?.kind === "available"
    ? `version ${update.value.version} available`
    : "",
);
const noticeFor = (to: string) => (to === "/admin" ? adminNotice.value : "");
const withNotice = (label: string, to: string) =>
  noticeFor(to) ? `${label}, ${noticeFor(to)}` : label;
// The icon-only sidebar opens the menu beside the rail instead of over it.
const narrowQuery = matchMedia("(max-width: 1100px)");
const narrow = ref(narrowQuery.matches);
const onNarrow = (event: MediaQueryListEvent) => {
  narrow.value = event.matches;
};
narrowQuery.addEventListener("change", onNarrow);
onBeforeUnmount(() => narrowQuery.removeEventListener("change", onNarrow));
const route = useRoute();
const { saveTheme } = useSaveTheme();
const themeError = ref("");
const searchOpen = ref(false);
const moreOpen = ref(false);
const accountOpen = ref(false);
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
// Only admins see the admin panel. On a phone it sits with Settings.
const adminGroup = {
  label: "Instance",
  items: [
    {
      label: "Admin",
      to: "/admin",
      icon: mdiShieldAccountOutline,
      enabled: true,
    },
  ],
};
const sidebarGroups = computed(() =>
  isAdmin.value ? [...groups, adminGroup] : groups,
);
const phoneGroups = groups
  .filter((group) => group.label !== "Charts")
  .map((group) => ({
    ...group,
    label: group.label || "Listening",
    items: group.items.filter((item) => item.to !== "/overview"),
  }));
const themes = [
  { value: "system", label: "System", icon: mdiCircleHalfFull },
  { value: "light", label: "Light", icon: mdiWhiteBalanceSunny },
  { value: "dark", label: "Dark", icon: mdiWeatherNight },
] as const satisfies readonly {
  value: ThemeChoice;
  label: string;
  icon: string;
}[];
const themeOrder = themes.map((item) => item.value);

// The theme options sit in one row, so left and right arrows move between
// them as well as the menu's up and down.
function moveThemeFocus(event: KeyboardEvent) {
  const option = (event.target as HTMLElement).closest<HTMLElement>(
    "[data-theme-option]",
  );
  const current = option?.dataset.themeOption as ThemeChoice | undefined;
  if (!option || !current) return;
  const next = stepTheme(themeOrder, current, event.key);
  if (!next) return;
  event.preventDefault();
  option.parentElement
    ?.querySelector<HTMLElement>(`[data-theme-option="${next}"]`)
    ?.focus();
}

function navigationTarget(path: string) {
  if (route.name !== "stats-top" || !path.startsWith("/top/")) return path;
  const { period, at, from, to } = route.query;
  return { path, query: { period, at, from, to } };
}

function isActive(path: string) {
  if (path === "/history" && route.query.removed === "1") return false;
  if (path === "/admin") return route.name === "admin";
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
    route.name === "admin" ||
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
      <div v-for="group in sidebarGroups" :key="group.label" class="group">
        <div v-if="group.label" class="label group-label wide">
          {{ group.label }}
        </div>
        <template v-for="item in group.items" :key="item.to">
          <RouterLink
            v-if="item.enabled"
            :to="navigationTarget(item.to)"
            :aria-label="withNotice(item.label, item.to)"
            :aria-current="isActive(item.to) ? 'page' : undefined"
            :title="withNotice(item.label, item.to)"
            :data-tour="item.to === '/top/songs' ? 'charts' : undefined"
            :class="['nav-item', { active: isActive(item.to) }]">
            <Icon :path="item.icon" :size="18" /><span class="wide">{{
              item.label
            }}</span>
            <span
              v-if="noticeFor(item.to)"
              class="update-mark"
              aria-hidden="true" />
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
      <DropdownMenuRoot v-model:open="accountOpen">
        <DropdownMenuTrigger as-child>
          <button
            type="button"
            class="account"
            aria-label="Account"
            :title="narrow ? name : undefined">
            <AccountAvatar :name="name" :src="user.imageUrl">
              <span v-if="loggingOut" class="avatar-busy"
                ><LoadingSpinner
              /></span>
            </AccountAvatar>
            <span class="username wide">{{ name }}</span>
            <Icon class="chevron wide" :path="mdiChevronUp" :size="20" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuPortal>
          <DropdownMenuContent
            class="menu account-menu"
            :side="narrow ? 'right' : 'top'"
            :align="narrow ? 'end' : 'start'"
            :side-offset="narrow ? 10 : 6"
            :collision-padding="8">
            <DropdownMenuLabel class="account-menu-head">
              <AccountAvatar :name="name" :src="user.imageUrl" :size="36" />
              <span class="account-menu-who">
                <span class="account-menu-name" :title="name">{{ name }}</span>
                <span
                  class="account-menu-status"
                  :class="{ attention: user.spotifyReauthRequired }">
                  <Icon :path="mdiSpotify" :size="14" />{{ status }}
                </span>
              </span>
            </DropdownMenuLabel>
            <DropdownMenuSeparator class="menu-separator" />
            <DropdownMenuItem as-child class="menu-item">
              <RouterLink to="/settings"
                ><Icon :path="mdiCogOutline" :size="18" />Settings</RouterLink
              >
            </DropdownMenuItem>
            <DropdownMenuItem v-if="isAdmin" as-child class="menu-item">
              <RouterLink to="/admin"
                ><Icon
                  :path="mdiShieldAccountOutline"
                  :size="18" />Admin</RouterLink
              >
            </DropdownMenuItem>
            <DropdownMenuItem as-child class="menu-item">
              <RouterLink :to="removedLocation"
                ><Icon :path="mdiDeleteRestore" :size="18" />Removed
                listens</RouterLink
              >
            </DropdownMenuItem>
            <DropdownMenuSeparator class="menu-separator" />
            <DropdownMenuLabel id="account-theme-label" class="menu-label"
              >Theme</DropdownMenuLabel
            >
            <DropdownMenuRadioGroup
              class="account-theme"
              aria-labelledby="account-theme-label"
              :model-value="theme"
              @update:model-value="changeTheme"
              @keydown="moveThemeFocus">
              <DropdownMenuRadioItem
                v-for="item in themes"
                :key="item.value"
                :value="item.value"
                :data-theme-option="item.value"
                class="account-theme-item"
                @select="$event.preventDefault()">
                <Icon :path="item.icon" :size="16" />{{ item.label }}
              </DropdownMenuRadioItem>
            </DropdownMenuRadioGroup>
            <p v-if="themeError" class="account-menu-error" role="alert">
              {{ themeError }}
            </p>
            <DropdownMenuSeparator class="menu-separator" />
            <DropdownMenuItem
              class="menu-item account-logout"
              :disabled="loggingOut"
              @select="emit('logout')">
              <LoadingSpinner v-if="loggingOut" class="account-logout-busy" />
              <Icon v-else :path="mdiLogout" :size="18" />{{
                loggingOut ? "Logging out…" : "Log out"
              }}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenuPortal>
      </DropdownMenuRoot>
    </div>
  </aside>

  <main id="main" class="content" tabindex="-1">
    <span v-if="loggingOut" class="sr-only" role="status">Logging out…</span>
    <p
      v-if="themeError && !moreOpen && !accountOpen"
      class="status-strip"
      role="alert">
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
      :to="navigationTarget('/top/songs')"
      class="phone-button"
      data-tour="charts"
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
          <section class="sheet-account" aria-labelledby="sheet-account-name">
            <div class="sheet-account-head">
              <AccountAvatar :name="name" :src="user.imageUrl" :size="40" />
              <span class="account-menu-who">
                <h3 id="sheet-account-name" class="account-menu-name">
                  {{ name }}
                </h3>
                <span
                  class="account-menu-status"
                  :class="{ attention: user.spotifyReauthRequired }">
                  <Icon :path="mdiSpotify" :size="14" />{{ status }}
                </span>
              </span>
            </div>
            <div class="sheet-grid">
              <RouterLink
                to="/settings"
                class="sheet-item"
                :aria-current="route.name === 'settings' ? 'page' : undefined"
                @click="moreOpen = false">
                <Icon :path="mdiCogOutline" :size="20" />Settings
              </RouterLink>
              <RouterLink
                v-if="isAdmin"
                to="/admin"
                class="sheet-item"
                :aria-label="withNotice('Admin', '/admin')"
                :aria-current="route.name === 'admin' ? 'page' : undefined"
                @click="moreOpen = false">
                <Icon :path="mdiShieldAccountOutline" :size="20" />Admin
                <span
                  v-if="adminNotice"
                  class="update-mark"
                  aria-hidden="true" />
              </RouterLink>
              <RouterLink
                :to="removedLocation"
                class="sheet-item"
                :aria-current="route.query.removed === '1' ? 'page' : undefined"
                @click="moreOpen = false">
                <Icon :path="mdiDeleteRestore" :size="20" />Removed listens
              </RouterLink>
            </div>
            <h4 id="sheet-theme-label" class="label sheet-label">Theme</h4>
            <RadioGroupRoot
              :model-value="theme"
              class="account-theme sheet-theme"
              aria-labelledby="sheet-theme-label"
              orientation="horizontal"
              @update:model-value="changeTheme">
              <RadioGroupItem
                v-for="item in themes"
                :key="item.value"
                :value="item.value"
                class="account-theme-item">
                <Icon :path="item.icon" :size="18" />{{ item.label }}
              </RadioGroupItem>
            </RadioGroupRoot>
            <p v-if="themeError" class="notice" role="alert">
              {{ themeError }}
            </p>
            <hr class="sheet-separator" />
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
  <CatalogSearchDialog v-model:open="searchOpen" :user="user" />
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
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 8px;
  border-radius: 5px;
  color: color-mix(in srgb, var(--text) 82%, transparent);
  font-size: 14px;
  text-decoration: none;
}
/* A dot on the corner of the icon, so it also shows on the icon-only rail */
.update-mark {
  position: absolute;
  top: 4px;
  left: 20px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--logo-accent);
}
.sheet-item .update-mark {
  top: 10px;
  left: 26px;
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
/* The divider sits outside the button so its highlight keeps the nav items'
   rounded inset shape */
.footer::before {
  content: "";
  display: block;
  margin-bottom: 6px;
  border-top: 1px solid var(--line);
}
/* Same inset, radius and label column as .nav-item; the 26px avatar is
   centred on the 18px icon column */
.account {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  padding: 4px 8px 4px 4px;
  border: none;
  border-radius: 5px;
  background: none;
  text-align: left;
  cursor: pointer;
}
.avatar-busy {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  background: color-mix(in srgb, var(--rail) 70%, transparent);
  font-size: 14px;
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
    padding: 4px 0;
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
  position: relative;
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
.sheet-item:focus-visible {
  outline-offset: -2px;
}
.sheet-account-head {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 18px 4px 10px;
}
.sheet-account-head .account-menu-name {
  font-size: 16px;
}
.sheet-theme {
  margin-bottom: 4px;
}
.sheet-theme .account-theme-item {
  min-height: 44px;
  font-size: 14px;
}
.sheet-separator {
  margin: 12px 0 8px;
  border: 0;
  border-top: 1px solid var(--line);
}
.sheet-logout {
  width: 100%;
  color: color-mix(in srgb, var(--down) 80%, var(--text));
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
/* The account menu and the phone sheet's account section */
.account-menu {
  width: 248px;
  padding: 6px;
}
.account-menu .menu-item {
  padding: 6px 10px;
  border-radius: var(--radius-s);
}
.account-menu .menu-item svg {
  flex: none;
  color: var(--muted);
}
.account-menu .menu-separator {
  margin: 6px -6px;
}
.account-menu .menu-label {
  padding: 4px 10px 6px;
  font-weight: 500;
}
.account-menu-head {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 6px 8px;
}
.account-menu-who {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.account-menu-name {
  overflow: hidden;
  font-size: 14px;
  font-weight: 650;
  line-height: 1.25;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.account-menu-status {
  display: flex;
  align-items: center;
  gap: 5px;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.25;
}
.account-menu-status svg {
  flex: none;
}
.account-menu-status.attention {
  color: var(--down);
}
/* A segmented control: the choices share one rounded track and the current
   one is drawn solid, like the primary button */
.account-theme {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 2px;
  padding: 2px;
  border-radius: var(--radius);
  background: color-mix(in srgb, var(--text) 6%, transparent);
}
.account-theme-item {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  min-width: 0;
  min-height: 30px;
  padding: 4px 6px;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  color: var(--muted);
  font: inherit;
  font-size: 13px;
  outline: none;
  cursor: pointer;
  -webkit-tap-highlight-color: transparent;
}
.account-theme-item svg {
  flex: none;
}
.account-theme-item[data-highlighted],
.account-theme-item:focus-visible {
  color: var(--text);
  background: color-mix(in srgb, var(--text) 9%, transparent);
}
.account-theme-item[data-state="checked"] {
  color: var(--bg);
  background: var(--text);
}
/* Keyboard focus on the current choice still needs a visible ring */
.account-theme-item:focus-visible {
  outline: 2px solid color-mix(in srgb, var(--text) 55%, var(--tint));
  outline-offset: 1px;
}
@media (hover: hover) {
  .account-theme-item:hover:not([data-state="checked"]) {
    color: var(--text);
    background: color-mix(in srgb, var(--text) 9%, transparent);
  }
}
.account-menu-error {
  margin: 6px 4px 0;
  color: var(--down);
  font-size: 12px;
}
/* Log out is set apart and drawn in a quiet red that strengthens on focus */
.account-menu .account-logout {
  color: color-mix(in srgb, var(--down) 80%, var(--text));
}
.account-menu .account-logout svg {
  color: currentColor;
}
.account-menu .account-logout[data-highlighted] {
  color: var(--down);
  background: color-mix(in srgb, var(--down) 12%, transparent);
}
.account-logout-busy {
  font-size: 16px;
  margin-inline: 1px;
}
@media (prefers-reduced-motion: no-preference) {
  .account-theme-item {
    transition:
      background-color var(--motion-fast) ease,
      color var(--motion-fast) ease;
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
