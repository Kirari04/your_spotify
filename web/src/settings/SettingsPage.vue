<script setup lang="ts">
import { computed, watchEffect } from "vue";
import { useRoute, useRouter } from "vue-router";

import BlacklistPanel from "../catalog/BlacklistPanel.vue";
import PageHero from "../components/PageHero.vue";
import ImportsPage from "../imports/ImportsPage.vue";
import { useSettingsSession } from "./account";
import AccountPanel from "./AccountPanel.vue";
import AdminPanel from "./AdminPanel.vue";
import BudgetPanel from "./BudgetPanel.vue";
import MergeDuplicatesPanel from "./MergeDuplicatesPanel.vue";
import SpotifyUsagePanel from "./SpotifyUsagePanel.vue";
import StatisticsPanel from "./StatisticsPanel.vue";

import "./settings.css";

const route = useRoute();
const router = useRouter();
const user = useSettingsSession();

const tabs = [
  { id: "account", label: "Account" },
  { id: "statistics", label: "Statistics" },
  { id: "imports", label: "Imports" },
  { id: "admin", label: "Admin", admin: true },
  { id: "spotify-api", label: "Spotify API", admin: true },
];
const tab = computed(() => tabs.find(({ id }) => id === route.params.tab));
const visibleTabs = computed(() =>
  tabs.filter((item) => !item.admin || user.value?.admin),
);
watchEffect(() => {
  if (user.value && tab.value?.admin && !user.value.admin) {
    void router.replace("/settings/account");
  }
});
</script>

<template>
  <div v-if="user" class="settings-page">
    <PageHero title="Settings" :name="user.displayName || user.id" />
    <nav class="settings-tabs" aria-label="Settings">
      <RouterLink
        v-for="item in visibleTabs"
        :key="item.id"
        :to="`/settings/${item.id}`">
        {{ item.label }}
      </RouterLink>
    </nav>
    <AccountPanel v-if="tab?.id === 'account'" :user="user" />
    <template v-else-if="tab?.id === 'statistics'">
      <StatisticsPanel />
      <BlacklistPanel />
    </template>
    <ImportsPage v-else-if="tab?.id === 'imports'" :user="user" />
    <template v-else-if="user.admin">
      <template v-if="tab?.id === 'admin'">
        <AdminPanel :user="user" />
        <MergeDuplicatesPanel />
      </template>
      <SpotifyUsagePanel v-else-if="tab?.id === 'spotify-api'">
        <BudgetPanel class="settings-wide" />
      </SpotifyUsagePanel>
    </template>
  </div>
</template>

<style scoped>
.settings-page :deep(.no-cover) {
  border-radius: 50%;
}
.settings-tabs {
  display: flex;
  gap: 20px;
  overflow-x: auto;
  padding-inline: 28px;
  border-bottom: 1px solid var(--line);
}
.settings-tabs a {
  flex: none;
  padding: 11px 1px;
  border-bottom: 2px solid transparent;
  color: var(--muted);
  font-weight: 600;
  text-decoration: none;
}
.settings-tabs a:hover,
.settings-tabs a.router-link-exact-active {
  color: var(--text);
}
.settings-tabs a.router-link-exact-active {
  border-color: var(--text);
}
.settings-tabs a:focus-visible {
  outline-offset: -2px;
}
@media (max-width: 900px) {
  .settings-tabs {
    gap: 16px;
    padding-inline: 16px;
  }
}
</style>
