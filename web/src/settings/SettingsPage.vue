<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import { settingsSections, showsAdmin } from "../admin/sections";
import BlacklistPanel from "../catalog/BlacklistPanel.vue";
import { accountName, avatarSource } from "../components/accountIdentity";
import PageHero from "../components/PageHero.vue";
import SectionTabs from "../components/SectionTabs.vue";
import ImportsPage from "../imports/ImportsPage.vue";
import { useSettingsSession } from "./account";
import AccountPanel from "./AccountPanel.vue";
import StatisticsPanel from "./StatisticsPanel.vue";

import "./settings.css";

const route = useRoute();
const user = useSettingsSession();
const tab = computed(() => String(route.params.tab));
const section = computed(() =>
  settingsSections.find(({ id }) => id === tab.value),
);
const tabs = settingsSections.map(({ id, label }) => ({
  to: `/settings/${id}`,
  label,
}));
</script>

<template>
  <div v-if="user" class="settings-page">
    <PageHero
      title="Settings"
      :name="accountName(user)"
      :cover="avatarSource(user.imageUrl)" />
    <SectionTabs label="Settings" :items="tabs" />
    <p v-if="section" class="settings-intro">
      {{ section.description }}
      <template v-if="showsAdmin(user)">
        Settings for everyone on this instance are in
        <RouterLink to="/admin">Admin</RouterLink>.
      </template>
    </p>
    <AccountPanel v-if="tab === 'account'" :user="user" />
    <template v-else-if="tab === 'statistics'">
      <StatisticsPanel />
      <BlacklistPanel />
    </template>
    <ImportsPage v-else-if="tab === 'imports'" :user="user" />
  </div>
</template>

<style scoped>
/* The account picture, or its initial, is round like the sidebar avatar */
.settings-page :deep(.cover) {
  border-radius: 50%;
}
.settings-intro {
  margin: 0;
  padding: 14px 28px;
  border-bottom: 1px solid var(--line);
  color: var(--muted);
  line-height: 1.5;
}
.settings-intro a {
  color: inherit;
  text-underline-offset: 3px;
}
@media (max-width: 900px) {
  .settings-intro {
    padding: 12px 16px;
  }
}
</style>
