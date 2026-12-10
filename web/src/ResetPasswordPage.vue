<script setup lang="ts">
import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/vue-query";
import { computed, ref, watch } from "vue";
import { useRoute } from "vue-router";

import { queryClient, sessionClient, sessionKey } from "./api";
import BrandMark from "./components/BrandMark.vue";
import {
  localLoginError,
  passwordProblem,
  passwordRule,
  usernameProblem,
} from "./localLogin";

const route = useRoute();
// Browsers never send the fragment to the server, so the token stays out of
// request logs.
const token = computed(() => route.hash.replace(/^#/, ""));
const reset = useQuery({
  queryKey: computed(() => ["password-reset", token.value]),
  enabled: computed(() => !!token.value),
  retry: false,
  staleTime: Infinity,
  // The key holds the token; drop it from the cache when the page closes.
  gcTime: 0,
  queryFn: ({ signal }) =>
    sessionClient.getPasswordReset({ token: token.value }, { signal }),
});
const invalidLink = computed(
  () =>
    !token.value ||
    (reset.isError.value &&
      ConnectError.from(reset.error.value).code === Code.NotFound),
);

const username = ref("");
const password = ref("");
const repeated = ref("");
watch(
  () => reset.data.value,
  (data) => {
    if (data) username.value = data.username || data.suggestedUsername;
  },
  { immediate: true },
);
const choosesUsername = computed(() => !reset.data.value?.username);
const attempted = ref(false);
const usernameHint = computed(() =>
  choosesUsername.value ? usernameProblem(username.value) : "",
);
const passwordHint = computed(() =>
  passwordProblem(password.value, repeated.value),
);
const saving = ref(false);
const saveError = ref("");
const savedUsername = ref("");

async function save() {
  if (saving.value) return;
  attempted.value = true;
  saveError.value = "";
  if (usernameHint.value || passwordHint.value) return;
  saving.value = true;
  try {
    const result = await sessionClient.resetPassword({
      token: token.value,
      username: choosesUsername.value ? username.value : "",
      password: password.value,
    });
    password.value = repeated.value = "";
    savedUsername.value = result.username;
    // The link is used up; keep no copy of its token.
    queryClient.removeQueries({ queryKey: ["password-reset"] });
    // The reset signed the account out everywhere, possibly in this browser.
    void queryClient.invalidateQueries({ queryKey: sessionKey });
  } catch (error) {
    saveError.value = localLoginError(
      error,
      "Could not set the new password. Try again.",
    );
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <main class="centered auth-screen">
    <h1 class="wordmark">
      <BrandMark />
      Set a new password
    </h1>
    <template v-if="savedUsername">
      <p class="welcome" role="status">
        Your password has been changed and you have been signed out everywhere.
        Log in with the username <strong>{{ savedUsername }}</strong> and your
        new password.
      </p>
      <RouterLink class="button primary action" to="/login"
        >Go to login</RouterLink
      >
    </template>
    <template v-else-if="invalidLink">
      <p class="notice reset-notice" role="alert">
        This reset link is invalid, expired or already used. Ask an admin for a
        new one.
      </p>
      <RouterLink class="button action" to="/login">Go to login</RouterLink>
    </template>
    <template v-else-if="reset.isError.value">
      <p class="notice reset-notice" role="alert">
        Could not check this reset link.
      </p>
      <button class="button action" type="button" @click="reset.refetch()">
        Try again
      </button>
    </template>
    <p v-else-if="reset.isPending.value" class="welcome" role="status">
      Checking the reset link…
    </p>
    <form
      v-else
      class="reset-form"
      novalidate
      aria-describedby="reset-intro"
      @submit.prevent="save">
      <p id="reset-intro" class="welcome">
        Choose a new password for
        <strong>{{ reset.data.value?.displayName }}</strong
        >. Saving it signs this account out on every device.
      </p>
      <label class="field">
        Username
        <input
          v-model="username"
          name="username"
          type="text"
          autocomplete="username"
          autocapitalize="none"
          spellcheck="false"
          :readonly="!choosesUsername"
          :aria-invalid="(attempted && !!usernameHint) || undefined"
          :aria-describedby="
            choosesUsername ? 'reset-username-hint' : undefined
          " />
      </label>
      <p
        v-if="choosesUsername"
        id="reset-username-hint"
        class="hint"
        :class="{ problem: attempted && usernameHint }">
        {{
          attempted && usernameHint
            ? usernameHint
            : "This account has no username yet. Confirm or change this one."
        }}
      </p>
      <label class="field">
        New password
        <input
          v-model="password"
          name="new-password"
          type="password"
          autocomplete="new-password"
          :aria-invalid="(attempted && !!passwordHint) || undefined"
          aria-describedby="reset-password-hint" />
      </label>
      <label class="field">
        Repeat the new password
        <input
          v-model="repeated"
          name="repeat-password"
          type="password"
          autocomplete="new-password"
          :aria-invalid="(attempted && !!passwordHint) || undefined"
          aria-describedby="reset-password-hint" />
      </label>
      <p
        id="reset-password-hint"
        class="hint"
        :class="{ problem: attempted && passwordHint }">
        {{ attempted && passwordHint ? passwordHint : passwordRule }}
      </p>
      <p v-if="saveError" class="hint problem" role="alert">{{ saveError }}</p>
      <button
        class="button primary action"
        type="submit"
        :aria-disabled="saving">
        {{ saving ? "Saving…" : "Save new password" }}
      </button>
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
.welcome strong {
  color: var(--text);
}
.reset-notice {
  max-width: 44ch;
  text-align: left;
}
.action {
  width: min(100%, 300px);
  min-height: 44px;
  padding: 8px 24px;
  font-weight: 600;
}
.reset-form {
  display: grid;
  justify-items: center;
  gap: 12px;
  width: min(100%, 340px);
  text-align: left;
}
.reset-form .welcome {
  text-align: center;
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
.field input:read-only {
  color: var(--muted);
}
.hint {
  width: 100%;
  margin: -4px 0 0;
  color: var(--muted);
  font-size: 13px;
  line-height: 1.5;
}
.hint.problem {
  color: var(--down);
}
.reset-form .action {
  width: 100%;
}
</style>
