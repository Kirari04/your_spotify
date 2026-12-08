import { computed, ref, watch } from "vue";

import type { ColorMode } from "./coverColor";

type Theme = "system" | ColorMode;

const system = window.matchMedia("(prefers-color-scheme: dark)");
const themeChoice = ref<Theme>("system");
const systemDark = ref(system.matches);

const saved = localStorage.getItem("yourspotify-theme");
if (saved === "dark" || saved === "light") themeChoice.value = saved;

system.addEventListener("change", (event) => {
  systemDark.value = event.matches;
});

export const colorMode = computed<ColorMode>(() =>
  themeChoice.value === "system"
    ? systemDark.value
      ? "dark"
      : "light"
    : themeChoice.value,
);

watch(
  colorMode,
  (mode) => {
    document.body.classList.toggle("dark-vars", mode === "dark");
    document.body.classList.toggle("light-vars", mode === "light");
    // The page background before the app loads; see index.html.
    document.documentElement.dataset.theme = mode;
  },
  { immediate: true },
);

export const theme = computed({
  get: () => themeChoice.value,
  set: (choice: Theme) => {
    themeChoice.value = choice;
    localStorage.setItem("yourspotify-theme", choice);
  },
});
