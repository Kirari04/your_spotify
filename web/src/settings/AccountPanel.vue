<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute } from "vue-router";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import { ManageShareLinkRequest_Action as ShareAction } from "../gen/yourspotify/v1/account_pb";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { rememberReturn } from "../router";
import {
  formatSpotifyAuthorizationExpiry,
  spotifyAuthorizationExpiry,
} from "../spotifyAuthorization";
import {
  settingsError,
  useAccountPreferences,
  useChangeDisplayName,
  useManageShareLink,
  useSaveTheme,
} from "./account";
import ConfirmAction from "./ConfirmAction.vue";
import LocalLoginPanel from "./LocalLoginPanel.vue";
import TrackingSummary from "./TrackingSummary.vue";
import WelcomeScreensPanel from "./WelcomeScreensPanel.vue";

const props = defineProps<{ user: SessionUser }>();
const route = useRoute();
const { data, isPending, isError, refetch } = useAccountPreferences(true);
const spotifyExpiry = computed(() => {
  const expiry = spotifyAuthorizationExpiry(props.user);
  return expiry && formatSpotifyAuthorizationExpiry(expiry, props.user);
});

const name = ref(props.user.displayName);
const savedName = computed(
  () => data.value?.displayName ?? props.user.displayName,
);
watch(savedName, (next, previous) => {
  if (name.value === previous) name.value = next;
});
const nameLength = computed(() => Array.from(name.value.trim()).length);
const invalidName = computed(
  () =>
    nameLength.value > 64 ||
    (nameLength.value < 2 && name.value !== savedName.value),
);
const rename = useChangeDisplayName();
const nameMessage = ref("");
const canSaveName = computed(
  () =>
    !rename.isPending.value &&
    nameLength.value >= 2 &&
    nameLength.value <= 64 &&
    name.value.trim() !== savedName.value,
);
function editName() {
  nameMessage.value = "";
  rename.reset();
}
async function saveName() {
  if (!canSaveName.value) return;
  nameMessage.value = "";
  try {
    await rename.mutateAsync(name.value.trim());
    name.value = savedName.value;
    nameMessage.value = "Display name saved.";
  } catch {
    // The form shows the mutation error.
  }
}

