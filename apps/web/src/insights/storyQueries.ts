import { createClient } from "@connectrpc/connect";
import { TZDate } from "@date-fns/tz";
import { useQuery } from "@tanstack/vue-query";
import { computed, onMounted, onUnmounted, ref } from "vue";

import {
  expireSessionOn,
  fetchSession,
  insightsKey,
  queryClient,
  sessionKey,
  transport,
} from "../api";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  InsightsService,
  type GetStoryResponse,
} from "../gen/yourspotify/v1/insights_pb";
import { dateLocale, dayOf, timeZoneOrLocal } from "../history/period";

const client = createClient(InsightsService, transport);
const currentOwner = () =>
  queryClient.getQueryData<SessionUser | null>(sessionKey)?.id;
let owner = currentOwner();

queryClient.getQueryCache().subscribe(({ query }) => {
  if (query.queryKey[0] !== sessionKey[0]) return;
  const current = currentOwner();
  if (owner === current) return;
  const previous = owner;
  owner = current;
  if (previous) {
    const queryKey = [...insightsKey, previous];
    void queryClient.cancelQueries({ queryKey });
    queryClient.removeQueries({ queryKey });
  }
});

export function useStorySession() {
  const { data: user } = useQuery({
    queryKey: sessionKey,
    queryFn: ({ signal }) => fetchSession(signal),
  });
  const now = ref(Date.now());
  let timer: number;
  onMounted(() => {
    timer = window.setInterval(() => {
      now.value = Date.now();
    }, 30_000);
  });
  onUnmounted(() => window.clearInterval(timer));

  const zone = computed(() => timeZoneOrLocal(user.value?.timezone ?? ""));
  const locale = computed(() => dateLocale(user.value?.dateFormat));
  const day = computed(() => dayOf(new TZDate(now.value, zone.value)));
  return { user, zone, locale, day };
}

type Context = ReturnType<typeof useStorySession>;

async function request<T>(signal: AbortSignal, response: Promise<T>) {
  try {
    return await response;
  } catch (error) {
    if (!signal.aborted) expireSessionOn(error);
    throw error;
  }
}

function scope(context: Context) {
  return [
    ...insightsKey,
    context.user.value?.id,
    context.zone.value,
    context.day.value,
  ];
}

export function useStory(
  context: Context,
  days: () => number,
  limit: () => number,
) {
  return useQuery(
    computed(() => {
      const sessionScope = scope(context);
      const forgottenDays = days();
      const pageSize = limit();
      return {
        queryKey: [...sessionScope, "story", forgottenDays, pageSize],
        enabled: Boolean(context.user.value),
        placeholderData: (
          data: GetStoryResponse | undefined,
          previous: { queryKey: readonly unknown[] } | undefined,
        ) =>
          sessionScope.every((value, i) => previous?.queryKey[i] === value)
            ? data
            : undefined,
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          request(
            signal,
            client.getStory({ forgottenDays, limit: pageSize }, { signal }),
          ),
      };
    }),
  );
}

export function useOnThisDay(context: Context) {
  return useQuery(
    computed(() => ({
      queryKey: [...scope(context), "anniversaries"],
      enabled: Boolean(context.user.value),
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        request(signal, client.getOnThisDay({}, { signal })),
    })),
  );
}
