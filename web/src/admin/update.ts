import type { GetUpdateStatusResponse } from "../gen/yourspotify/v1/maintenance_pb";

/** Reads a stable "major.minor.patch" version, with or without a "v". */
export function parseVersion(value: string) {
  const match = /^v?(\d+)\.(\d+)\.(\d+)$/.exec(value.trim());
  return match ? match.slice(1).map(Number) : undefined;
}

/** True when `latest` is a later stable release than `current`. */
export function isNewerVersion(latest: string, current: string) {
  const next = parseVersion(latest);
  const running = parseVersion(current);
  if (!next || !running) return false;
  for (let i = 0; i < next.length; i++) {
    if (next[i] !== running[i]) return next[i] > running[i];
  }
  return false;
}

export type UpdateState =
  | { kind: "off" | "pending" | "failed" | "current" }
  | { kind: "available"; version: string; url: string };

/** Compares the newest published release with the running build. */
export function updateState(
  status: GetUpdateStatusResponse | undefined,
  current: string,
): UpdateState | undefined {
  if (!status) return;
  if (!status.enabled) return { kind: "off" };
  if (status.latestVersion && isNewerVersion(status.latestVersion, current))
    return {
      kind: "available",
      version: status.latestVersion,
      url: status.releaseUrl,
    };
  if (status.failedAt) return { kind: "failed" };
  if (!status.checkedAt) return { kind: "pending" };
  return { kind: "current" };
}

/** Short wording for the version figure on the admin overview. */
export function updateNote(state: UpdateState | undefined) {
  switch (state?.kind) {
    case "available":
      return `${state.version} available`;
    case "current":
      return "Up to date";
    case "pending":
      return "Checking for updates";
    case "failed":
      return "Could not check for updates";
    case "off":
      return "Update check off";
    default:
      return undefined;
  }
}

/** The docs page that explains how to update a Docker Compose install. */
export const updateGuideUrl =
  "https://kirari04.github.io/your_spotify/backup.html#update-with-docker-compose";

/** A dismissed update popup comes back after a day until the update is done. */
export const remindAfterMs = 86_400_000;

/** Browser storage key for dismissing the popup for one release. */
export const reminderKey = (userId: string, version: string) =>
  `update-reminder:${userId}:${version}`;

/** True while a dismissal saved at `stored` still hides the popup. */
export function reminderSnoozed(stored: string | null, now: number) {
  const at = Number(stored);
  return Number.isFinite(at) && at > 0 && now - at < remindAfterMs;
}
