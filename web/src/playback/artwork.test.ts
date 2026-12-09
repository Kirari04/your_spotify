import { describe, expect, it } from "vitest";
import { computed } from "vue";

import { artworkPlayLabel, canPlayArtwork } from "./artwork";

const spotifyId = "a".repeat(22);

describe("artworkPlayLabel", () => {
  it("names the song and every artist", () => {
    expect(artworkPlayLabel("Song", ["First", "Second"])).toBe(
      "Play Song by First, Second",
    );
    expect(artworkPlayLabel("Song", "First, Second")).toBe(
      "Play Song by First, Second",
    );
  });

  it("leaves out missing artists and names unknown songs", () => {
    expect(artworkPlayLabel("Song", ["", " "])).toBe("Play Song");
    expect(artworkPlayLabel("Song")).toBe("Play Song");
    expect(artworkPlayLabel(" ", "Artist")).toBe(
      "Play Unknown track by Artist",
    );
  });
});

describe("canPlayArtwork", () => {
  const enabled = { enabled: computed(() => true) };
  const disabled = { enabled: computed(() => false) };

  it("offers playback for Spotify tracks when playback is enabled", () => {
    expect(canPlayArtwork(enabled, spotifyId)).toBe(true);
  });

  it("offers nothing without playback, as on shared statistics", () => {
    expect(canPlayArtwork(undefined, spotifyId)).toBe(false);
    expect(canPlayArtwork(disabled, spotifyId)).toBe(false);
  });

  it("offers nothing for tracks Spotify cannot play", () => {
    expect(canPlayArtwork(enabled, "")).toBe(false);
    expect(canPlayArtwork(enabled, undefined)).toBe(false);
    expect(canPlayArtwork(enabled, "local:track")).toBe(false);
  });
});
