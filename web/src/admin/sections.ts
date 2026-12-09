import type { LocationQuery } from "vue-router";

/** The personal Settings tabs. Each holds only the viewer's own settings. */
export const settingsSections = [
  {
    id: "account",
    label: "Account",
    description: "Your name, theme, Spotify connection and share link.",
  },
  {
    id: "statistics",
    label: "Statistics",
    description:
      "How your listens are dated, counted and shown, and what you have hidden.",
  },
  {
    id: "imports",
    label: "Imports",
    description: "Bring in your listening history from a Spotify export.",
  },
] as const;
export type SettingsSection = (typeof settingsSections)[number]["id"];

/** The admin panel sections, each with its own URL under /admin. */
export const adminSections = [
  {
    id: "overview",
    label: "Overview",
    description: "The health of this instance at a glance.",
  },
  {
    id: "users",
    label: "Users",
    description: "Accounts on this instance, their roles, and who can join.",
  },
  {
    id: "spotify",
    label: "Spotify & limits",
    description:
      "Requests this instance sends to Spotify, its request limits, and blocks.",
  },
  {
    id: "data",
    label: "Data & maintenance",
    description:
      "Background work that changes the shared library, imports and backups.",
  },
  {
    id: "features",
    label: "Features",
    description: "Switches that apply to every account on this instance.",
  },
] as const;
export type AdminSection = (typeof adminSections)[number]["id"];

export type SettingHome =
  | { scope: "personal"; section: SettingsSection }
  | { scope: "admin"; section: AdminSection };

/**
 * Where each setting lives. Personal settings change only the viewer's own
 * account; admin settings affect other accounts or the whole instance.
 * Most keys are the element IDs the settings had in the old Settings page,
 * so old links with an anchor land on the right section.
 */
export const settingHomes = {
  "account-details": { scope: "personal", section: "account" },
  appearance: { scope: "personal", section: "account" },
  "spotify-connection": { scope: "personal", section: "account" },
  "share-link": { scope: "personal", section: "account" },
  timezone: { scope: "personal", section: "statistics" },
  dates: { scope: "personal", section: "statistics" },
  measurement: { scope: "personal", section: "statistics" },
  "statistics-display": { scope: "personal", section: "statistics" },
  "removed-listens": { scope: "personal", section: "statistics" },
  blacklist: { scope: "personal", section: "statistics" },
  imports: { scope: "personal", section: "imports" },
  accounts: { scope: "admin", section: "users" },
  allowRegistrations: { scope: "admin", section: "features" },
  allowAffinity: { scope: "admin", section: "features" },
  "merge-duplicates": { scope: "admin", section: "data" },
  "usage-verdict": { scope: "admin", section: "spotify" },
  "budget-usage": { scope: "admin", section: "spotify" },
  "request-limits": { scope: "admin", section: "spotify" },
  "usage-requests": { scope: "admin", section: "spotify" },
  "usage-sources": { scope: "admin", section: "spotify" },
  "recent-limits": { scope: "admin", section: "spotify" },
} as const satisfies Record<string, SettingHome>;

export function settingPath(home: SettingHome) {
  return home.scope === "admin"
    ? `/admin/${home.section}`
    : `/settings/${home.section}`;
}

/** The old Settings tabs that held instance settings. */
const legacyAdminTabs: Record<string, AdminSection> = {
  admin: "overview",
  "spotify-api": "spotify",
  "spotify-usage": "spotify",
  maintenance: "data",
  users: "users",
};

/**
 * Finds the current page for a link to the old Settings page, such as
 * /settings/admin#accounts or /settings?tab=spotify-api. An anchor that names
 * a moved setting wins over the tab. Returns undefined when the link still
 * points at a personal Settings tab.
 */
export function legacySettingsTarget(
  tab: string | undefined,
  hash = "",
  query: LocationQuery = {},
): string | undefined {
  let anchor = hash.replace(/^#/, "");
  try {
    anchor = decodeURIComponent(anchor);
  } catch {
    // A malformed escape cannot name a setting.
  }
  const home =
    anchor && Object.hasOwn(settingHomes, anchor)
      ? settingHomes[anchor as keyof typeof settingHomes]
      : undefined;
  if (home?.scope === "admin") return settingPath(home);
  const requested =
    tab ?? (typeof query.tab === "string" ? query.tab : undefined);
  if (requested && Object.hasOwn(legacyAdminTabs, requested))
    return `/admin/${legacyAdminTabs[requested]}`;
  if (home) return settingPath(home);
  if (requested && settingsSections.some(({ id }) => id === requested))
    return `/settings/${requested}`;
  return undefined;
}

/** Only admins see admin navigation. Shared-statistics viewers have no user. */
export function showsAdmin(user?: { admin?: boolean } | null) {
  return user?.admin === true;
}

const importLabels: Record<string, string> = {
  uploading: "Uploading",
  queued: "Queued",
  progress: "Running",
  waiting: "Waiting",
  paused: "Paused",
  failure: "Failed",
  success: "Finished",
  "failure-removed": "Cleared",
};

/**
 * Summarizes the instance's history imports. Finished and cleared imports
 * are history, so they do not count toward the queue.
 */
export function importQueue(counts: { status: string; count: bigint }[]) {
  const rows = counts
    .filter(({ count }) => count > 0n)
    .map(({ status, count }) => ({
      status,
      label: importLabels[status] ?? status,
      count,
      done: status === "success" || status === "failure-removed",
    }));
  const active = rows
    .filter(({ done, status }) => !done && status !== "failure")
    .reduce((sum, { count }) => sum + count, 0n);
  const failed = rows.find(({ status }) => status === "failure")?.count ?? 0n;
  return { rows, active, failed };
}

const lookupLabels: Record<string, string> = {
  "not-started": "Not started",
  running: "Running",
  paused: "Paused",
  budget: "Waiting for the request limits",
  "rate-limited": "Waiting for Spotify",
  reauth: "Needs a Spotify sign-in",
  "user-missing": "Needs an admin account",
  retry: "Retrying after an error",
};

/** A short label for the duplicate lookup state. */
export function lookupLabel(state: string, remaining: bigint) {
  if (state in lookupLabels) return lookupLabels[state];
  return remaining ? "Idle" : "Up to date";
}

/** Formats a byte count with binary units, such as 393 MB. */
export function formatBytes(bytes: bigint | number, locale?: string) {
  let value = Number(bytes);
  const units = ["bytes", "KB", "MB", "GB", "TB"];
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  const digits = unit === 0 || value >= 100 ? 0 : 1;
  return `${value.toLocaleString(locale, { maximumFractionDigits: digits })} ${units[unit]}`;
}

/** The share of a limit used, from 0 to 100. */
export function usedPercent(used = 0n, limit = 0n) {
  return limit ? Math.min((100 * Number(used)) / Number(limit), 100) : 0;
}
