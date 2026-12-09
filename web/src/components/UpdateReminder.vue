<script setup lang="ts">
import { mdiClose, mdiUpdate } from "@mdi/js";
import { computed, ref, watch } from "vue";

import { useUpdateStatus } from "../admin/maintenance";
import { reminderKey, reminderSnoozed, updateGuideUrl } from "../admin/update";
import { appVersion } from "../version";
import Icon from "./Icon.vue";

// Only mounted for administrators. The query also stays off for anyone else.
const props = defineProps<{ userId: string }>();
const { state } = useUpdateStatus();

const available = computed(() =>
  state.value?.kind === "available" ? state.value : undefined,
);
const key = computed(() =>
  available.value ? reminderKey(props.userId, available.value.version) : "",
);
const snoozed = ref<string>();
watch(
  key,
  (current) => {
    try {
      if (current && reminderSnoozed(localStorage.getItem(current), Date.now()))
        snoozed.value = current;
    } catch {
      // Without browser storage the popup shows on each visit.
    }
  },
  { immediate: true },
);
const open = computed(() => Boolean(key.value && key.value !== snoozed.value));

function remindLater() {
  snoozed.value = key.value;
  try {
    localStorage.setItem(key.value, String(Date.now()));
  } catch {
    // Keep the dismissal for the current page lifecycle.
  }
}
</script>

<template>
  <Transition name="update-reminder">
    <aside
      v-if="open && available"
      class="update-reminder"
      aria-labelledby="update-reminder-title"
      @keydown.esc="remindLater">
      <Icon :path="mdiUpdate" :size="20" />
      <div class="update-reminder-body" role="status">
        <h2 id="update-reminder-title">Update available</h2>
        <p>
          Version {{ available.version }} is out. This instance runs
          {{ appVersion }}.
        </p>
      </div>
      <button
        type="button"
        class="icon-button update-reminder-close"
        aria-label="Remind me tomorrow"
        title="Remind me tomorrow"
        @click="remindLater">
        <Icon :path="mdiClose" :size="18" />
      </button>
      <div class="update-reminder-actions">
        <a
          class="button primary"
          :href="updateGuideUrl"
          target="_blank"
          rel="noopener noreferrer"
          >How to update</a
        >
        <a
          class="button"
          :href="available.url"
          target="_blank"
          rel="noopener noreferrer"
          >Release notes</a
        >
      </div>
    </aside>
  </Transition>
</template>

<style scoped>
.update-reminder {
  position: fixed;
  right: 16px;
  bottom: 16px;
  z-index: 15;
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  gap: 4px 10px;
  width: min(22rem, calc(100vw - 32px));
  padding: 12px 8px 12px 14px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  box-shadow: var(--overlay-shadow);
}
/* Sit above the player and its reconnect message */
:root:has(.now-playing) .update-reminder,
:root:has(.player-reconnect) .update-reminder {
  bottom: 108px;
}
.update-reminder > svg {
  margin-top: 1px;
  color: var(--logo-accent);
}
.update-reminder h2 {
  margin: 0;
  font-size: 15px;
}
.update-reminder p {
  margin: 2px 0 0;
  color: var(--muted);
  font-size: 14px;
  line-height: 1.4;
}
.update-reminder-close {
  align-self: start;
  min-width: 32px;
  min-height: 32px;
  margin-top: -6px;
  color: var(--muted);
}
.update-reminder-actions {
  grid-column: 2 / -1;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
  padding-right: 6px;
}
@media (max-width: 900px) {
  .update-reminder {
    right: 8px;
    bottom: calc(68px + env(safe-area-inset-bottom));
    width: min(22rem, calc(100vw - 16px));
  }
  :root:has(.now-playing) .update-reminder,
  :root:has(.player-reconnect) .update-reminder {
    bottom: calc(140px + env(safe-area-inset-bottom));
  }
  .update-reminder-actions .button {
    min-height: 44px;
  }
  .update-reminder-close {
    min-width: 44px;
    min-height: 44px;
  }
}
@media (prefers-reduced-motion: no-preference) {
  .update-reminder-enter-active {
    transition:
      opacity var(--motion-standard) ease-out,
      translate var(--motion-standard) var(--ease-out);
  }
  .update-reminder-leave-active {
    transition: opacity var(--motion-fast) ease-in;
  }
  .update-reminder-enter-from {
    translate: 0 8px;
  }
}
.update-reminder-enter-from,
.update-reminder-leave-to {
  opacity: 0;
}
</style>
