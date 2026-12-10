<script setup lang="ts">
import { computed, ref, useId, watch } from "vue";

import {
  normalizeUsername,
  passwordProblem,
  passwordRule,
  usernameProblem,
} from "../localLogin";
import { settingsError, useSetLocalLogin } from "../settings/account";

import "../settings/settings.css";

/** Turns on password sign-in, as Settings → Account does, in a compact form. */
const props = defineProps<{ suggestedUsername: string }>();
const emit = defineEmits<{ saved: [username: string] }>();
defineSlots<{ actions?: () => unknown }>();

const id = useId();
const save = useSetLocalLogin();
const username = ref(props.suggestedUsername);
watch(
  () => props.suggestedUsername,
  (next, previous) => {
    if (next && (username.value === "" || username.value === previous))
      username.value = next;
  },
);
const password = ref("");
const repeated = ref("");
const attempted = ref(false);
const usernameHint = computed(() => usernameProblem(username.value));
const passwordHint = computed(() =>
  passwordProblem(password.value, repeated.value),
);

function edit() {
  save.reset();
}

async function submit() {
  if (save.isPending.value) return;
  attempted.value = true;
  if (usernameHint.value || passwordHint.value) return;
  const name = normalizeUsername(username.value);
  try {
    await save.mutateAsync({ username: name, password: password.value });
    password.value = repeated.value = "";
    emit("saved", name);
  } catch {
    // The form shows the mutation error.
  }
}
</script>

<template>
  <form class="welcome-sign-in" novalidate @submit.prevent="submit">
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
        :aria-describedby="`${id}-username`"
        @input="edit" />
    </label>
    <p
      :id="`${id}-username`"
      class="settings-status field-note"
      :class="{ 'settings-error': attempted && usernameHint }">
      {{
        attempted && usernameHint
          ? usernameHint
          : "Usernames ignore capitalization and are unique on this server."
      }}
    </p>
    <label class="settings-field">
      Password
      <input
        v-model="password"
        class="settings-control"
        name="new-password"
        type="password"
        autocomplete="new-password"
        :readonly="save.isPending.value"
        :aria-invalid="(attempted && !!passwordHint) || undefined"
        :aria-describedby="`${id}-password`"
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
        :aria-describedby="`${id}-password`"
        @input="edit" />
    </label>
    <p
      :id="`${id}-password`"
      class="settings-status field-note"
      :class="{ 'settings-error': attempted && passwordHint }">
      {{ attempted && passwordHint ? passwordHint : passwordRule }}
    </p>
    <p v-if="save.error.value" class="settings-error" role="alert">
      {{
        settingsError(
          save.error.value,
          "Could not save your sign-in details. Try again.",
        )
      }}
    </p>
    <div class="onboarding-actions">
      <slot name="actions" />
      <button
        class="button primary"
        type="submit"
        :aria-disabled="save.isPending.value">
        <span class="stable-label">
          <span :aria-hidden="save.isPending.value">Save and continue</span>
          <span :aria-hidden="!save.isPending.value">Saving…</span>
        </span>
      </button>
    </div>
  </form>
</template>

<style scoped>
.welcome-sign-in {
  display: grid;
  gap: 8px;
  margin-top: 14px;
}
.welcome-sign-in .field-note {
  margin: -2px 0 4px;
  font-size: 13px;
}
.welcome-sign-in .onboarding-actions {
  margin-top: 8px;
}
</style>
