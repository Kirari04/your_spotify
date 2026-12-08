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
import { nextTick } from "vue";

const props = defineProps<{
  title: string;
  description: string;
  label: string;
  pending: boolean;
  error: string;
  destructive?: boolean;
  invoker?: HTMLElement | null;
  fallbackFocus?: () => HTMLElement | null;
}>();
defineEmits<{ confirm: []; close: [] }>();
const initialFocus =
  document.activeElement instanceof HTMLElement ? document.activeElement : null;

async function restoreFocus(event: Event) {
  event.preventDefault();
  const invoker = props.invoker ?? initialFocus;
  await nextTick();
  if (document.activeElement !== document.body) return;
  const destination = invoker?.isConnected ? invoker : props.fallbackFocus?.();
  destination?.focus();
}
</script>

<template>
  <DialogRoot :open="true" @update:open="!$event && !pending && $emit('close')">
    <DialogPortal>
      <DialogOverlay class="confirm-backdrop" />
      <DialogContent
        class="confirm-panel"
        @close-auto-focus="restoreFocus"
        @escape-key-down="pending && $event.preventDefault()"
        @interact-outside="$event.preventDefault()">
        <DialogTitle>{{ title }}</DialogTitle>
        <DialogDescription>{{ description }}</DialogDescription>
        <p v-if="error" class="settings-error" role="alert">{{ error }}</p>
        <div class="settings-actions">
          <DialogClose as-child>
            <button type="button" class="button" :aria-disabled="pending">
              Cancel
            </button>
          </DialogClose>
          <button
            type="button"
            class="button"
            :class="destructive ? 'settings-danger' : 'primary'"
            :aria-disabled="pending"
            @click="!pending && $emit('confirm')">
            <span class="stable-label">
              <span :aria-hidden="pending">{{ label }}</span>
              <span :aria-hidden="!pending">Saving…</span>
            </span>
          </button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.confirm-backdrop {
  position: fixed;
  inset: 0;
  z-index: 30;
  background: rgb(0 0 0 / 55%);
}
.confirm-panel {
  position: fixed;
  z-index: 31;
  top: 50%;
  left: 50%;
  width: min(28rem, calc(100% - 32px));
  max-height: calc(100% - 32px);
  overflow: auto;
  transform: translate(-50%, -50%);
  padding: 22px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  box-shadow: 0 14px 40px rgb(0 0 0 / 40%);
}
@media (prefers-reduced-motion: no-preference) {
  .confirm-backdrop {
    animation: confirm-fade var(--motion-standard) ease-out;
  }
  .confirm-panel {
    animation: confirm-rise var(--motion-standard) var(--ease-out);
  }
}
@keyframes confirm-fade {
  from {
    opacity: 0;
  }
}
@keyframes confirm-rise {
  from {
    opacity: 0;
    transform: translate(-50%, calc(-50% + 6px));
  }
}
.confirm-panel h2 {
  font-size: 20px;
  overflow-wrap: anywhere;
}
.confirm-panel p {
  line-height: 1.5;
}
.confirm-panel .settings-actions {
  justify-content: flex-end;
  margin-top: 20px;
}
</style>
