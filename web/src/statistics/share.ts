import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { useQuery } from "@tanstack/vue-query";
import {
  inject,
  onUnmounted,
  provide,
  ref,
  watch,
  type InjectionKey,
} from "vue";
import type { LocationQueryRaw } from "vue-router";

import { queryClient } from "../api";
import { StatisticsService } from "../gen/yourspotify/v1/statistics_pb";
import type { Catalog } from "./model";

const shareScope: InjectionKey<ReturnType<typeof provideSharedStatistics>> =
  Symbol("shared statistics");
let nextScope = 0;

export function provideSharedStatistics(token: string) {
  // Each visit has its own cache namespace without recording the token in keys.
  const queryKey = ["shared-statistics", ++nextScope] as const;
  const invalid = ref(!token || /[^!-~]/.test(token));
  const client = createClient(
    StatisticsService,
    createConnectTransport({
      baseUrl: `${window.location.origin}/api`,
      fetch: (input, init) =>
        window.fetch(input, { ...init, credentials: "omit" }),
      interceptors: [
        (next) => (rpc) => {
          rpc.header.set("X-YourSpotify-Share-Token", token);
          return next(rpc);
        },
      ],
    }),
  );

  function forget() {
    void queryClient.cancelQueries({ queryKey });
    queryClient.removeQueries({ queryKey });
  }

  onUnmounted(forget);
  watch(invalid, forget, { flush: "post" });

  async function request<T>(signal: AbortSignal, response: Promise<T>) {
    try {
      return await response;
    } catch (error) {
      if (
        !signal.aborted &&
        ConnectError.from(error).code === Code.Unauthenticated
      ) {
        invalid.value = true;
      }
      throw error;
    }
  }

  const info = useQuery({
    queryKey: [...queryKey, "calendar"],
    enabled: () => !invalid.value,
    queryFn: ({ signal }) =>
      request(signal, client.getShareInfo({}, { signal })),
  });
  const scope = { token, queryKey, invalid, client, request, info };
  provide(shareScope, scope);
  return scope;
}

export function useSharedStatistics() {
  return inject(shareScope, undefined);
}

export function useStatisticsLinks() {
  const shared = useSharedStatistics();
  const scope = shared ? { token: shared.token } : {};

  return {
    topLocation(kind: Catalog, query?: LocationQueryRaw) {
      return {
        name: shared ? "share-top" : "stats-top",
        params: { ...scope, kind: kind.path },
        query,
      };
    },
    itemLocation(item: Catalog, id: string, query?: LocationQueryRaw) {
      return {
        name: shared ? "share-item" : "stats-item",
        params: { ...scope, item: item.detail, id },
        query,
      };
    },
  };
}
