import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/vue-query";
import { computed, onScopeDispose, ref, shallowRef, watch } from "vue";
import { useRoute } from "vue-router";

import { queryClient, sessionKey } from "../api";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  actionError,
  type ActionError,
  onRefreshPlayer,
  playbackClient,
  playerKey,
  settleDelay,
} from "./actions";
import {
  confirm,
  describeFailure,
  type Expectation,
  expectationFor,
  failureDelayFor,
  followsUp,
  needsReconnect,
  optimistic,
  type PlayerCommand,
  type PlayerFailure,
  type PlayerSnapshot,
  pollDelay,
  positionAt,
  received,
  reconnects,
} from "./playerState";
import {
  channelName,
  createLeadership,
  decodeSnapshot,
  encodeSnapshot,
  leaderLock,
  newer,
  parseMessage,
  type SyncMessage,
  takeoverDelay,
} from "./playerSync";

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
  // Only the leading tab reads the player. The others show its replies and
  // the failure of its latest read.
  const leading = ref(false);
  const peerFailure = shallowRef<PlayerFailure>();
  let generation = 0;
  let disposed = false;
  let peerTimer: number | undefined;
  let takeoverTimer: number | undefined;

  // Other tabs of the same browser share replies and commands with this one.
  const channel =
    typeof BroadcastChannel === "undefined"
      ? undefined
      : new BroadcastChannel(channelName);
  function post(message: SyncMessage) {
    try {
      channel?.postMessage(message);
    } catch {
      // The channel closes with the page.
    }
  }

  // Spotify can answer a read with the state from before a command, for
  // example to another tab that read while the command was applying. Until
  // a read confirms the command or confirmWindow passes, the command's
  // result is shown. When the window ends with a command still unconfirmed,
  // the leader reads once more. Skips always need that final check.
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
        if (!leading.value) return; // The leader reads for this tab.
        const revision = generation;
        if (query.isFetching.value) {
          // Let an existing read finish so its Retry-After can govern this read.
          await query.refetch({ cancelRefetch: false });
        }
        if (
          disposed ||
          generation !== revision ||
          busy.value ||
          !leading.value ||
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

  // accept shows a reply, read here or by the leader, over the commands
  // that it may predate.
  function accept(reply: PlayerSnapshot, queryKey: readonly string[]) {
    const { snapshot: shown, pending: unconfirmed } = confirm(
      reply,
      expectations,
      Date.now(),
    );
    optimisticSnapshot.value = shown === reply ? undefined : shown;
    expectations = unconfirmed;
    scheduleRecheck(queryKey);
  }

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
      peerFailure.value = undefined;
      window.clearTimeout(recheckTimer);
      window.clearTimeout(peerTimer);
      window.clearTimeout(takeoverTimer);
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
    enabled: computed(
      () => Boolean(owner.value) && !busy.value && leading.value,
    ),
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
      const id = queryKey[1];
      const isCurrent = () =>
        !signal.aborted && id === owner.value && !disposed;
      let response;
      try {
        response = await playbackClient.getPlayer({}, { signal });
      } catch (error) {
        if (isCurrent()) {
          const previous = queryClient.getQueryData<PlayerSnapshot>(queryKey);
          post({
            type: "state",
            owner: id,
            snapshot: previous && encodeSnapshot(previous),
            failure: describeFailure(error),
          });
        }
        throw error;
      }
      const now = Date.now();
      const previous = queryClient.getQueryData<PlayerSnapshot>(queryKey);
      const reply = received(previous, response.state, now);
      if (!isCurrent()) return reply;
      accept(reply, queryKey);
      post({ type: "state", owner: id, snapshot: encodeSnapshot(reply) });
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

  // A visible tab of the viewer waits for the leader lock. The browser
  // hands it on when the leader closes, hides or freezes.
  const visible = ref(document.visibilityState === "visible");
  const frozen = ref(false);
  const onVisibility = () => {
    visible.value = document.visibilityState === "visible";
  };
  const onFreeze = () => (frozen.value = true);
  const onResume = () => (frozen.value = false);
  const onPageHide = (event: PageTransitionEvent) => {
    if (event.persisted) frozen.value = true;
  };
  document.addEventListener("visibilitychange", onVisibility);
  document.addEventListener("freeze", onFreeze);
  document.addEventListener("resume", onResume);
  window.addEventListener("pagehide", onPageHide);
  window.addEventListener("pageshow", onResume);
  const lockName = computed(() =>
    leaderLock({
      owner: owner.value,
      visible: visible.value,
      frozen: frozen.value,
    }),
  );
  // Without a channel no tab can share its replies, so every tab reads.
  const locks =
    channel && typeof navigator !== "undefined" ? navigator.locks : undefined;
  const leadership = createLeadership(locks, (value) => {
    leading.value = value;
  });
  watch(lockName, (name) => leadership.want(name), { immediate: true });

  // A waiting tab takes the lock from a leader that stopped sending
  // replies, for example one whose timers the browser throttles.
  function watchLeader() {
    window.clearTimeout(takeoverTimer);
    takeoverTimer = undefined;
    if (!locks || leading.value || !lockName.value) return;
    const delay = takeoverDelay(
      queryClient.getQueryData<PlayerSnapshot>(key.value),
      peerFailure.value,
      Date.now(),
    );
    if (delay === false) return;
    takeoverTimer = window.setTimeout(() => leadership.takeOver(), delay);
  }
  watch([leading, lockName], watchLeader, { immediate: true });

  // A tab that opens or changes viewer asks the leader for its latest reply.
  watch(
    owner,
    (id) => {
      if (id) post({ type: "hello", owner: id });
    },
    { immediate: true },
  );

  function share(id: string) {
    const data = queryClient.getQueryData<PlayerSnapshot>(key.value);
    const error = query.error.value;
    if (!data && !error) return; // The first read is still running.
    post({
      type: "state",
      owner: id,
      snapshot: data && encodeSnapshot(data),
      failure: error ? describeFailure(error) : undefined,
    });
  }

  function refetchSoon(queryKey: readonly string[]) {
    window.clearTimeout(peerTimer);
    peerTimer = window.setTimeout(
      () =>
        void queryClient.invalidateQueries(
          { queryKey, exact: true },
          { cancelRefetch: false },
        ),
      settleDelay,
    );
  }

  channel?.addEventListener("message", (event: MessageEvent) => {
    const message = parseMessage(event.data, owner.value);
    if (!message || disposed) return;
    const queryKey = key.value;
    switch (message.type) {
      case "hello":
        if (leading.value) share(message.owner);
        return;
      case "refresh":
        if (leading.value) {
          void queryClient.invalidateQueries(
            { queryKey, exact: true },
            { cancelRefetch: false },
          );
        }
        return;
      case "command":
        expect(queryKey, expectationFor(message.command, Date.now()));
        // The leader reads the result for every tab once Spotify settles.
        if (leading.value) refetchSoon(queryKey);
        return;
      case "state": {
        if (
          message.failure?.code === Code.Unauthenticated &&
          peerFailure.value?.code !== Code.Unauthenticated
        ) {
          void queryClient.invalidateQueries({ queryKey: sessionKey });
        }
        peerFailure.value = message.failure;
        if (message.snapshot) {
          const incoming = decodeSnapshot(message.snapshot);
          if (
            newer(queryClient.getQueryData<PlayerSnapshot>(queryKey), incoming)
          ) {
            accept(incoming, queryKey);
            queryClient.setQueryData(queryKey, incoming);
          }
        }
        watchLeader();
        return;
      }
    }
  });
  onScopeDispose(
    onRefreshPlayer(() => {
      // The leader's own query was invalidated with the others.
      if (!leading.value && owner.value) {
        post({ type: "refresh", owner: owner.value });
      }
    }),
  );
  onScopeDispose(() => {
    window.clearTimeout(peerTimer);
    window.clearTimeout(takeoverTimer);
    document.removeEventListener("visibilitychange", onVisibility);
    document.removeEventListener("freeze", onFreeze);
    document.removeEventListener("resume", onResume);
    window.removeEventListener("pagehide", onPageHide);
    window.removeEventListener("pageshow", onResume);
    leadership.dispose();
    channel?.close();
  });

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
          post({ type: "command", owner: id, command });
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
      // Re-enabling the leader's query reads the state again after Spotify
      // settles. Another leader reads once the command message reaches it.
      settleTimer = window.setTimeout(() => {
        if (!expectations.length) optimisticSnapshot.value = undefined;
        busy.value = false;
      }, settleDelay);
    });
    return result;
  }

  const position = computed(() => positionAt(snapshot.value, now.value));
  const reconnect = computed(
    () =>
      Boolean(owner.value) &&
      (needsReconnect(query.error.value) ||
        (!leading.value && reconnects(peerFailure.value))),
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
