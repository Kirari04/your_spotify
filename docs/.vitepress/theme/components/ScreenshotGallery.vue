<script setup lang="ts">
import PhotoSwipeLightbox from 'photoswipe/lightbox'
import 'photoswipe/style.css'
import { withBase } from 'vitepress'
import { onMounted, onUnmounted, useTemplateRef } from 'vue'

const { columns = 2, narrowColumns = 1 } = defineProps<{
  screenshots: { file: string; caption: string; alt: string }[]
  width: number
  height: number
  lead?: boolean
  columns?: number
  narrowColumns?: number
}>()

const gallery = useTemplateRef<HTMLDivElement>('gallery')
let lightbox: PhotoSwipeLightbox | undefined

onMounted(() => {
  if (!gallery.value) return
  lightbox = new PhotoSwipeLightbox({
    gallery: gallery.value,
    children: 'a',
    pswpModule: () => import('photoswipe'),
  })
  lightbox.init()
})

onUnmounted(() => lightbox?.destroy())
</script>

<template>
  <div
    ref="gallery"
    class="screenshot-gallery"
    :style="{ '--columns': columns, '--narrow-columns': narrowColumns }"
  >
    <figure
      v-for="({ file, caption, alt }, index) in screenshots"
      :key="file"
      :class="{ 'screenshot-lead': lead && index === 0 }"
    >
      <a
        :href="withBase('/screenshots/' + file)"
        :data-pswp-width="width"
        :data-pswp-height="height"
      >
        <img
          :src="withBase('/screenshots/' + file)"
          :alt="alt"
          :width="width"
          :height="height"
          :loading="lead && index === 0 ? 'eager' : 'lazy'"
          decoding="async"
        >
      </a>
      <figcaption>{{ caption }}</figcaption>
    </figure>
  </div>
</template>

<style scoped>
.screenshot-gallery {
  display: grid;
  grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
  gap: 1.5rem;
  margin-block: 1.5rem;
}

.screenshot-lead {
  grid-column: 1 / -1;
}

figure {
  margin: 0;
}

a {
  display: block;
  border-radius: 8px;
  cursor: zoom-in;
}

img {
  border: 1px solid var(--vp-c-divider);
  border-radius: inherit;
}

figcaption {
  margin-top: 0.5rem;
  color: var(--vp-c-text-2);
  font-size: 0.875rem;
}

@media (max-width: 480px) {
  .screenshot-gallery {
    grid-template-columns: repeat(var(--narrow-columns), minmax(0, 1fr));
  }
}
</style>
