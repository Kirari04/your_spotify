<script setup>
import ScreenshotGallery from './.vitepress/theme/components/ScreenshotGallery.vue'

const navigation = [
  {
    file: 'ui-navigation-preview.png',
    caption: 'Desktop charts, loading feedback, and the mobile More menu',
    alt: 'Listening Clock in the desktop sidebar, a loading bar above sticky date controls, and the grouped mobile More menu',
  },
]

const desktop = [
  {
    file: 'overview-dark.png',
    caption: 'Overview · dark theme',
    alt: 'Listening totals, trends, top songs and top artists',
  },
  {
    file: 'habits-light.png',
    caption: 'Habits · light theme',
    alt: 'Streaks, a listening calendar and a heatmap of plays by weekday and hour',
  },
  {
    file: 'taste-dark.png',
    caption: 'Taste · dark theme',
    alt: 'Musical age, genres and the most played release years',
  },
  {
    file: 'discoveries-dark.png',
    caption: 'Discoveries · dark theme',
    alt: 'New artists and songs heard this year',
  },
  {
    file: 'story-light.png',
    caption: 'Your story · light theme',
    alt: 'Forgotten favorite songs and artists',
  },
  {
    file: 'recap-dark.png',
    caption: 'Recap · dark theme',
    alt: 'Yearly listening totals alongside the top songs, artists and albums',
  },
  {
    file: 'song-light.png',
    caption: 'Song page · light theme',
    alt: 'Plays per month and when the song got you hooked',
  },
  {
    file: 'artist-dark.png',
    caption: 'Artist page · dark theme',
    alt: 'Artist genres, plays per month and the most played songs and albums',
  },
  {
    file: 'charts-light.png',
    caption: 'Song charts · light theme',
    alt: 'Song rankings with play counts, listening time and album details',
  },
]

const mobile = [
  {
    file: 'recap-mobile.png',
    caption: 'Recap · dark theme',
    alt: 'Recap on a phone showing the top artist of the year',
  },
  {
    file: 'artist-mobile.png',
    caption: 'Artist page · light theme',
    alt: 'Artist page on a phone showing play statistics and plays per month',
  },
]
</script>

# Screenshots

The screenshots show demo listening histories. Select an image to open the gallery.

<ScreenshotGallery :screenshots="navigation" :width="1520" :height="929" lead />

## Listening stats

<ScreenshotGallery :screenshots="desktop" :width="1440" :height="1100" lead />

## On phones

The dashboard switches to a single column with navigation along the bottom.

<ScreenshotGallery :screenshots="mobile" :width="390" :height="844" />
