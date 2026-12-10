<script setup lang="ts">
import { mdiClose } from "@mdi/js";
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from "reka-ui";
import { nextTick, ref, watch } from "vue";

import Icon from "../components/Icon.vue";
import { useLocalLogin } from "../settings/account";
import WelcomeSignInForm from "./WelcomeSignInForm.vue";

import "./onboarding.css";

defineProps<{ replaying?: boolean }>();
const emit = defineEmits<{ close: [] }>();

const step = ref<"sign-in" | "imports">("sign-in");
const heading = ref<HTMLElement>();
const localLogin = useLocalLogin();
// Read once, so saving in this dialog moves on instead of switching views.
// Unknown until the current sign-in loads, so the form never replaces
// details it could not see.
const existing = ref<string>();
watch(
  localLogin.data,
  (data) => {
    if (existing.value === undefined && data) existing.value = data.username;
  },
  { immediate: true },
);
const savedName = ref("");

function focusHeading(event?: Event) {
  event?.preventDefault();
  heading.value?.focus({ preventScroll: true });
}

async function next() {
  step.value = "imports";
  await nextTick();
  focusHeading();
}

function saved(username: string) {
  savedName.value = username;
  void next();
}
</script>

<template>
  <DialogRoot :open="true" @update:open="!$event && emit('close')">
    <DialogPortal>
      <DialogOverlay class="onboarding-overlay" />
      <DialogContent
        class="onboarding-dialog getting-started"
        @open-auto-focus="focusHeading"
        @interact-outside="$event.preventDefault()">
        <p class="onboarding-step">
          Getting started · Step {{ step === "sign-in" ? 1 : 2 }} of 2
        </p>
        <template v-if="step === 'sign-in'">
          <DialogTitle as-child>
            <h2 ref="heading" tabindex="-1">Welcome to Your Spotify</h2>
          </DialogTitle>
          <DialogDescription>
            <template v-if="!replaying">You signed in with Spotify. </template
            >Optionally add a username and password so you can also sign in to
            this server while Spotify is unavailable. You can also set this up
            later in Settings → Account.
          </DialogDescription>
          <template v-if="existing === undefined && localLogin.isError.value">
            <p class="settings-error" role="alert">
              Could not check password sign-in.
            </p>
            <div class="onboarding-actions">
              <button
                type="button"
                class="button"
                :aria-disabled="localLogin.isFetching.value"
                @click="!localLogin.isFetching.value && localLogin.refetch()">
                Try again
              </button>
              <button type="button" class="button primary" @click="next">
                Continue
              </button>
            </div>
          </template>
          <p v-else-if="existing === undefined" class="settings-status">
            Checking password sign-in…
          </p>
          <template v-else-if="existing">
            <p class="local-ready" role="status">
              Password sign-in is already on for
              <strong>{{ existing }}</strong
              >. You can change it in Settings → Account.
            </p>
            <div class="onboarding-actions">
              <button type="button" class="button primary" @click="next">
                Continue
              </button>
            </div>
          </template>
          <WelcomeSignInForm
            v-else
            :suggested-username="localLogin.data.value?.suggestedUsername ?? ''"
            @saved="saved">
            <template #actions>
              <button type="button" class="button" @click="next">
                Set up later
              </button>
            </template>
          </WelcomeSignInForm>
        </template>
        <template v-else>
          <DialogTitle as-child>
            <h2 ref="heading" tabindex="-1">Your listening, recorded</h2>
          </DialogTitle>
          <p v-if="savedName" class="settings-status" role="status">
            Password sign-in is on for {{ savedName }}.
          </p>
          <DialogDescription>
            Your Spotify records the songs you play from now on, automatically.
            To bring in your older plays, import your Spotify data export.
            Request your extended streaming history from Spotify, or upload
            export files you already have.
          </DialogDescription>
          <div class="onboarding-actions">
            <button type="button" class="button" @click="emit('close')">
              Keep listening
            </button>
            <RouterLink
              to="/settings/imports"
              class="button primary"
              @click="emit('close')">
              Import past listens
            </RouterLink>
          </div>
        </template>
        <DialogClose
          class="icon-button onboarding-close"
          :aria-label="replaying ? 'Close' : 'Close getting started'">
          <Icon :path="mdiClose" />
        </DialogClose>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.local-ready {
  margin: 12px 0 0;
}
</style>
