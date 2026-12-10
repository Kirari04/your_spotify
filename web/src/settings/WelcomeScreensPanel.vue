<script setup lang="ts">
import { computed } from "vue";

import {
  onboardingState,
  replay,
  useOnboarding,
} from "../onboarding/onboarding";
import { useLocalLogin } from "./account";

const onboarding = useOnboarding();
const state = computed(() => onboardingState(onboarding.data.value));
// Loaded here so a replay shows an existing local sign-in right away.
useLocalLogin();
</script>

<template>
  <section
    class="settings-panel settings-wide"
    aria-labelledby="welcome-screens">
    <h2 id="welcome-screens">Welcome screens</h2>
    <p class="settings-note">
      See the screens new accounts start with again. Replaying them changes
      nothing in your account.
    </p>
    <div class="settings-line">
      <span>Getting started</span>
      <button class="button" type="button" @click="replay = 'getting-started'">
        Replay getting started
      </button>
    </div>
    <div class="settings-line">
      <span>Listening history tour</span>
      <button
        v-if="state?.historyReady"
        class="button"
        type="button"
        @click="replay = 'history-ready'">
        Replay listening history tour
      </button>
      <span v-else-if="onboarding.isPending.value" class="settings-status">
        Loading…
      </span>
      <span v-else class="welcome-later">
        Available after an import adds your past plays.
        <RouterLink to="/settings/imports">Import past listens</RouterLink>
      </span>
    </div>
  </section>
</template>

<style scoped>
.welcome-later {
  color: var(--muted);
  line-height: 1.5;
}
.welcome-later a {
  color: var(--text);
  text-underline-offset: 3px;
}
.settings-line .settings-status {
  margin: 0;
}
</style>
