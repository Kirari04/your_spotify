// Page heroes share one cover tint on the document. A hero that is still
// waiting for its cover keeps the tint it inherited, so moving between
// pages or periods fades from one cover colour to the next instead of
// passing through grey. When no hero is left on screen the tint returns to
// the neutral default.

import { onBeforeUnmount, shallowRef, watch, watchEffect } from "vue";

import { tintFor, type Rgb } from "./coverColor";
import { colorMode } from "./theme";

const names = ["--tint", "--tint-deep", "--tint-mid", "--tint-bar"] as const;
// undefined: no hero has set a tint, so the stylesheet default applies.
const current = shallowRef<Rgb | null | undefined>();
let owners = 0;
let release: number | undefined;

watchEffect(() => {
  const style = document.documentElement.style;
  const rgb = current.value;
  if (rgb === undefined) {
    names.forEach((name) => style.removeProperty(name));
    return;
  }
  const { tint, deep, mid, bar } = tintFor(rgb, colorMode.value);
  [tint, deep, mid, bar].forEach((value, index) =>
    style.setProperty(names[index]!, value),
  );
});

// `target` returns the colour to show, null for the neutral tint, or
// undefined while the hero cannot tell yet and should hold the last one.
export function useHeroTint(target: () => Rgb | null | undefined) {
  owners++;
  window.clearTimeout(release);
  watch(
    target,
    (rgb) => {
      if (rgb !== undefined) current.value = rgb;
    },
    { immediate: true },
  );
  onBeforeUnmount(() => {
    owners--;
    window.clearTimeout(release);
    // Let the next page mount its hero before letting go of the colour.
    release = window.setTimeout(() => {
      if (owners === 0) current.value = undefined;
    });
  });
}
