import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/vue-query";
import { computed, onScopeDispose, ref, shallowRef, watch } from "vue";
import { useRoute } from "vue-router";

import { queryClient, sessionKey } from "../api";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  actionError,
  type ActionError,
  playbackClient,
  playerKey,
  settleDelay,
} from "./actions";
import {
  confirm,
  type Expectation,
  expectationFor,
  failureDelayFor,
  followsUp,
  needsReconnect,
  optimistic,
  type PlayerCommand,
  type PlayerSnapshot,
  pollDelay,
  positionAt,
  received,
} from "./playerState";

// Other tabs of the same browser learn about commands from this one.
const channelName = "yourspotify-player";
type CommandMessage = { owner: string; command: PlayerCommand };

export { playerKey, refreshPlayer, settleDelay } from "./actions";
export * from "./playerState";

export function usePlayer(user: () => SessionUser | null | undefined) {
  const route = useRoute();
  const owner = computed(() => {
    const current = user();
    if (!current || current.spotifyReauthRequired) return undefined;
    return /^\/share(?:\/|$)/i.test(route.path) ? undefined : current.id;
  });
  const busy = ref(false);
  const notice = shallowRef<ActionError>();
  const key = computed(() => [...playerKey, owner.value ?? ""]);
  // Keep the last reported playback in the query so expiry can restore it
  // even when a read errors, without clearing the query's error or retry delay.
  const optimisticSnapshot = shallowRef<PlayerSnapshot>();
  const activeCommand = shallowRef<{
    command: PlayerCommand;
    startedAt: number;
  }>();
  let generation = 0;
  let disposed = false;
  let peerTimer: number | undefined;

  // Spotify can answer a read with the state from before a command, for
  // example to another tab that read while the command was applying. Until
  // a read confirms the command or confirmWindow passes, the command's
  // result is shown. When the window ends with a command still unconfirmed,
  // the player is read once more. Skips always need that final check.
  let expectations: Expectation[] = [];
  let recheckTimer: number | undefined;
  function expect(queryKey: readonly string[], next: Expectation) {
    const command = next.command.case;
    expectations = [
      ...expectations.filter((e) => {
        switch (e.command.case) {
          case "pause":
          case "resume":
            return command !== "pause" && command !== "resume";
          case "next":
          case "previous":
            return command !== "next" && command !== "previous";
          default:
            return e.command.case !== command;
        }
      }),
      next,
    ];
    scheduleRecheck(queryKey);
  }
  function scheduleRecheck(queryKey: readonly string[]) {
    window.clearTimeout(recheckTimer);
    recheckTimer = undefined;
    if (!expectations.length) return;
    const until = Math.max(...expectations.map((e) => e.until));
    recheckTimer = window.setTimeout(
      async () => {
        recheckTimer = undefined;
        expectations = [];
        optimisticSnapshot.value = undefined;
        if (busy.value) return; // Re-enabling the query will read after the command.
        const revision = generation;
        if (query.isFetching.value) {
          // Let an existing read finish so its Retry-After can govern this read.
          await query.refetch({ cancelRefetch: false });
        }
        if (
          disposed ||
          generation !== revision ||
          busy.value ||
          expectations.length
        )
          return;
        if (!followsUp(queryClient.getQueryState(queryKey)?.error)) return;
        void queryClient.invalidateQueries(
          { queryKey, exact: true },
          { cancelRefetch: false },
        );
      },
      Math.max(0, until - Date.now()),
    );
  }
  onScopeDispose(() => {
    disposed = true;
    window.clearTimeout(recheckTimer);
  });
  const snapshot = computed(() => {
    const base = optimisticSnapshot.value ?? query.data.value;
    const active = activeCommand.value;
    return base && active
      ? optimistic(base, active.command, active.startedAt)
      : base;
  });
  watch(
    owner,
    () => {
      generation++;
      expectations = [];
      optimisticSnapshot.value = undefined;
      activeCommand.value = undefined;
      window.clearTimeout(recheckTimer);
      window.clearTimeout(peerTimer);
    },
    { flush: "sync" },
  );

  const query = useQuery<
    PlayerSnapshot,
    Error,
    PlayerSnapshot,
    readonly string[]
  >({
    queryKey: key,
    enabled: computed(() => Boolean(owner.value) && !busy.value),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: ({ state }) => !needsReconnect(state.error),
    refetchInterval: ({ state }) => {
      if (state.error) return failureDelayFor(state.error, Date.now());
      return pollDelay(state.data, Date.now());
    },
    queryFn: async ({ signal, queryKey }): Promise<PlayerSnapshot> => {
      const response = await playbackClient.getPlayer({}, { signal });
      const now = Date.now();
      const previous = queryClient.getQueryData<PlayerSnapshot>(queryKey);
      const reply = received(previous, response.state, now);
      if (signal.aborted || queryKey[1] !== owner.value || disposed)
        return reply;
      const { snapshot: shown, pending: unconfirmed } = confirm(
        reply,
        expectations,
        now,
      );
      optimisticSnapshot.value = shown === reply ? undefined : shown;
      expectations = unconfirmed;
      scheduleRecheck(queryKey);
      return reply;
    },
  });

  watch(
    () => query.error.value,
    (error) => {
      // The dashboard session may have ended along with Spotify access.
      if (ConnectError.from(error).code === Code.Unauthenticated) {
        void queryClient.invalidateQueries({ queryKey: sessionKey });
      }
    },
  );

  const now = ref(Date.now());
  let ticker: number | undefined;
  watch(
    () => snapshot.value?.state?.playing,
    (playing) => {
      window.clearInterval(ticker);
      ticker = undefined;
      now.value = Date.now();
      if (playing) {
        ticker = window.setInterval(() => {
          now.value = Date.now();
        }, 500);
      }
    },
    { immediate: true },
  );

  let noticeTimer: number | undefined;
  function showNotice(value?: ActionError) {
    window.clearTimeout(noticeTimer);
    notice.value = value;
    if (value && !value.reconnect) {
      noticeTimer = window.setTimeout(() => {
        notice.value = undefined;
      }, 8_000);
    }
  }
  onScopeDispose(() => {
    window.clearInterval(ticker);
    window.clearTimeout(noticeTimer);
  });
  watch(owner, () => showNotice(undefined));

  const channel =
    typeof BroadcastChannel === "undefined"
      ? undefined
      : new BroadcastChannel(channelName);
  channel?.addEventListener("message", (event: MessageEvent) => {
    const message = event.data as Partial<CommandMessage> | undefined;
    if (!message?.command || !owner.value || message.owner !== owner.value) {
      return;
    }
    const queryKey = key.value;
    expect(queryKey, expectationFor(message.command, Date.now()));
    window.clearTimeout(peerTimer);
    peerTimer = window.setTimeout(
      () =>
        void queryClient.invalidateQueries(
          { queryKey, exact: true },
          { cancelRefetch: false },
        ),
      settleDelay,
    );
  });
  onScopeDispose(() => {
    window.clearTimeout(peerTimer);
    channel?.close();
  });

  // Spotify does not guarantee the order of player commands, so each one
  // waits for the previous answer. Reads pause until Spotify settles.
  let chain = Promise.resolve();
  let pending = 0;
  let settleTimer: number | undefined;
  onScopeDispose(() => window.clearTimeout(settleTimer));

  function control(command: PlayerCommand) {
    if (!owner.value || !snapshot.value?.state) return Promise.resolve(false);
    const id = owner.value;
    const queryKey = key.value;
    const revision = generation;
    const isCurrent = () => !disposed && generation === revision;
    pending++;
    busy.value = true;
    window.clearTimeout(settleTimer);
    const result = chain.then(async () => {
      if (!isCurrent()) return false;
      showNotice(undefined);
      await queryClient.cancelQueries({ queryKey });
      if (!isCurrent() || !snapshot.value?.state) return false;
      // Apply the in-flight command over the accepted state so an earlier
      // command can expire without also clearing this one's effect.
      activeCommand.value = { command, startedAt: Date.now() };
      try {
        await playbackClient.controlPlayer({ command });
        if (isCurrent()) {
          optimisticSnapshot.value = snapshot.value;
          expect(queryKey, expectationFor(command, Date.now()));
          channel?.postMessage({ owner: id, command } satisfies CommandMessage);
        }
        return true;
      } catch (error) {
        if (isCurrent()) {
          showNotice(
            actionError(
              error,
              "Spotify could not confirm the command. Try again.",
            ),
          );
        }
        return false;
      } finally {
        if (isCurrent()) activeCommand.value = undefined;
      }
    });
    chain = result.then(() => {
      if (--pending || disposed) return;
      // Re-enabling the query reads the state again after Spotify settles.
      settleTimer = window.setTimeout(() => {
        if (!expectations.length) optimisticSnapshot.value = undefined;
        busy.value = false;
      }, settleDelay);
    });
    return result;
  }

  const position = computed(() => positionAt(snapshot.value, now.value));
  const reconnect = computed(
    () => Boolean(owner.value) && needsReconnect(query.error.value),
  );

  return {
    owner,
    snapshot,
    position,
    busy,
    notice,
    reconnect,
    control,
    dismissNotice: () => showNotice(undefined),
  };
}

export type Player = ReturnType<typeof usePlayer>;
