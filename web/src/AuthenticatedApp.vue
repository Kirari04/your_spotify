<script setup lang="ts">
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery } from "@tanstack/vue-query";
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import { showsAdmin } from "./admin/sections";
import {
  fetchSession,
  historyKey,
  queryClient,
  sessionClient,
  sessionKey,
} from "./api";
import AppShell from "./components/AppShell.vue";
import RouteContent from "./components/RouteContent.vue";
import SpotifyReconnectReminder from "./components/SpotifyReconnectReminder.vue";
import StartupState from "./components/StartupState.vue";
import UpdateReminder from "./components/UpdateReminder.vue";
import OnboardingHost from "./onboarding/OnboardingHost.vue";
import NowPlaying from "./playback/NowPlaying.vue";
import { rememberReturn, takeReturn } from "./router";
import { syncAccountTheme } from "./settings/account";

syncAccountTheme();

const route = useRoute();
const router = useRouter();
const session = useQuery({
  queryKey: sessionKey,
  queryFn: ({ signal }) => fetchSession(signal),
});
const { data: user, isError, isPending, refetch } = session;
const logoutError = ref(false);
const loginFailed = computed(
  () => route.name === "login" && Boolean(route.query.error),
);

watch(
  [user, () => route.name, loginFailed],
  ([current, page, failed], [previous]) => {
    if (previous && previous.id !== current?.id) {
      const oldHistoryKey = [...historyKey, previous.id];
      void queryClient.cancelQueries({ queryKey: oldHistoryKey });
      queryClient.removeQueries({ queryKey: oldHistoryKey });
    }
    if (route.meta.sharedStatistics) return;
    if (
      current === null &&
      page &&
      page !== "login" &&
      page !== "registrations-disabled"
    ) {
      rememberReturn(route.fullPath);
      void router.replace({ name: "login" });
    }
    if (current && page === "login" && !failed) {
      void router.replace(takeReturn());
    }
  },
  { immediate: true },
);

const logout = useMutation({
  mutationFn: async () => {
    try {
      await sessionClient.logout({});
    } catch (error) {
      if (ConnectError.from(error).code !== Code.Unauthenticated) throw error;
    }
  },
  onMutate: () => {
    logoutError.value = false;
  },
  onSuccess: async () => {
    await queryClient.cancelQueries({ queryKey: sessionKey });
    queryClient.setQueryData(sessionKey, null);
  },
  onError: () => {
    logoutError.value = true;
  },
});
</script>

<template>
  <RouterView
    v-if="
      (route.name === 'login' && (loginFailed || user === null)) ||
      route.name === 'registrations-disabled'
    " />
  <AppShell
    v-else-if="user && route.name !== 'login'"
    :key="user.id"
    :user="user"
    :logging-out="logout.isPending.value"
    @logout="logout.mutate()">
    <p v-if="logoutError" class="status-strip" role="alert">
      Could not log out. Please try again.
    </p>
    <SpotifyReconnectReminder :user="user" />
    <RouteContent>
      <RouterView v-slot="{ Component }">
        <component
          :is="Component"
          v-bind="route.name === 'history' ? { user } : {}" />
      </RouterView>
    </RouteContent>
    <NowPlaying :user="user" />
    <UpdateReminder v-if="showsAdmin(user)" :user-id="user.id" />
    <OnboardingHost :user="user" />
  </AppShell>
  <StartupState
    v-else
    :message="
      isError ? 'Could not load your session.' : 'Loading your session…'
    "
    :failed="isError && !isPending"
    @retry="refetch()" />
</template>
