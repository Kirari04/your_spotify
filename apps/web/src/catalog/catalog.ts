import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { useMutation, useQuery } from "@tanstack/vue-query";
import { computed, onMounted, onUnmounted } from "vue";

import {
  expireSessionOn,
  fetchSession,
  historyKey,
  queryClient,
  sessionKey,
  transport,
} from "../api";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { CatalogService } from "../gen/yourspotify/v1/catalog_pb";

const client = createClient(CatalogService, transport);
const catalogKey = (id: string) => ["catalog", id] as const;
const currentOwner = () =>
  queryClient.getQueryData<SessionUser | null>(sessionKey)?.id;

let owner = currentOwner();
let lifetime = new AbortController();
queryClient.getQueryCache().subscribe(({ query }) => {
  if (query.queryKey[0] !== sessionKey[0]) return;
  const current = currentOwner();
  if (owner === current) return;
  const previous = owner;
  owner = current;
  lifetime.abort();
  lifetime = new AbortController();
  if (previous) {
    const queryKey = catalogKey(previous);
    void queryClient.cancelQueries({ queryKey });
    queryClient.removeQueries({ queryKey });
  }
});

function useCatalogSession() {
  return useQuery({
    queryKey: sessionKey,
    queryFn: ({ signal }) => fetchSession(signal),
  }).data;
}

async function request<T>(signal: AbortSignal, result: Promise<T>) {
  try {
    return await result;
  } catch (error) {
    if (!signal.aborted) expireSessionOn(error);
    throw error;
  }
}

export function validSearch(text: string) {
  const size = [...text].length;
  return size >= 3 && size <= 64 && !text.includes("\0");
}

export function useCatalogSearch(
  text: () => string,
  enabled: () => boolean,
  artistsOnly: () => boolean,
) {
  const user = useCatalogSession();
  return useQuery(
    computed(() => {
      const query = text();
      const onlyArtists = artistsOnly();
      return {
        queryKey: [
          ...catalogKey(user.value?.id ?? ""),
          "search",
          onlyArtists,
          query,
        ],
        enabled: Boolean(user.value) && enabled() && validSearch(query),
        staleTime: 0,
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          request(
            signal,
            client.searchCatalog(
              { query, artistsOnly: onlyArtists },
              { signal },
            ),
          ),
      };
    }),
  );
}

export function useBlacklist() {
  const user = useCatalogSession();
  return useQuery({
    queryKey: computed(() => [
      ...catalogKey(user.value?.id ?? ""),
      "blacklist",
    ]),
    enabled: computed(() => Boolean(user.value)),
    queryFn: ({ signal }) =>
      request(signal, client.listBlacklistedArtists({}, { signal })),
  });
}

export function useSetBlacklist() {
  const mutation = useMutation({
    scope: { id: "artist-blacklist" },
    mutationFn: async ({
      id,
      artistId,
      blacklisted,
    }: {
      id: string;
      artistId: string;
      blacklisted: boolean;
    }) => {
      if (id !== currentOwner())
        throw new ConnectError("Session changed", Code.Canceled);
      const signal = lifetime.signal;
      await request(
        signal,
        client.setArtistBlacklist({ artistId, blacklisted }, { signal }),
      );
    },
    onSuccess: async (_result, { id }) => {
      if (id !== currentOwner()) return;
      const keys = [catalogKey(id), [...historyKey, id], ["statistics", id]];
      await Promise.all(
        keys.map((queryKey) => queryClient.cancelQueries({ queryKey })),
      );
      await Promise.all(
        keys.map((queryKey) => queryClient.invalidateQueries({ queryKey })),
      );
    },
  });
  return {
    ...mutation,
    async set(artistId: string, blacklisted: boolean) {
      const id = currentOwner();
      if (!id)
        throw new ConnectError(
          "Sign in to update the blacklist",
          Code.Unauthenticated,
        );
      await mutation.mutateAsync({ id, artistId, blacklisted });
    },
  };
}

export function useCatalogSearchShortcut(open: () => void) {
  function handle(event: KeyboardEvent) {
    if (
      event.defaultPrevented ||
      event.isComposing ||
      event.repeat ||
      event.shiftKey ||
      event.altKey ||
      !(event.metaKey || event.ctrlKey) ||
      event.key.toLowerCase() !== "k" ||
      document.querySelector(
        '[role="dialog"][aria-modal="true"], [role="dialog"][data-state="open"]',
      )
    )
      return;
    event.preventDefault();
    open();
  }

  onMounted(() => window.addEventListener("keydown", handle));
  onUnmounted(() => window.removeEventListener("keydown", handle));
}
