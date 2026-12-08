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

defineProps<{
  title: string;
  description: string;
  label: string;
  pending: boolean;
  error: string;
  destructive?: boolean;
}>();
defineEmits<{ confirm: []; close: [] }>();
</script>

<template>
  <DialogRoot :open="true" @update:open="!$event && !pending && $emit('close')">
    <DialogPortal>
      <DialogOverlay class="confirm-backdrop" />
      <DialogContent
        class="confirm-panel"
        @escape-key-down="pending && $event.preventDefault()"
        @interact-outside="$event.preventDefault()">
        <DialogTitle>{{ title }}</DialogTitle>
        <DialogDescription>{{ description }}</DialogDescription>
        <p v-if="error" class="settings-error" role="alert">{{ error }}</p>
        <div class="settings-actions">
          <DialogClose as-child>
            <button type="button" class="button" :disabled="pending">
              Cancel
            </button>
          </DialogClose>
          <button
            type="button"
            class="button"
            :class="destructive ? 'settings-danger' : 'primary'"
            :disabled="pending"
            @click="$emit('confirm')">
            {{ pending ? "Saving…" : label }}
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
