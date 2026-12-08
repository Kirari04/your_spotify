<script setup lang="ts">
import BrandMark from "./BrandMark.vue";
import LoadingSpinner from "./LoadingSpinner.vue";

defineProps<{ message: string; failed?: boolean }>();
defineEmits<{ retry: [] }>();
</script>

<template>
  <main class="centered auth-screen">
    <h1 class="wordmark"><BrandMark />Your Spotify</h1>
    <div class="startup-feedback">
      <template v-if="failed">
        <p role="alert">{{ message }}</p>
        <button type="button" class="button" @click="$emit('retry')">
          Try again
        </button>
      </template>
      <p v-else class="loading-message" role="status">
        <LoadingSpinner /> {{ message }}
      </p>
    </div>
  </main>
</template>

<style scoped>
.startup-feedback {
  display: grid;
  justify-items: center;
  gap: 12px;
  color: var(--muted);
}
.startup-feedback p {
  margin: 0;
}
/* A quick start never flashes the spinner. */
.loading-message {
  animation: startup-reveal var(--motion-standard) 200ms ease-out both;
}
@keyframes startup-reveal {
  from {
    opacity: 0;
  }
}
</style>
