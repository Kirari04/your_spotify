<script setup lang="ts">
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from "reka-ui";
import { computed, nextTick, onMounted, ref } from "vue";

import type { ListedUser } from "../gen/yourspotify/v1/account_pb";
import { settingsError, useCreateResetLink } from "../settings/account";

const props = defineProps<{
  account: ListedUser;
  invoker?: HTMLElement | null;
  fallbackFocus?: () => HTMLElement | null;
}>();
defineEmits<{ close: [] }>();

const create = useCreateResetLink();
const link = computed(() => create.result.value);
const copyField = ref<HTMLInputElement | null>(null);
const copyStatus = ref("");
const copyError = ref("");
const name = computed(() => props.account.displayName || props.account.id);
const expires = computed(() => {
  const date = link.value?.expiresAt;
  if (!date) return "";
  return new Intl.DateTimeFormat(undefined, { timeStyle: "short" }).format(
    date,
  );
});

async function generate() {
  copyStatus.value = copyError.value = "";
  try {
    await create.mutateAsync(props.account.id);
    await nextTick();
    copyField.value?.focus();
    copyField.value?.select();
  } catch {
    // The dialog shows the mutation error.
  }
}
onMounted(generate);

async function copy() {
  copyStatus.value = copyError.value = "";
  try {
    await navigator.clipboard.writeText(link.value?.url ?? "");
    copyStatus.value = "Link copied.";
  } catch {
    copyField.value?.focus();
    copyField.value?.select();
    copyError.value =
      "Could not copy the link. Copy it from the selected field.";
  }
}

async function restoreFocus(event: Event) {
  event.preventDefault();
  await nextTick();
  if (document.activeElement !== document.body) return;
  const destination = props.invoker?.isConnected
    ? props.invoker
    : props.fallbackFocus?.();
  destination?.focus();
}
</script>

<template>
  <DialogRoot
    :open="true"
    @update:open="!$event && !create.isPending.value && $emit('close')">
    <DialogPortal>
      <DialogOverlay class="reset-backdrop" />
      <DialogContent
        class="reset-panel"
        @close-auto-focus="restoreFocus"
        @interact-outside="$event.preventDefault()">
        <DialogTitle>Password reset link for {{ name }}</DialogTitle>
        <DialogDescription>
          Send this link to {{ name }} yourself. It works once and expires after
          an hour. Using it sets a new password and signs the account out
          everywhere. Creating a link replaces earlier ones.
        </DialogDescription>
        <p v-if="create.isPending.value" role="status">Creating a link…</p>
        <template v-else-if="link">
          <label class="settings-field">
            Reset link
            <input
              ref="copyField"
              class="settings-control"
              :value="link.url"
              readonly
              :aria-describedby="copyError ? 'reset-copy-error' : undefined" />
          </label>
          <p v-if="expires" class="settings-status">
            Valid until {{ expires }}.
          </p>
        </template>
        <p v-if="create.error.value" class="settings-error" role="alert">
          {{
            settingsError(
              create.error.value,
              "Could not create a reset link. Try again.",
            )
          }}
        </p>
        <p
          v-if="copyError"
          id="reset-copy-error"
          class="settings-error"
          role="alert">
          {{ copyError }}
        </p>
        <p v-else-if="copyStatus" class="settings-status" role="status">
          {{ copyStatus }}
        </p>
        <div class="settings-actions">
          <button
            v-if="create.error.value"
            type="button"
            class="button"
            @click="generate">
            Try again
          </button>
          <button
            v-if="link"
            type="button"
            class="button primary"
            @click="copy">
            Copy link
          </button>
          <DialogClose as-child>
            <button
              type="button"
              class="button"
              :aria-disabled="create.isPending.value">
              Done
            </button>
          </DialogClose>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.reset-backdrop {
  position: fixed;
  inset: 0;
  z-index: 30;
  background: rgb(0 0 0 / 55%);
}
.reset-panel {
  position: fixed;
  z-index: 31;
  top: 50%;
  left: 50%;
  display: grid;
  gap: 12px;
  width: min(32rem, calc(100% - 32px));
  max-height: calc(100% - 32px);
  overflow: auto;
  transform: translate(-50%, -50%);
  padding: 22px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  box-shadow: 0 14px 40px rgb(0 0 0 / 40%);
}
.reset-panel h2 {
  font-size: 20px;
  overflow-wrap: anywhere;
}
.reset-panel p {
  margin: 0;
  line-height: 1.5;
}
.reset-panel .settings-actions {
  justify-content: flex-end;
  margin-top: 8px;
}
</style>
