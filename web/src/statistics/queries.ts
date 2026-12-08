import { createClient } from "@connectrpc/connect";
import { useInfiniteQuery, useQuery } from "@tanstack/vue-query";
import {
  computed,
  onMounted,
  onUnmounted,
  ref,
  toValue,
  type MaybeRefOrGetter,
} from "vue";
import { useRoute, useRouter } from "vue-router";

import {
  expireSessionOn,
  fetchSession,
  queryClient,
  sessionKey,
  statisticsKey,
  transport,
} from "../api";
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
import { useAccountPreferences } from "../settings/account";
import {
  asListeningPeriod,
  keepSubject,
  periodQuery,
  subjectKey,
  previousBounds,
  type Catalog,
} from "./model";
import { useSharedStatistics } from "./share";

export const statisticsClient = createClient(StatisticsService, transport);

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
  usePreferredPeriod = false,
) {
  const route = useRoute();
  const router = useRouter();
  const shared = useSharedStatistics();
  const preferences = shared ? undefined : useAccountPreferences();
  const user = shared
    ? ref<SessionUser | null>()
    : useQuery({
        queryKey: sessionKey,
        queryFn: ({ signal }) => fetchSession(signal),
      }).data;
  const now = ref(new Date());
  let timer: number;
  onMounted(() => {
    timer = window.setInterval(() => {
      now.value = new Date();
    }, 30_000);
  });
  onUnmounted(() => window.clearInterval(timer));

  const calendar = computed(() => shared?.info.data.value ?? user.value);
  const zone = computed(() => timeZoneOrLocal(calendar.value?.timezone ?? ""));
  const locale = computed(() => dateLocale(calendar.value?.dateFormat));
  const weekStartsOn = computed(() => weekStart(calendar.value?.weekStartsOn));
  const sessionScope = computed(() =>
    shared
      ? [...shared.queryKey, zone.value]
      : [...statisticsKey, user.value?.id, zone.value],
  );
  const enabled = computed(() =>
    shared
      ? !shared.invalid.value
      : Boolean(user.value) &&
        (!usePreferredPeriod ||
          route.query.period !== undefined ||
          !preferences?.isPending.value),
  );
  const period = computed(() =>
    readPeriod(
      {
        ...route.query,
        period:
          route.query.period ??
          ((usePreferredPeriod &&
            preferences?.data.value?.preferences?.statsPeriod) ||
            defaultPeriod),
      },
      zone.value,
    ),
  );
  // Keep the period when following a ranking or item link.
  const query = computed(() => periodQuery(period.value));
  const explicitMetric = computed(() =>
    route.query.metric === "duration"
      ? RankingMetric.DURATION
      : route.query.metric === "listens"
        ? RankingMetric.LISTENS
        : undefined,
  );
  const metric = computed(
    () =>
      explicitMetric.value ??
      (preferences?.data.value?.preferences?.metric === "duration"
        ? RankingMetric.DURATION
        : defaultMetric),
  );
  const metricReady = computed(
    () => explicitMetric.value !== undefined || !preferences?.isPending.value,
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
    shared: Boolean(shared),
    client: shared?.client ?? statisticsClient,
    request: shared?.request ?? statisticsRequest,
    enabled,
    now,
    zone,
    locale,
    weekStartsOn,
    sessionScope,
    period,
    query,
    metric,
    metricReady,
    topItems: computed(
      () => preferences?.data.value?.preferences?.topItems ?? 0,
    ),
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
      // Changing the period keeps the last figures until the new ones arrive.
      const subject = [...context.sessionScope.value, "overview", previous];
      return {
        queryKey: [...context.sessionScope.value, "overview", start, end],
        enabled: context.enabled.value && (!previous || start !== undefined),
        staleTime: 0,
        meta: { subject: subjectKey(subject) },
        placeholderData: keepSubject(subject),
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          context.request(
            signal,
            context.client.getOverview(
              { period: asListeningPeriod(start, end) },
              { signal },
            ),
          ),
      };
    }),
  );
}

function topQuery(
  context: ReturnType<typeof useStatistics>,
  { kind }: Catalog,
  limit: number,
) {
  const [start, end] = context.requestBounds.value;
  const metric = context.metric.value;
  return {
    key: [...context.sessionScope.value, start, end, kind, metric, limit],
    // A new period or metric keeps the same ranking on screen until it loads.
    subject: [...context.sessionScope.value, kind, limit],
    enabled: context.enabled.value && context.metricReady.value,
    fetch: (signal: AbortSignal, offset?: number) =>
      context.request(
        signal,
        context.client.getTop(
          {
            period: asListeningPeriod(start, end),
            kind,
            metric,
            limit,
            offset,
          },
          { signal },
        ),
      ),
  };
}

export function useTop(
  context: ReturnType<typeof useStatistics>,
  catalog: () => Catalog,
  limit: MaybeRefOrGetter<number>,
) {
  return useQuery(
    computed(() => {
      const query = topQuery(context, catalog(), toValue(limit));
      return {
        queryKey: [...query.key, "top"],
        enabled: query.enabled,
        staleTime: 0,
        meta: { subject: subjectKey([...query.subject, "top"]) },
        placeholderData: keepSubject([...query.subject, "top"]),
        queryFn: ({ signal }: { signal: AbortSignal }) => query.fetch(signal),
      };
    }),
  );
}

export function useTopPages(
  context: ReturnType<typeof useStatistics>,
  catalog: () => Catalog,
  limit: number,
) {
  return useInfiniteQuery(
    computed(() => {
      const query = topQuery(context, catalog(), limit);
      return {
        queryKey: [...query.key, "top-pages"],
        enabled: query.enabled,
        meta: { subject: subjectKey([...query.subject, "top-pages"]) },
        placeholderData: keepSubject([...query.subject, "top-pages"]),
        initialPageParam: 0,
        getNextPageParam: (last: Awaited<ReturnType<typeof query.fetch>>) =>
          last.nextOffset,
        queryFn: ({
          signal,
          pageParam,
        }: {
          signal: AbortSignal;
          pageParam: number;
        }) => query.fetch(signal, pageParam),
      };
    }),
  );
}
