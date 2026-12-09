import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { computed, onScopeDispose, ref, shallowRef, watch } from "vue";
import { useRoute } from "vue-router";

import { queryClient, sessionKey, transport } from "../api";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  PlaybackService,
  PlaylistAppendProgressSchema,
  PlaylistCreateOutcomeSchema,
  QueueProgressSchema,
} from "../gen/yourspotify/v1/playback_pb";
import { isSpotifyTrack } from "./artwork";

export { isSpotifyTrack };

export const playbackClient = createClient(PlaybackService, transport);
export const maxPlaybackTracks = 100;
export const maxQueueTracks = 20;
export const appendRequestSize = 500;
export const playerKey = ["player"] as const;
// Spotify applies commands eventually, so a read right away can be stale.
export const settleDelay = 900;

// Players that ask the tab that reads for every tab to read again.
const refreshListeners = new Set<() => void>();

export function onRefreshPlayer(listener: () => void) {
  refreshListeners.add(listener);
  return () => void refreshListeners.delete(listener);
}

// refreshPlayer reads the player again once Spotify has applied a change.
export function refreshPlayer(delay = settleDelay) {
  window.setTimeout(() => {
    void queryClient.invalidateQueries({ queryKey: playerKey });
    for (const listener of refreshListeners) listener();
  }, delay);
}

export type TrackAction = "play" | "queue" | "playlist";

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
        /^Spotify confirmed \d+ (?:track additions|queued tracks)\. /,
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

// queueFailure describes how much of a queue request Spotify confirmed.
export function queueFailure(error: unknown, submitted: number): ActionError {
  const [detail] = ConnectError.from(error).findDetails(QueueProgressSchema);
  const queued = Math.min(detail?.queuedCount ?? 0, submitted);
  const uncertain = detail?.outcomeUncertain ?? writeOutcomeUncertain(error);
  const failure = actionError(
    error,
    uncertain
      ? "Spotify could not confirm the queue. Check your Spotify queue before adding the track again."
      : "Spotify could not add to your queue. Try again.",
  );
  if (!queued) return failure;
  return {
    ...failure,
    message: `Added ${queued} of ${trackCount(submitted)} to your Spotify queue. ${failure.message}`,
  };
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
  const pendingAction = ref<TrackAction>();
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
      pendingAction.value = undefined;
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
    const limit = action === "queue" ? maxQueueTracks : maxPlaybackTracks;
    if (ids.length > limit) {
      notice.value = {
        failed: true,
        message:
          action === "queue"
            ? `Select ${trackCount(limit)} or fewer to add to your queue.`
            : `Select ${trackCount(limit)} or fewer to play.`,
      };
      return;
    }

    playing.value = true;
    pendingAction.value = action;
    try {
      if (action === "queue") {
        const { queuedCount } = await playbackClient.queueTracks({
          trackIds: ids,
        });
        if (isCurrent()) {
          notice.value = {
            message:
              queuedCount === 1
                ? "Added to your Spotify queue."
                : `Added ${trackCount(queuedCount)} to your Spotify queue.`,
          };
        }
      } else {
        await playbackClient.playTracks({ trackIds: ids });
        if (isCurrent())
          notice.value = { message: "Playback started in Spotify." };
      }
      refreshPlayer();
    } catch (error) {
      if (isCurrent()) {
        notice.value = {
          ...(action === "queue"
            ? queueFailure(error, ids.length)
            : actionError(
                error,
                "Spotify could not confirm playback. Check your device.",
              )),
          failed: true,
        };
      }
    } finally {
      if (isCurrent()) {
        playing.value = false;
        pendingAction.value = undefined;
      }
    }
  }

  return {
    enabled,
    playlist,
    playing,
    pendingAction,
    notice,
    run,
    closePlaylist,
  };
}

export type PlaybackActions = ReturnType<typeof usePlaybackActions>;
