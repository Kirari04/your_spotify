<script setup lang="ts">
import LoadingSpinner from "../components/LoadingSpinner.vue";

defineProps<{
  pending?: boolean;
  failed?: boolean;
  empty?: boolean;
  subject: string;
  errorText?: string;
  emptyText?: string;
}>();
defineEmits<{ retry: [] }>();
</script>

<template>
  <div v-if="pending" role="status">
    <template v-if="$slots.loading">
      <span class="sr-only">Loading {{ subject }}…</span>
      <slot name="loading" />
    </template>
    <p v-else class="stats-message loading-message">
      <LoadingSpinner /> Loading {{ subject }}…
    </p>
  </div>
  <div v-else-if="failed" class="stats-error" role="alert">
    <p>{{ errorText ?? `Could not load ${subject}.` }}</p>
    <button class="button" type="button" @click="$emit('retry')">
      Try again
    </button>
  </div>
  <p v-else-if="empty" class="stats-message">
    {{ emptyText ?? "Nothing played in this period." }}
  </p>
  <slot v-else />
</template>
