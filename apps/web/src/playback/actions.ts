import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { computed, onScopeDispose, ref, shallowRef, watch } from "vue";
import { useRoute } from "vue-router";

import { queryClient, sessionKey, transport } from "../api";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  PlaybackService,
  PlaylistAppendProgressSchema,
  PlaylistCreateOutcomeSchema,
} from "../gen/yourspotify/v1/playback_pb";

export const playbackClient = createClient(PlaybackService, transport);
export const maxPlaybackTracks = 100;
export const appendRequestSize = 500;

export type TrackAction = "play" | "playlist";

export function isSpotifyTrack(id: string) {
  return /^[a-zA-Z0-9]{22}$/.test(id);
}

export function trackCount(count: number) {
  return `${count.toLocaleString()} ${count === 1 ? "track" : "tracks"}`;
}

export type ActionError = { message: string; reconnect?: boolean };

export function actionError(error: unknown, fallback: string): ActionError {
  const rpc = ConnectError.from(error);
  if (rpc.code === Code.Unauthenticated) {
    // Spotify authorization can expire while the dashboard session stays valid.
    void queryClient.invalidateQueries({ queryKey: sessionKey });
    return { message: "Reconnect Spotify to continue.", reconnect: true };
  }
  if (
    [
      Code.PermissionDenied,
      Code.FailedPrecondition,
      Code.ResourceExhausted,
      Code.InvalidArgument,
      Code.NotFound,
    ].includes(rpc.code) &&
    rpc.rawMessage
  ) {
    return {
      message: rpc.rawMessage.replace(
        /^Spotify confirmed \d+ track additions\. /,
        "",
      ),
      reconnect: rpc.code === Code.PermissionDenied,
    };
  }
  return { message: fallback };
}

export function writeOutcomeUncertain(error: unknown) {
  return ![
    Code.Unauthenticated,
    Code.PermissionDenied,
    Code.ResourceExhausted,
    Code.InvalidArgument,
    Code.NotFound,
    Code.FailedPrecondition,
  ].includes(ConnectError.from(error).code);
}

export function createOutcomeUncertain(error: unknown) {
  const [detail] = ConnectError.from(error).findDetails(
    PlaylistCreateOutcomeSchema,
  );
  return detail?.outcomeUncertain ?? writeOutcomeUncertain(error);
}

export function appendProgress(error: unknown, submitted: number) {
  const [detail] = ConnectError.from(error).findDetails(
    PlaylistAppendProgressSchema,
  );
  if (!detail || detail.addedCount > submitted) {
    return {
      confirmed: 0,
      uncertain: !!detail || writeOutcomeUncertain(error),
    };
  }
  return { confirmed: detail.addedCount, uncertain: detail.outcomeUncertain };
}

export type PlaylistSelection = {
  ids: string[];
  ranked: boolean;
  opener?: HTMLElement;
  isCurrent: () => boolean;
};

export function usePlaybackActions(user: () => SessionUser | null | undefined) {
  const route = useRoute();
  const owner = computed(() =>
    /^\/share(?:\/|$)/i.test(route.path) ? undefined : user()?.id,
  );
  const enabled = computed(() => Boolean(owner.value));
  const playlist = shallowRef<PlaylistSelection>();
  const playing = ref(false);
  const notice = shallowRef<ActionError & { failed?: boolean }>();

  function closePlaylist() {
    playlist.value = undefined;
  }

  let revision = 0;
  watch(
    [owner, () => route.path],
    () => {
      revision++;
      notice.value = undefined;
      playing.value = false;
      closePlaylist();
    },
    { flush: "sync" },
  );
  onScopeDispose(() => revision++);

  async function run(
    action: TrackAction,
    trackIds: string[],
    opener?: HTMLElement,
    ranked = false,
  ) {
    const id = owner.value;
    const generation = revision;
    const isCurrent = () =>
      id !== undefined &&
      generation === revision &&
      id === queryClient.getQueryData<SessionUser | null>(sessionKey)?.id;
    if (!isCurrent() || playlist.value || playing.value) return;

    const ids = [...new Set(trackIds.filter(isSpotifyTrack))];
    if (!ids.length) return;
    notice.value = undefined;
    if (user()?.spotifyReauthRequired) {
      notice.value = {
        failed: true,
        message: "Reconnect Spotify to continue.",
        reconnect: true,
      };
      return;
    }

    if (action === "playlist") {
      playlist.value = { ids, ranked, opener, isCurrent };
      return;
    }
    if (ids.length > maxPlaybackTracks) {
      notice.value = {
        failed: true,
        message: `Select ${trackCount(maxPlaybackTracks)} or fewer to play.`,
      };
      return;
    }

    playing.value = true;
    try {
      await playbackClient.playTracks({ trackIds: ids });
      if (isCurrent())
        notice.value = { message: "Playback started in Spotify." };
    } catch (error) {
      if (isCurrent()) {
        notice.value = {
          ...actionError(
            error,
            "Spotify could not confirm playback. Check your device.",
          ),
          failed: true,
        };
      }
    } finally {
      if (isCurrent()) playing.value = false;
    }
  }

  return { enabled, playlist, playing, notice, run, closePlaylist };
}

export type PlaybackActions = ReturnType<typeof usePlaybackActions>;