const themes = [
  { value: "system", label: "Follow system" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
] as const;
const selectedTheme = computed(() => {
  const value = data.value?.preferences?.theme;
  return value === "dark" || value === "light" ? value : "system";
});
const { saveTheme, isPending: savingTheme, error: themeError } = useSaveTheme();
function changeTheme(choice: (typeof themes)[number]["value"]) {
  if (!savingTheme.value && choice !== selectedTheme.value)
    void saveTheme(choice).catch(() => {});
}

const link = computed(() =>
  data.value?.shareToken
    ? new URL(
        `/share/${encodeURIComponent(data.value.shareToken)}`,
        window.location.origin,
      ).href
    : "",
);
const share = useManageShareLink();
const confirm = ref<ShareAction>();
const shareStatus = ref("");
const copyError = ref("");
const copyField = ref<HTMLInputElement | null>(null);
const createLinkButton = ref<HTMLButtonElement | null>(null);
const shareInvoker = ref<HTMLButtonElement | null>(null);

async function copyLink() {
  copyError.value = "";
  shareStatus.value = "";
  try {
    await navigator.clipboard.writeText(link.value);
    shareStatus.value = "Link copied.";
  } catch {
    copyField.value?.focus();
    copyField.value?.select();
    copyError.value =
      "Could not copy the link. Copy it from the selected field.";
  }
}

async function updateLink(action: ShareAction) {
  if (share.isPending.value) return;
  const hadLink = !!link.value;
  shareStatus.value = "";
  copyError.value = "";
  try {
    await share.mutateAsync(action);
    shareStatus.value =
      action === ShareAction.REVOKE
        ? "Share link revoked."
        : hadLink
          ? "Share link replaced."
          : "Share link created.";
    confirm.value = undefined;
  } catch {
    // The panel or confirmation shows the mutation error.
  }
}

function prompt(action: ShareAction, event: MouseEvent) {
  share.reset();
  shareInvoker.value = event.currentTarget as HTMLButtonElement;
  confirm.value = action;
}
</script>

<template>
  <div v-if="isError && !data" class="settings-panel">
    <p class="settings-error" role="alert">
      Could not load your account settings.
    </p>
    <button class="button" type="button" @click="refetch()">Try again</button>
  </div>
  <div v-else-if="isPending" class="settings-panels">
    <div
      v-for="panel in 4"
      :key="panel"
      class="settings-panel"
      aria-hidden="true">
      <SkeletonBlock class="settings-skeleton-heading" />
      <SkeletonBlock v-if="panel > 2" class="settings-skeleton-note" />
      <div v-if="panel !== 3" class="settings-skeleton-line">
        <SkeletonBlock class="settings-skeleton-label" />
        <SkeletonBlock
          :class="
            panel === 2
              ? 'settings-skeleton-control'
              : 'settings-skeleton-label'
          " />
      </div>
      <SkeletonBlock
        :class="
          panel === 1 ? 'account-skeleton-field' : 'settings-skeleton-button'
        " />
    </div>
    <p class="sr-only" role="status">Loading account settings…</p>
  </div>
  <div v-else class="settings-panels">
    <section class="settings-panel" aria-labelledby="account-details">
      <h2 id="account-details">Account details</h2>
      <div class="settings-line">
        <span>Account ID</span>
        <span class="num settings-id">{{ user.id }}</span>
      </div>
      <form class="settings-form" @submit.prevent="saveName">
        <label class="settings-field">
          Display name
          <input
            v-model="name"
            class="settings-control"
            type="text"
            required
            :readonly="rename.isPending.value"
            :aria-invalid="invalidName || undefined"
            :aria-describedby="
              invalidName
                ? 'display-name-hint'
                : rename.error.value
                  ? 'display-name-error'
                  : undefined
            "
            @input="editName" />
        </label>
        <button
          class="button primary"
          type="submit"
          :aria-disabled="!canSaveName">
          <span class="stable-label">
            <span :aria-hidden="rename.isPending.value">Save name</span>
            <span :aria-hidden="!rename.isPending.value">Saving…</span>
          </span>
        </button>
      </form>
      <p v-if="invalidName" id="display-name-hint" class="settings-status">
        Use 2 to 64 characters.
      </p>
      <p
        v-if="rename.error.value"
        id="display-name-error"
        class="settings-error"
        role="alert">
        {{
          settingsError(
            rename.error.value,
            "Could not save your display name. Try again.",
          )
        }}
      </p>
      <p v-else-if="nameMessage" class="settings-status" role="status">
        {{ nameMessage }}
      </p>
    </section>

    <section class="settings-panel" aria-labelledby="appearance">
      <h2 id="appearance">Appearance</h2>
      <div class="settings-line">
        <span>Theme</span>
        <div
          class="settings-segmented"
          role="group"
          aria-label="Theme"
          :aria-describedby="themeError ? 'theme-error' : undefined">
          <button
            v-for="choice in themes"
            :key="choice.value"
            type="button"
            class="button"
            :aria-pressed="selectedTheme === choice.value"
            :aria-disabled="savingTheme"
            @click="changeTheme(choice.value)">
            {{ choice.label }}
          </button>
        </div>
      </div>
      <p v-if="themeError" id="theme-error" class="settings-error" role="alert">
        {{ settingsError(themeError, "Could not save your theme. Try again.") }}
      </p>
    </section>

    <section class="settings-panel" aria-labelledby="spotify-connection">
      <h2 id="spotify-connection">Spotify connection</h2>
      <p v-if="user.spotifyReauthRequired" class="settings-note">
        Spotify sign-in is required to resume collecting listens.
      </p>
      <p v-else-if="spotifyExpiry" class="settings-note">
        Your Spotify connection has an estimated expiry date of
        {{ spotifyExpiry }}.
      </p>
      <p v-else class="settings-note">
        Reconnect Spotify to refresh your account connection.
      </p>
      <a
        class="button"
        href="/oauth/spotify"
        @click="rememberReturn(route.fullPath)">
        Reconnect Spotify
      </a>
      <TrackingSummary
        v-if="data"
        :tracking="data.tracking"
        :viewer="user"
        :reauth-required="user.spotifyReauthRequired" />
    </section>

    <section class="settings-panel" aria-labelledby="share-link">
      <h2 id="share-link">Share link</h2>
      <p class="settings-note">
        Anyone with the link can open your shared view. Replacing or revoking
        the link ends access through the old URL.
      </p>
      <div v-if="link" class="settings-form">
        <label class="settings-field">
          Public URL
          <input
            ref="copyField"
            :value="link"
            class="settings-control"
            :aria-describedby="copyError ? 'copy-link-error' : undefined"
            readonly />
        </label>
        <button type="button" class="button" @click="copyLink">
          Copy link
        </button>
      </div>
      <p v-else class="settings-note">No share link has been created.</p>
      <div class="settings-actions share-actions">
        <template v-if="link">
          <button
            class="button"
            type="button"
            :disabled="share.isPending.value"
            @click="prompt(ShareAction.ROTATE, $event)">
            Replace link
          </button>
          <button
            class="button settings-danger"
            type="button"
            :disabled="share.isPending.value"
            @click="prompt(ShareAction.REVOKE, $event)">
            Revoke link
          </button>
        </template>
        <button
          v-else
          ref="createLinkButton"
          class="button primary"
          type="button"
          :disabled="share.isPending.value"
          @click="updateLink(ShareAction.ROTATE)">
          <span class="stable-label">
            <span :aria-hidden="share.isPending.value">Create share link</span>
            <span :aria-hidden="!share.isPending.value">Creating…</span>
          </span>
        </button>
      </div>
      <p
        v-if="copyError"
        id="copy-link-error"
        class="settings-error"
        role="alert">
        {{ copyError }}
      </p>
      <p
        v-if="share.error.value && confirm === undefined"
        class="settings-error"
        role="alert">
        {{
          settingsError(
            share.error.value,
            "Could not update the share link. Try again.",
          )
        }}
      </p>
      <p v-if="shareStatus" class="settings-status" role="status">
        {{ shareStatus }}
      </p>
    </section>

    <LocalLoginPanel />
    <WelcomeScreensPanel />
  </div>

  <ConfirmAction
    v-if="confirm !== undefined"
    :title="
      confirm === ShareAction.REVOKE
        ? 'Revoke share link?'
        : 'Replace share link?'
    "
    :description="
      confirm === ShareAction.REVOKE
        ? 'People using the current link will lose access to your shared view.'
        : 'The current URL will stop working. Share the new URL to restore access.'
    "
    :label="confirm === ShareAction.REVOKE ? 'Revoke link' : 'Replace link'"
    :pending="share.isPending.value"
    :invoker="shareInvoker"
    :fallback-focus="() => createLinkButton"
    :error="
      share.error.value
        ? settingsError(
            share.error.value,
            'Could not update the share link. Try again.',
          )
        : ''
    "
    destructive
    @confirm="updateLink(confirm)"
    @close="
      share.reset();
      confirm = undefined;
    " />
</template>

<style scoped>
.share-actions {
  margin-top: 12px;
}
.account-skeleton-field {
  height: 36px;
  width: 100%;
  margin-top: 34px;
  border-radius: var(--radius);
}
</style>
