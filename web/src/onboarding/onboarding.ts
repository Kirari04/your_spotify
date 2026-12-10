import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { createClient } from "@connectrpc/connect";
import { computed, ref } from "vue";

import { queryClient, transport } from "../api";
import {
  AccountService,
  OnboardingSchema,
  OnboardingStep,
  type Onboarding,
} from "../gen/yourspotify/v1/account_pb";
import { useAccountMutation, useAccountQuery } from "../settings/account";
import type { OnboardingState } from "./model";

export * from "./model";
export { OnboardingStep };

const client = createClient(AccountService, transport);

// Under the account key, so they are dropped when the signed-in account changes.
export const onboardingKey = (id: string) => ["account", id, "onboarding"];

export function useOnboarding() {
  return useAccountQuery(onboardingKey, async (signal) => {
    const { onboarding } = await client.getOnboarding({}, { signal });
    return onboarding ?? create(OnboardingSchema);
  });
}

export function onboardingState(
  data: Onboarding | undefined,
): OnboardingState | undefined {
  if (!data) return;
  const ready = data.historyReady;
  return {
    gettingStartedPending: data.gettingStartedPending,
    statsHintPending: data.statsHintPending,
    historyReadyPending: data.historyReadyPending,
    historyReady: ready
      ? {
          addedPlays: ready.addedPlays,
          oldestPlay: ready.oldestPlay
            ? timestampDate(ready.oldestPlay)
            : undefined,
          finishedAt: ready.finishedAt
            ? timestampDate(ready.finishedAt)
            : undefined,
        }
      : undefined,
  };
}

/**
 * Records that an automatic prompt closed. Replays never call this. The step
 * is hidden at once, and the account's progress is read again afterwards so
 * neither an older read nor this reply hides a newer import result.
 */
export function useFinishStep() {
  return useAccountMutation(async (step: OnboardingStep, id, signal) => {
    const key = onboardingKey(id);
    await queryClient.cancelQueries({ queryKey: key });
    signal.throwIfAborted();
    queryClient.setQueryData<Onboarding>(
      key,
      (data) => data && withoutStep(data, step),
    );
    try {
      await client.finishOnboardingStep({ step }, { signal });
    } finally {
      // Settle only once the refreshed progress is in.
      if (!signal.aborted)
        await queryClient.invalidateQueries({ queryKey: key }).catch(() => {});
    }
  });
}

function withoutStep(data: Onboarding, step: OnboardingStep): Onboarding {
  switch (step) {
    case OnboardingStep.GETTING_STARTED:
      return { ...data, gettingStartedPending: false };
    case OnboardingStep.STATS_HINT:
      return { ...data, statsHintPending: false };
    case OnboardingStep.HISTORY_READY:
      return { ...data, historyReadyPending: false };
    default:
      return data;
  }
}

export function refreshOnboarding(id: string) {
  return queryClient.invalidateQueries({ queryKey: onboardingKey(id) });
}

/**
 * A replay requested from Settings. It shows the same screens without
 * changing the account's automatic progress.
 */
export const replay = ref<"getting-started" | "history-ready">();

/** The short stats tour after the welcome, on the Overview page. */
export const tourStep = ref<number>();
export const touring = computed(() => tourStep.value !== undefined);

export function startTour() {
  tourStep.value = 0;
}

export function endTour() {
  tourStep.value = undefined;
}
