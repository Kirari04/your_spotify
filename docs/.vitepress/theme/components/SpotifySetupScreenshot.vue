<script setup lang="ts">
import { withBase } from 'vitepress'

defineProps<{ step: 'create' | 'credentials' }>()
</script>

<template>
  <figure v-if="step === 'create'" class="setup-screenshot">
    <svg
      viewBox="0 704 1440 790" width="1440" height="790" role="img"
      aria-label="Spotify’s Create app form, with 1 marking Redirect URI and 2 marking the Web API checkbox."
    >
      <image :href="withBase('/screenshots/setup/spotify-create-app.png')" width="1440" height="1494" />
      <rect class="outline" x="35" y="724" width="1370" height="131" rx="8" />
      <circle class="marker" cx="1355" cy="750" r="34" />
      <text class="number" x="1355" y="750" font-size="42">1</text>
      <rect class="outline" x="36" y="987" width="238" height="53" rx="8" />
      <circle class="marker" cx="280" cy="1014" r="34" />
      <text class="number" x="280" y="1014" font-size="42">2</text>
    </svg>
    <figcaption>
      Paste your redirect URI in <strong>1</strong> and select <strong>Web API</strong> at <strong>2</strong>.
      Use the address from your setup path above.
      <a href="https://developer.spotify.com/documentation/web-api/concepts/apps">Spotify’s example</a>
    </figcaption>
  </figure>
  <figure v-else class="setup-screenshot">
    <svg
      viewBox="16 14 597 303" width="597" height="303" role="img"
      aria-label="Spotify’s Basic Information settings, with 1 marking Client ID and 2 marking View client secret."
    >
      <image :href="withBase('/screenshots/setup/spotify-app-settings.png')" width="628" height="800" />
      <rect x="46" y="173" width="194" height="19" rx="3" fill="#d5c9e8" />
      <rect class="outline" x="32" y="141" width="254" height="63" rx="5" />
      <circle class="marker" cx="285" cy="154" r="17" />
      <text class="number" x="285" y="154" font-size="22">1</text>
      <rect class="outline" x="32" y="271" width="116" height="27" rx="5" />
      <circle class="marker" cx="148" cy="285" r="17" />
      <text class="number" x="148" y="285" font-size="22">2</text>
    </svg>
    <figcaption>
      Copy <strong>Client ID</strong> from <strong>1</strong>. Select <strong>View client secret</strong>
      at <strong>2</strong> to reveal the secret.
      <a href="https://developer.spotify.com/documentation/web-api/concepts/apps">Spotify’s example</a>
    </figcaption>
  </figure>
</template>

<style scoped>
.setup-screenshot {
  max-width: 36rem;
  margin: 1.25rem 0;
}

.setup-screenshot svg {
  display: block;
  width: 100%;
  height: auto;
  overflow: hidden;
  border: 1px solid var(--vp-c-divider);
  border-radius: 0.5rem;
  background: white;
}

.setup-screenshot figcaption {
  margin-top: 0.5rem;
  font-size: 0.875rem;
  line-height: 1.5;
}

.outline {
  fill: none;
  stroke: #0757a8;
  stroke-width: 2;
  vector-effect: non-scaling-stroke;
}

.marker {
  fill: #0757a8;
  stroke: white;
  stroke-width: 1.5;
  vector-effect: non-scaling-stroke;
}

.number {
  fill: white;
  font-weight: 700;
  text-anchor: middle;
  dominant-baseline: central;
}
</style>
