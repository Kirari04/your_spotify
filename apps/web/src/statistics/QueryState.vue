<script setup lang="ts">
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
  <p v-if="pending" class="stats-message" role="status">
    Loading {{ subject }}…
  </p>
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
