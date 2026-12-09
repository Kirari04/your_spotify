<script setup lang="ts">
import { mdiShieldLockOutline } from "@mdi/js";
import { computed } from "vue";
import { useRoute } from "vue-router";

import Icon from "../components/Icon.vue";
import PageHero from "../components/PageHero.vue";
import SectionTabs from "../components/SectionTabs.vue";
import { useSettingsSession } from "../settings/account";
import AccountsPanel from "./AccountsPanel.vue";
import AdminData from "./AdminData.vue";
import AdminOverview from "./AdminOverview.vue";
import BudgetPanel from "./BudgetPanel.vue";
import InstanceSwitches from "./InstanceSwitches.vue";
import { adminSections, showsAdmin } from "./sections";
import SpotifyUsagePanel from "./SpotifyUsagePanel.vue";

import "../settings/settings.css";

const route = useRoute();
const user = useSettingsSession();
const section = computed(
  () =>
    adminSections.find(({ id }) => id === route.params.section) ??
    adminSections[0],
);
const tabs = adminSections.map(({ id, label }) => ({
  to: `/admin/${id}`,
  label,
}));
</script>

<template>
  <div v-if="user && showsAdmin(user)" class="admin-page">
    <PageHero title="Admin" />
    <SectionTabs label="Admin" :items="tabs" />
    <p class="admin-intro">
      <span class="sr-only">{{ section.label }}: </span
      >{{ section.description }}
    </p>
    <AdminOverview v-if="section.id === 'overview'" />
    <div v-else-if="section.id === 'users'" class="settings-panels">
      <AccountsPanel :user="user" />
      <InstanceSwitches :only="['allowRegistrations']" wide />
    </div>
    <SpotifyUsagePanel v-else-if="section.id === 'spotify'">
      <BudgetPanel class="settings-wide" />
    </SpotifyUsagePanel>
    <AdminData v-else-if="section.id === 'data'" />
    <div v-else-if="section.id === 'features'" class="settings-panels">
      <InstanceSwitches />
      <section class="settings-panel settings-wide" aria-labelledby="sharing">
        <h2 id="sharing">Share links</h2>
        <p class="settings-note">
          Each listener creates, replaces and revokes their own read-only share
          link under
          <RouterLink to="/settings/account">Settings → Account</RouterLink>. A
          share link opens only its owner’s statistics, never this panel or
          anyone’s settings.
        </p>
      </section>
    </div>
  </div>
  <section v-else-if="user" class="admin-denied" aria-labelledby="denied">
    <Icon :path="mdiShieldLockOutline" :size="40" />
    <h1 id="denied">Admins only</h1>
    <p>
      The admin panel manages this instance for everyone, so only admins can
      open it. Ask an admin of this instance if you need access.
    </p>
    <div class="admin-denied-actions">
      <RouterLink class="button primary" to="/settings/account"
        >Open your settings</RouterLink
      >
      <RouterLink class="button" to="/history">Go to History</RouterLink>
    </div>
  </section>
</template>

<style scoped>
.admin-intro {
  margin: 0;
  padding: 14px 28px;
  border-bottom: 1px solid var(--line);
  color: var(--muted);
  line-height: 1.5;
}
.admin-denied {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  max-width: 34rem;
  margin: 0 auto;
  padding: 18vh 16px 48px;
  text-align: center;
  color: var(--muted);
}
.admin-denied h1 {
  color: var(--text);
  font-size: 24px;
}
.admin-denied p {
  margin: 0;
  line-height: 1.5;
}
.admin-denied-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
  margin-top: 8px;
}
@media (max-width: 900px) {
  .admin-intro {
    padding: 12px 16px;
  }
  .admin-denied {
    padding-top: 12vh;
  }
}
</style>
