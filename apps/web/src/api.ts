import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { QueryClient } from "@tanstack/vue-query";

import { HistoryService, SessionService } from "./gen/yourspotify/v1/app_pb";

export const sessionKey = ["session"] as const;
export const historyKey = ["history"] as const;
export const statisticsKey = ["statistics"] as const;
export const insightsKey = ["insights"] as const;

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      retry: (count, error) =>
        count < 1 &&
        [Code.Unavailable, Code.Unknown].includes(
          ConnectError.from(error).code,
        ),
    },
  },
});

export const transport = createConnectTransport({
  baseUrl: `${window.location.origin}/api`,
});

export const historyClient = createClient(HistoryService, transport);
export const sessionClient = createClient(SessionService, transport);

export async function fetchSession(signal: AbortSignal) {
  try {
    return (await sessionClient.getSession({}, { signal })).user ?? null;
  } catch (error) {
    if (ConnectError.from(error).code === Code.Unauthenticated) return null;
    throw error;
  }
}

export function expireSessionOn(error: unknown) {
  if (ConnectError.from(error).code === Code.Unauthenticated) {
    void queryClient.cancelQueries({ queryKey: sessionKey });
    queryClient.setQueryData(sessionKey, null);
  }
}

export async function refreshListeningData(userId: string) {
  const keys = [historyKey[0], statisticsKey[0], insightsKey[0], "catalog"].map(
    (resource) => [resource, userId],
  );
  await Promise.all(
    keys.map((queryKey) => queryClient.cancelQueries({ queryKey })),
  );
  await Promise.all(
    keys.map((queryKey) => queryClient.invalidateQueries({ queryKey })),
  );
}
