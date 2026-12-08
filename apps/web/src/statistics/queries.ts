import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { useQuery } from "@tanstack/vue-query";
import { computed, onMounted, onUnmounted, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { expireSessionOn, fetchSession, queryClient, sessionKey } from "../api";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  StatisticsService,
  RankingMetric,
} from "../gen/yourspotify/v1/statistics_pb";
import {
  dateLocale,
  periodBounds,
  readPeriod,
  timeZoneOrLocal,
  weekStart,
  type Period,
} from "../history/period";
import { asListeningPeriod, periodQuery, previousBounds } from "./model";

export const statisticsClient = createClient(
  StatisticsService,
  createConnectTransport({ baseUrl: `${window.location.origin}/api` }),
);

const statisticsKey = ["statistics"] as const;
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
    const queryKey = [...statisticsKey, previous];
    void queryClient.cancelQueries({ queryKey });
    queryClient.removeQueries({ queryKey });
  }
});

export async function statisticsRequest<T>(
  signal: AbortSignal,
  request: Promise<T>,
) {
  try {
    return await request;
  } catch (error) {
    if (!signal.aborted) expireSessionOn(error);
    throw error;
  }
}

export function useStatistics(
  defaultPeriod: string,
  defaultMetric: RankingMetric,
) {
  const route = useRoute();
  const router = useRouter();
  const { data: user } = useQuery({
    queryKey: sessionKey,
    queryFn: ({ signal }) => fetchSession(signal),
  });
  const now = ref(new Date());
  let timer: number;
  onMounted(() => {
    timer = window.setInterval(() => {
      now.value = new Date();
    }, 30_000);
  });
  onUnmounted(() => window.clearInterval(timer));

  const zone = computed(() => timeZoneOrLocal(user.value?.timezone ?? ""));
  const locale = computed(() => dateLocale(user.value?.dateFormat));
  const weekStartsOn = computed(() => weekStart(user.value?.weekStartsOn));
  const sessionScope = computed(
    () => [...statisticsKey, user.value?.id, zone.value] as const,
  );
  const period = computed(() =>
    readPeriod(
      { ...route.query, period: route.query.period ?? defaultPeriod },
      zone.value,
    ),
  );
  // Keep the period when following a ranking or item link.
  const query = computed(() => periodQuery(period.value));
  const metric = computed(() =>
    route.query.metric === "duration"
      ? RankingMetric.DURATION
      : route.query.metric === "listens"
        ? RankingMetric.LISTENS
        : defaultMetric,
  );
  const bounds = computed(() =>
    periodBounds(period.value, now.value, zone.value, weekStartsOn.value),
  );
  const requestBounds = computed(
    () => [bounds.value?.start.getTime(), bounds.value?.end.getTime()] as const,
  );
  const lastBounds = computed(() => {
    const interval = previousBounds(
      period.value,
      now.value,
      zone.value,
      weekStartsOn.value,
    );
    return [interval?.start.getTime(), interval?.end.getTime()] as const;
  });

  function changePeriod(value: Period) {
    void router.replace({
      query: {
        ...route.query,
        ...periodQuery(value),
        at: value.kind === "preset" ? value.anchor : undefined,
        from: value.kind === "custom" ? value.from : undefined,
        to: value.kind === "custom" ? value.to : undefined,
      },
    });
  }

  function changeMetric(value: RankingMetric) {
    void router.replace({
      query: {
        ...route.query,
        metric: value === RankingMetric.DURATION ? "duration" : "listens",
      },
    });
  }

  return {
    user,
    now,
    zone,
    locale,
    weekStartsOn,
    sessionScope,
    period,
    query,
    metric,
    bounds,
    requestBounds,
    lastBounds,
    changePeriod,
    changeMetric,
  };
}

export function useOverview(
  context: ReturnType<typeof useStatistics>,
  previous = false,
) {
  return useQuery(
    computed(() => {
      const [start, end] = previous
        ? context.lastBounds.value
        : context.requestBounds.value;
      return {
        queryKey: [...context.sessionScope.value, "overview", start, end],
        enabled:
          Boolean(context.user.value) && (!previous || start !== undefined),
        staleTime: 0,
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          statisticsRequest(
            signal,
            statisticsClient.getOverview(
              { period: asListeningPeriod(start, end) },
              { signal },
            ),
          ),
      };
    }),
  );
}

export function useTop(
  context: ReturnType<typeof useStatistics>,
  catalog: () => import("./model").Catalog,
  limit: number,
) {
  return useQuery(
    computed(() => {
      const [start, end] = context.requestBounds.value;
      const { kind } = catalog();
      const metric = context.metric.value;
      return {
        queryKey: [
          ...context.sessionScope.value,
          "top",
          start,
          end,
          kind,
          metric,
          limit,
        ],
        enabled: Boolean(context.user.value),
        staleTime: 0,
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          statisticsRequest(
            signal,
            statisticsClient.getTop(
              { period: asListeningPeriod(start, end), kind, metric, limit },
              { signal },
            ),
          ),
      };
    }),
  );
}
