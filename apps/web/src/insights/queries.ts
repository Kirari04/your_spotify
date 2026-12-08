import { createClient } from "@connectrpc/connect";
import { useQuery } from "@tanstack/vue-query";
import { computed, toValue, type MaybeRefOrGetter } from "vue";
import { useRoute, useRouter } from "vue-router";

import { insightsKey, queryClient, sessionKey, transport } from "../api";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  InsightsService,
  InsightStep,
} from "../gen/yourspotify/v1/insights_pb";
import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import { useAccountPreferences } from "../settings/account";
import { asListeningPeriod, type Bucket } from "../statistics/model";
import { statisticsRequest, useStatistics } from "../statistics/queries";

export const insightsClient = createClient(InsightsService, transport);

export function insightBucket(
  step: InsightStep | undefined,
  fallback: Bucket,
): Bucket {
  switch (step) {
    case InsightStep.YEAR:
      return "year";
    case InsightStep.MONTH:
      return "month";
    case InsightStep.DAY:
    case InsightStep.WEEK:
      return "day";
    default:
      return fallback;
  }
}

const currentOwner = () =>
  queryClient.getQueryData<SessionUser | null>(sessionKey)?.id;
let owner = currentOwner();

queryClient.getQueryCache().subscribe(({ query }) => {
  if (query.queryKey[0] !== sessionKey[0]) return;
  const previous = owner;
  owner = currentOwner();
  if (previous && previous !== owner) {
    const queryKey = [...insightsKey, previous];
    void queryClient.cancelQueries({ queryKey });
    queryClient.removeQueries({ queryKey });
  }
});

export function useInsights(defaultPeriod = "year") {
  const context = useStatistics(defaultPeriod, RankingMetric.LISTENS, true);
  const { data: preferences } = useAccountPreferences();
  const rankingMetric = computed(() =>
    preferences.value?.preferences?.metric === "duration"
      ? RankingMetric.DURATION
      : RankingMetric.LISTENS,
  );
  const step = computed(() => {
    const [start, end] = context.requestBounds.value;
    if (start === undefined || end === undefined) return InsightStep.YEAR;
    const days = (end - start) / 86_400_000;
    if (days <= 35) return InsightStep.DAY;
    if (days <= 120) return InsightStep.WEEK;
    return days <= 4 * 366 ? InsightStep.MONTH : InsightStep.YEAR;
  });
  const bucket = computed<Bucket>(() =>
    step.value === InsightStep.YEAR
      ? "year"
      : step.value === InsightStep.MONTH
        ? "month"
        : "day",
  );
  return { ...context, rankingMetric, step, bucket };
}

type InsightContext = ReturnType<typeof useInsights>;

export function useInsight<T>(
  context: InsightContext,
  name: string,
  request: () => {
    key: readonly unknown[];
    fetch: (signal: AbortSignal) => Promise<T>;
  },
) {
  return useQuery(
    computed(() => {
      const { key, fetch } = request();
      return {
        queryKey: [
          ...insightsKey,
          context.user.value?.id,
          name,
          context.zone.value,
          context.weekStartsOn.value,
          context.rankingMetric.value,
          ...key,
        ],
        enabled: context.enabled.value,
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          statisticsRequest(signal, fetch(signal)),
      };
    }),
  );
}

export function usePeriodInsight<T>(
  context: InsightContext,
  name: string,
  fetch: (
    input: {
      period: ReturnType<typeof asListeningPeriod>;
      limit: number;
      step: InsightStep;
    },
    signal: AbortSignal,
  ) => Promise<T>,
) {
  const route = useRoute();
  return useInsight(context, name, () => {
    const [start, end] = context.requestBounds.value;
    const step = context.step.value;
    const limit =
      route.params.list === "sessions"
        ? 50
        : route.params.list
          ? 500
          : context.topItems.value || 10;
    return {
      key: [start, end, step, limit],
      fetch: (signal) =>
        fetch({ period: asListeningPeriod(start, end), limit, step }, signal),
    };
  });
}

// Keep legacy selector values in the URL so a ranked list can be bookmarked.
export function useSelector<T extends string>(
  key: MaybeRefOrGetter<string>,
  values: readonly T[],
  fallback: T,
) {
  const route = useRoute();
  const router = useRouter();
  return computed<T>({
    get: () =>
      values.find((value) => value === route.query[toValue(key)]) ?? fallback,
    set: (value) => {
      void router.replace({ query: { ...route.query, [toValue(key)]: value } });
    },
  });
}
