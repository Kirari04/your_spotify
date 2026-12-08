<template>
  <span class="loading-spinner" aria-hidden="true"></span>
</template>

<style scoped>
.loading-spinner {
  display: inline-block;
  flex: none;
  inline-size: 1em;
  block-size: 1em;
  border: 2px solid color-mix(in srgb, currentColor 24%, transparent);
  border-top-color: currentColor;
  border-radius: 50%;
}

@media (prefers-reduced-motion: no-preference) {
  .loading-spinner {
    animation: spin 750ms linear infinite;
  }
}

@keyframes spin {
  to {
    transform: rotate(1turn);
  }
}
</style>
