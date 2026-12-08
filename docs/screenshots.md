<script setup>
import ScreenshotGallery from './.vitepress/theme/components/ScreenshotGallery.vue'

const desktop = [
  {
    file: 'overview-dark.png',
    caption: 'Overview · dark theme',
    alt: 'Overview with the top artist of the year, play and listening time totals, listening over time, and the top songs',
  },
  {
    file: 'habits-light.png',
    caption: 'Habits · light theme',
    alt: 'Habits with listening streaks, a calendar of active days and a heatmap of plays by weekday and hour',
  },
  {
    file: 'taste-dark.png',
    caption: 'Taste · dark theme',
    alt: 'Taste with musical age, the share of plays per genre and the most played release years',
  },
  {
    file: 'discoveries-dark.png',
    caption: 'Discoveries · dark theme',
    alt: 'Discoveries with the artists and songs heard for the first time this year',
  },
  {
    file: 'story-light.png',
    caption: 'Your story · light theme',
    alt: 'Your story with a timeline of listening eras by artist and genre, and forgotten favorites',
  },
  {
    file: 'recap-dark.png',
    caption: 'Recap · dark theme',
    alt: 'Yearly recap with listening totals, the top songs, artists and albums, and hours per month',
  },
  {
    file: 'song-light.png',
    caption: 'Song page · light theme',
    alt: 'Song page with play totals, monthly listening and its position in the song rankings',
  },
  {
    file: 'artist-dark.png',
    caption: 'Artist page · dark theme',
    alt: 'Artist page with genres, play totals, monthly listening and the most played songs',
  },
  {
    file: 'charts-light.png',
    caption: 'Song charts · light theme',
    alt: 'Song rankings with play counts and listening time',
  },
]

const mobile = [
  {
    file: 'recap-mobile.png',
    caption: 'Recap · dark theme',
    alt: 'Yearly recap on a phone with the top artist and listening totals',
  },
  {
    file: 'artist-mobile.png',
    caption: 'Artist page · light theme',
    alt: 'Artist page on a phone with play totals and monthly listening',
  },
  {
    file: 'more-mobile.png',
    caption: 'More menu · dark theme',
    alt: 'The More menu on a phone with links to listening pages, insights, settings and theme choices',
  },
]
</script>

# Screenshots

The screenshots show a demo listening history with fictional artists. Select an image to open the gallery.

## Listening stats

<ScreenshotGallery :screenshots="desktop" :width="1440" :height="1100" lead />

## On phones

The dashboard switches to a single column with navigation along the bottom. The More menu holds the remaining pages, settings, and the theme choice.

<ScreenshotGallery :screenshots="mobile" :width="390" :height="844" :columns="3" :narrow-columns="2" />
