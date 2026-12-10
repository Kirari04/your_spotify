<script setup lang="ts">
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from "reka-ui";
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from "vue";
import { useRoute } from "vue-router";

import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { rememberReturn } from "../router";
import {
  formatSpotifyAuthorizationExpiry,
  spotifyAuthorizationExpiry,
  spotifyReconnectLeadMs,
} from "../spotifyAuthorization";

const props = defineProps<{ user: SessionUser }>();
const route = useRoute();
const now = ref(Date.now());
const dismissed = ref<string>();
let timer: number;
let previousFocus: HTMLElement | null = null;

onMounted(() => {
  timer = window.setInterval(() => {
    now.value = Date.now();
  }, 60_000);
});
onUnmounted(() => window.clearInterval(timer));

const expiry = computed(() => spotifyAuthorizationExpiry(props.user));
const warning = computed(() => {
  const { user } = props;
  const date = expiry.value;
  if (!user.spotifyOauthAvailable || user.spotifyReauthRequired || !date)
    return;
  const remaining = date.getTime() - now.value;
  if (remaining > spotifyReconnectLeadMs) return;
  if (remaining <= 0) return "Your Spotify connection may have expired.";
  return `Your Spotify connection may expire on ${formatSpotifyAuthorizationExpiry(date, user)}.`;
});
const reminderKey = computed(() => {
  const user = props.user;
  if (!user.spotifyOauthAvailable || !user.spotifyReauthRequired) return;
  const date = user.spotifyAuthorizedAt;
  const authorizedAt = date ? timestampDate(date).getTime() : "unknown";
  return `spotify-reconnect:${user.id}:${authorizedAt}:required`;
});
watch(
  reminderKey,
  (key) => {
    try {
      if (key && sessionStorage.getItem(key)) dismissed.value = key;
    } catch {
      // The in-memory dismissal still works when browser storage is disabled.
    }
  },
  { immediate: true },
);

const open = computed(() =>
  Boolean(reminderKey.value && reminderKey.value !== dismissed.value),
);

function dismiss() {
  const key = reminderKey.value;
  if (!key) return;
  dismissed.value = key;
  try {
    sessionStorage.setItem(key, "1");
  } catch {
    // Keep the dismissal for the current page lifecycle.
  }
}

function rememberFocus() {
  previousFocus =
    document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null;
}

async function restoreFocus(event: Event) {
  event.preventDefault();
  await nextTick();
  if (document.activeElement !== document.body) return;
  const destination =
    previousFocus?.isConnected && previousFocus !== document.body
      ? previousFocus
      : document.getElementById("main");
  destination?.focus();
}
</script>

<template>
  <p v-if="warning" class="status-strip" role="status">
    {{ warning }}
    <a href="/oauth/spotify" @click="rememberReturn(route.fullPath)"
      >Reconnect Spotify to keep collecting listens</a
    >.
  </p>
  <DialogRoot :open="open" @update:open="!$event && dismiss()">
    <DialogPortal>
      <DialogOverlay class="reconnect-overlay" />
      <DialogContent
        class="reconnect-dialog"
        @open-auto-focus="rememberFocus"
        @close-auto-focus="restoreFocus">
        <DialogTitle>Refresh your Spotify authorization</DialogTitle>
        <DialogDescription>
          Reconnect Spotify to resume collecting your plays.
        </DialogDescription>
        <div class="reconnect-actions">
          <DialogClose as-child>
            <button type="button" class="button">Remind me later</button>
          </DialogClose>
          <a
            class="button primary"
            href="/oauth/spotify"
            @click="rememberReturn(route.fullPath)">
            Refresh authorization
          </a>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.reconnect-overlay {
  position: fixed;
  inset: 0;
  z-index: 30;
  background: rgb(0 0 0 / 55%);
}

.reconnect-dialog {
  position: fixed;
  z-index: 31;
  top: 50%;
  left: 50%;
  width: min(28rem, calc(100% - 32px));
  max-height: calc(100dvh - 32px);
  overflow: auto;
  transform: translate(-50%, -50%);
  padding: 22px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  box-shadow: 0 14px 40px rgb(0 0 0 / 40%);
}

.reconnect-dialog h2 {
  margin: 0;
  font-size: 20px;
}
.reconnect-dialog p {
  line-height: 1.5;
}
.reconnect-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 20px;
}

@media (prefers-reduced-motion: no-preference) {
  .reconnect-overlay[data-state="open"] {
    animation: reconnect-overlay-in var(--motion-standard) ease-out both;
  }
  .reconnect-overlay[data-state="closed"] {
    animation: reconnect-overlay-out var(--motion-fast) ease-in both;
  }
  .reconnect-dialog[data-state="open"] {
    animation: reconnect-in var(--motion-standard) var(--ease-out) both;
  }
  .reconnect-dialog[data-state="closed"] {
    animation: reconnect-out var(--motion-fast) ease-in both;
  }
}

@keyframes reconnect-overlay-in {
  from {
    opacity: 0;
  }
}
@keyframes reconnect-overlay-out {
  to {
    opacity: 0;
  }
}
@keyframes reconnect-in {
  from {
    opacity: 0;
    transform: translate(-50%, calc(-50% + 6px));
  }
}
@keyframes reconnect-out {
  to {
    opacity: 0;
    transform: translate(-50%, calc(-50% + 4px));
  }
}
</style>
