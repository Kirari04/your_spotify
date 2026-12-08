<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import BrandMark from "./components/BrandMark.vue";

defineProps<{ registrationsClosed?: boolean }>();
const route = useRoute();
const error = computed(() => {
  if (!route.query.error) return "";
  const until = new Date(String(route.query.until ?? ""));
  if (
    route.query.error === "spotify_rate_limited" &&
    !Number.isNaN(until.getTime())
  ) {
    const date = new Intl.DateTimeFormat("en-US", {
      dateStyle: "medium",
      timeStyle: "short",
    });
    return `Spotify is blocking requests from this server until ${date.format(until)}.`;
  }
  return "Logging in with Spotify failed. The server logs have the details.";
});
</script>

<template>
  <main class="centered auth-screen">
    <h1 class="wordmark">
      <BrandMark />
      {{ registrationsClosed ? "Registrations are closed" : "Your Spotify" }}
    </h1>
    <p v-if="registrationsClosed" class="welcome">
      This server is closed to new accounts. Existing listeners can log in with
      their Spotify account.
    </p>
    <p v-else class="welcome">
      Your complete listening history, on your own server. Log in with the
      Spotify account it records.
    </p>
    <p v-if="error" role="alert" class="notice login-error">{{ error }}</p>
    <a class="button primary login" href="/oauth/spotify"
      >Log in with Spotify</a
    >
  </main>
</template>

<style scoped>
.welcome {
  color: var(--muted);
  max-width: 40ch;
  font-size: 16px;
  line-height: 1.5;
  margin: 0;
  text-wrap: balance;
}
.login-error {
  max-width: 44ch;
  text-align: left;
}
.login {
  width: min(100%, 300px);
  min-height: 44px;
  margin-top: 8px;
  padding: 8px 24px;
  font-weight: 600;
}
</style>
