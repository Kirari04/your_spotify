import type { SpotifyUsageBudget } from "../gen/yourspotify/v1/maintenance_pb";

export type BudgetField = "spotifyHourlyBudget" | "spotifyDailyBudget";

// Minimums and defaults match internal/spotify/usage.go.
export const budgetLimits = [
  {
    key: "spotifyHourlyBudget",
    label: "Requests per rolling hour",
    minimum: 50,
    fallback: 300,
    help: "Spreads background work across the day instead of sending it in bursts.",
  },
  {
    key: "spotifyDailyBudget",
    label: "Requests per day",
    minimum: 500,
    fallback: 4500,
    help: "Caps the total over the last 24 hours.",
  },
] as const satisfies readonly {
  key: BudgetField;
  label: string;
  minimum: number;
  fallback: number;
  help: string;
}[];

/** Names the local limit that paused background requests, if any. */
export function localPause(budget?: SpotifyUsageBudget) {
  if (!budget?.resumesAt) return;
  return budget.pausedBy === "hourly" ? "hourly" : "daily";
}
