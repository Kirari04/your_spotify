import type { PlaybackActions } from "./actions";

export function isSpotifyTrack(id: string) {
  return /^[a-zA-Z0-9]{22}$/.test(id);
}

// artworkPlayLabel names the song and its artists for the play control.
export function artworkPlayLabel(name: string, artists?: string | string[]) {
  const by = (Array.isArray(artists) ? artists : [artists ?? ""])
    .map((artist) => artist.trim())
    .filter(Boolean)
    .join(", ");
  const song = name.trim() || "Unknown track";
  return by ? `Play ${song} by ${by}` : `Play ${song}`;
}

// canPlayArtwork offers playback only to the signed-in owner, never on a
// shared statistics page, and only for tracks Spotify can play.
export function canPlayArtwork(
  playback: Pick<PlaybackActions, "enabled"> | undefined,
  trackId: string | undefined,
) {
  return Boolean(playback?.enabled.value && trackId && isSpotifyTrack(trackId));
}
