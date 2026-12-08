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
  confirmWindow,
  type Expectation,
  failureDelayFor,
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

  // Spotify can answer a read with the state from before a command, for
  // example to another tab that read while the command was applying. Until
  // a read confirms the command or confirmWindow passes, the command's
  // result is shown and the player is read once more when the window ends.
  let expectations: Expectation[] = [];
  let recheckTimer: number | undefined;
  function expect(command: PlayerCommand) {
    expectations = [
      ...expectations.filter((e) => e.command.case !== command.case),
      { command, until: Date.now() + confirmWindow },
    ];
  }
  function scheduleRecheck(queryKey: readonly string[]) {
    window.clearTimeout(recheckTimer);
    if (!expectations.length) return;
    const until = Math.max(...expectations.map((e) => e.until));
    recheckTimer = window.setTimeout(
      () => void queryClient.invalidateQueries({ queryKey }),
      Math.max(0, until - Date.now()),
    );
  }
  onScopeDispose(() => window.clearTimeout(recheckTimer));
  watch(owner, () => {
    expectations = [];
    window.clearTimeout(recheckTimer);
  });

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
      if (!expectations.length) return reply;
      const { snapshot, pending } = confirm(reply, expectations, now);
      expectations = pending;
      scheduleRecheck(queryKey);
      return snapshot;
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
    () => query.data.value?.state?.playing,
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
  let peerTimer: number | undefined;
  channel?.addEventListener("message", (event: MessageEvent) => {
    const message = event.data as Partial<CommandMessage> | undefined;
    if (!message?.command || !owner.value || message.owner !== owner.value) {
      return;
    }
    expect(message.command);
    const queryKey = key.value;
    window.clearTimeout(peerTimer);
    peerTimer = window.setTimeout(
      () => void queryClient.invalidateQueries({ queryKey }),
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
    if (!owner.value || !query.data.value?.state) return Promise.resolve(false);
    const id = owner.value;
    const queryKey = key.value;
    pending++;
    busy.value = true;
    window.clearTimeout(settleTimer);
    const result = chain.then(async () => {
      const snapshot = queryClient.getQueryData<PlayerSnapshot>(queryKey);
      if (owner.value !== id || !snapshot?.state) return false;
      showNotice(undefined);
      await queryClient.cancelQueries({ queryKey });
      queryClient.setQueryData(
        queryKey,
        optimistic(snapshot, command, Date.now()),
      );
      try {
        await playbackClient.controlPlayer({ command });
        expect(command);
        channel?.postMessage({ owner: id, command } satisfies CommandMessage);
        return true;
      } catch (error) {
        queryClient.setQueryData(queryKey, snapshot);
        if (owner.value === id) {
          showNotice(
            actionError(
              error,
              "Spotify could not confirm the command. Try again.",
            ),
          );
        }
        return false;
      }
    });
    chain = result.then(() => {
      if (--pending) return;
      // Re-enabling the query reads the state again after Spotify settles.
      settleTimer = window.setTimeout(() => {
        busy.value = false;
        void queryClient.invalidateQueries({ queryKey });
      }, settleDelay);
    });
    return result;
  }

  const snapshot = computed(() => query.data.value);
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
