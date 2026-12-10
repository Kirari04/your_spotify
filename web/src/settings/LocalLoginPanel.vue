<script setup lang="ts">
import { computed, ref, watch } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import {
  normalizeUsername,
  passwordProblem,
  passwordRule,
  usernameProblem,
} from "../localLogin";
import { settingsError, useLocalLogin, useSetLocalLogin } from "./account";

const { data, isPending, isError, refetch } = useLocalLogin();
const save = useSetLocalLogin();

const enabled = computed(() => !!data.value?.username);
const username = ref("");
watch(
  data,
  (next, previous) => {
    const before = previous?.username || previous?.suggestedUsername || "";
    if (next && (username.value === "" || username.value === before))
      username.value = next.username || next.suggestedUsername;
  },
  { immediate: true },
);
const password = ref("");
const repeated = ref("");
const attempted = ref(false);
const message = ref("");

const usernameChanged = computed(
  () => normalizeUsername(username.value) !== (data.value?.username ?? ""),
);
const usernameHint = computed(() => usernameProblem(username.value));
const passwordHint = computed(() =>
  // An enabled account can keep its password by leaving both fields empty.
  enabled.value && !password.value && !repeated.value
    ? ""
    : passwordProblem(password.value, repeated.value),
);
const canSave = computed(
  () =>
    !save.isPending.value &&
    (!enabled.value || usernameChanged.value || !!password.value),
);

function edit() {
  message.value = "";
  save.reset();
}

async function submit() {
  if (!canSave.value) return;
  attempted.value = true;
  message.value = "";
  if (usernameHint.value || passwordHint.value) return;
  const turningOn = !enabled.value;
  try {
    await save.mutateAsync({
      username: usernameChanged.value ? username.value : "",
      password: password.value,
    });
    password.value = repeated.value = "";
    attempted.value = false;
    username.value = data.value?.username ?? normalizeUsername(username.value);
    message.value = turningOn
      ? "Password sign-in is on."
      : "Sign-in details saved.";
  } catch {
    // The panel shows the mutation error.
  }
}
</script>

<template>
  <section
    class="settings-panel settings-wide"
    aria-labelledby="password-sign-in">
    <h2 id="password-sign-in">Password sign-in</h2>
    <p class="settings-note">
      Log in with a username and password as well as with Spotify, for example
      while Spotify is unavailable. Collecting your listens still uses your
      Spotify connection.
    </p>
    <template v-if="isPending">
      <p class="sr-only" role="status">Loading password sign-in…</p>
      <div aria-hidden="true" class="local-skeleton">
        <SkeletonBlock class="local-skeleton-field" />
        <SkeletonBlock class="local-skeleton-field" />
        <SkeletonBlock class="settings-skeleton-button" />
      </div>
    </template>
    <template v-else-if="isError && !data">
      <p class="settings-error" role="alert">
        Could not load password sign-in.
      </p>
      <button class="button" type="button" @click="refetch()">Try again</button>
    </template>
    <form v-else class="local-form" novalidate @submit.prevent="submit">
      <p class="settings-status local-state">
        {{
          enabled
            ? `Password sign-in is on for ${data?.username}.`
            : "Password sign-in is off."
        }}
      </p>
      <label class="settings-field">
        Username
        <input
          v-model="username"
          class="settings-control"
          name="username"
          type="text"
          autocomplete="username"
          autocapitalize="none"
          spellcheck="false"
          :readonly="save.isPending.value"
          :aria-invalid="(attempted && !!usernameHint) || undefined"
          aria-describedby="local-username-hint"
          @input="edit" />
      </label>
      <label class="settings-field">
        {{ enabled ? "New password" : "Password" }}
        <input
          v-model="password"
          class="settings-control"
          name="new-password"
          type="password"
          autocomplete="new-password"
          :readonly="save.isPending.value"
          :aria-invalid="(attempted && !!passwordHint) || undefined"
          aria-describedby="local-password-hint"
          @input="edit" />
      </label>
      <label class="settings-field">
        Repeat the password
        <input
          v-model="repeated"
          class="settings-control"
          name="repeat-password"
          type="password"
          autocomplete="new-password"
          :readonly="save.isPending.value"
          :aria-invalid="(attempted && !!passwordHint) || undefined"
          aria-describedby="local-password-hint"
          @input="edit" />
      </label>
      <button class="button primary" type="submit" :aria-disabled="!canSave">
        <span class="stable-label">
          <span :aria-hidden="save.isPending.value">{{
            enabled ? "Save sign-in details" : "Turn on password sign-in"
          }}</span>
          <span :aria-hidden="!save.isPending.value">Saving…</span>
        </span>
      </button>
    </form>
    <template v-if="data">
      <p
        id="local-username-hint"
        class="settings-status"
        :class="{ 'settings-error': attempted && usernameHint }">
        {{
          attempted && usernameHint
            ? usernameHint
            : !enabled && !data.suggestedUsername
              ? "Choose a username. Others on this server cannot use the same one."
              : "Usernames ignore capitalization and are unique on this server."
        }}
      </p>
      <p
        id="local-password-hint"
        class="settings-status"
        :class="{ 'settings-error': attempted && passwordHint }">
        {{
          attempted && passwordHint
            ? passwordHint
            : enabled
              ? `Leave the password fields empty to keep your password. ${passwordRule}`
              : passwordRule
        }}
      </p>
    </template>
    <p v-if="save.error.value" class="settings-error" role="alert">
      {{
        settingsError(
          save.error.value,
          "Could not save your sign-in details. Try again.",
        )
      }}
    </p>
    <p v-else-if="message" class="settings-status" role="status">
      {{ message }}
    </p>
  </section>
</template>

<style scoped>
.local-form {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr)) auto;
  align-items: end;
  gap: 8px;
}
.local-state {
  grid-column: 1 / -1;
  margin: 0 0 4px;
}
.local-form + .settings-status,
.local-form ~ .settings-status {
  margin-top: 8px;
}
.local-skeleton {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: end;
}
.local-skeleton-field {
  flex: 1 1 10rem;
  height: 36px;
  border-radius: var(--radius);
}
@media (max-width: 760px) {
  .local-form {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
