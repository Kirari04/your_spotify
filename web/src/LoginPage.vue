<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { fetchSession, queryClient, sessionClient, sessionKey } from "./api";
import BrandMark from "./components/BrandMark.vue";
import { localLoginError } from "./localLogin";
import { takeReturn } from "./router";

defineProps<{ registrationsClosed?: boolean }>();
const route = useRoute();
const router = useRouter();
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
    return `Spotify is blocking requests from this server until ${date.format(until)}. Accounts with a password can still sign in below.`;
  }
  return "Logging in with Spotify failed. The server logs have the details.";
});

const username = ref("");
const password = ref("");
const signingIn = ref(false);
const signInError = ref("");

async function signIn() {
  if (signingIn.value) return;
  if (!username.value.trim() || !password.value) {
    signInError.value = "Enter your username and password.";
    return;
  }
  signingIn.value = true;
  signInError.value = "";
  try {
    await sessionClient.signIn({
      username: username.value,
      password: password.value,
    });
    password.value = "";
    await queryClient.cancelQueries({ queryKey: sessionKey });
    const user = await queryClient.fetchQuery({
      queryKey: sessionKey,
      queryFn: ({ signal }) => fetchSession(signal),
      staleTime: 0,
    });
    // A failed Spotify sign-in leaves its error in the URL, which keeps the
    // app on this page. Leave it for the page the listener came from.
    if (user && route.query.error) await router.replace(takeReturn());
  } catch (failure) {
    signInError.value = localLoginError(
      failure,
      "Could not sign in. Try again.",
    );
  } finally {
    signingIn.value = false;
  }
}
</script>

<template>
  <main class="centered auth-screen">
    <h1 class="wordmark">
      <BrandMark />
      {{ registrationsClosed ? "Registrations are closed" : "Your Spotify" }}
    </h1>
    <p v-if="registrationsClosed" class="welcome">
      This server is closed to new accounts. Existing listeners can log in with
      their Spotify account or their password.
    </p>
    <p v-else class="welcome">
      Your complete listening history, on your own server. Log in with the
      Spotify account it records.
    </p>
    <p v-if="error" role="alert" class="notice login-error">{{ error }}</p>
    <a class="button primary login" href="/oauth/spotify"
      >Log in with Spotify</a
    >
    <form
      class="password-login"
      aria-labelledby="password-login-heading"
      @submit.prevent="signIn">
      <h2 id="password-login-heading" class="divider">
        <span>or use your password</span>
      </h2>
      <label class="field">
        Username
        <input
          v-model="username"
          name="username"
          type="text"
          autocomplete="username"
          autocapitalize="none"
          spellcheck="false"
          required
          :aria-invalid="signInError ? true : undefined"
          :aria-describedby="
            signInError ? 'password-login-error' : undefined
          " />
      </label>
      <label class="field">
        Password
        <input
          v-model="password"
          name="password"
          type="password"
          autocomplete="current-password"
          required
          :aria-invalid="signInError ? true : undefined"
          :aria-describedby="
            signInError ? 'password-login-error' : undefined
          " />
      </label>
      <p
        v-if="signInError"
        id="password-login-error"
        class="password-error"
        role="alert">
        {{ signInError }}
      </p>
      <button class="button login" type="submit" :aria-disabled="signingIn">
        {{ signingIn ? "Logging in…" : "Log in with password" }}
      </button>
      <p class="hint">
        Set a password in Settings after logging in with Spotify. If you forgot
        it, ask your admin for a reset link.
      </p>
    </form>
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
.password-login {
  display: grid;
  justify-items: center;
  gap: 12px;
  width: min(100%, 300px);
  text-align: left;
}
.divider {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  margin: 8px 0 0;
  color: var(--muted);
  font-size: 14px;
  font-weight: 500;
}
.divider::before,
.divider::after {
  content: "";
  flex: 1;
  border-top: 1px solid var(--line);
}
.field {
  display: grid;
  gap: 6px;
  width: 100%;
}
.field input {
  min-height: 44px;
  width: 100%;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  font: inherit;
}
.password-error {
  width: 100%;
  margin: 0;
  color: var(--down);
}
.password-login .login {
  width: 100%;
  margin-top: 0;
}
.hint {
  margin: 0;
  color: var(--muted);
  font-size: 13px;
  line-height: 1.5;
  text-align: center;
}
</style>
