type Identity = {
  id: string;
  displayName: string;
  imageUrl?: string;
  spotifyReauthRequired?: boolean;
};

/** The name shown for the signed-in account. */
export function accountName(user: Identity) {
  return user.displayName.trim() || user.id;
}

/**
 * The first letter of a name for the avatar fallback. Emoji and letters
 * outside the Basic Multilingual Plane stay whole.
 */
export function accountInitial(name: string) {
  const first = Array.from(name.trim())[0] ?? "";
  return first.toLocaleUpperCase();
}

/** The line under the name in the account menu and the phone sheet. */
export function accountStatus(user: Identity) {
  return user.spotifyReauthRequired
    ? "Spotify sign-in needed"
    : "Signed in with Spotify";
}

/**
 * The picture to request: https URLs only, so a bad or mixed-content value
 * falls back to the initial without the browser trying it.
 */
export function avatarSource(url: string | undefined) {
  if (!url) return undefined;
  try {
    return new URL(url).protocol === "https:" ? url : undefined;
  } catch {
    return undefined;
  }
}

export type ThemeChoice = "system" | "light" | "dark";

/**
 * The theme option that a left or right arrow moves focus to in the
 * horizontal theme control. Focus stops at either end.
 */
export function stepTheme(
  order: readonly ThemeChoice[],
  current: ThemeChoice,
  key: string,
): ThemeChoice | undefined {
  const index = order.indexOf(current);
  if (index < 0) return undefined;
  const step = key === "ArrowRight" ? 1 : key === "ArrowLeft" ? -1 : 0;
  if (!step) return undefined;
  return order[index + step];
}
