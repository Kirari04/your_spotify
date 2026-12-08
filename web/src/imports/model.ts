import { timestampDate } from "@bufbuild/protobuf/wkt";

import type { HistoryImport } from "../gen/yourspotify/v1/imports_pb";

export const formats = {
  privacy: { label: "Account data", prefix: "StreamingHistory" },
  "full-privacy": {
    label: "Extended streaming history",
    prefix: "Streaming_History_Audio",
  },
} as const;

export type Format = keyof typeof formats;

/** The import is in the queue or running, so it can be paused. */
export function isUnfinished(job: HistoryImport) {
  return ["queued", "progress", "waiting"].includes(job.status);
}

/**
 * The server runs each account's imports one at a time in upload order. A
 * queued import waits when an older import is still unfinished.
 */
export function queuedBehind(job: HistoryImport, jobs: HistoryImport[]) {
  if (job.status !== "queued") return false;
  const id = BigInt(job.id);
  return jobs.some((other) => isUnfinished(other) && BigInt(other.id) < id);
}

const progressInterval = 3_000;
const uploadingInterval = 15_000;
const budgetInterval = 60_000;
const maxTimerDelay = 2 ** 31 - 1;

export function importPollInterval(jobs: HistoryImport[], now: number) {
  let head: HistoryImport | undefined;
  let interval = Infinity;
  for (const job of jobs) {
    if (job.status === "progress") return progressInterval;
    if (job.status === "uploading") interval = uploadingInterval;
    if (isUnfinished(job) && (!head || BigInt(job.id) < BigInt(head.id)))
      head = job;
  }
  // Only the queue head can advance when no import is running.
  if (head?.status === "queued") return progressInterval;
  if (head?.status === "waiting" && head.pauseReason !== "reauth_required") {
    const deadline = head.retryAt
      ? timestampDate(head.retryAt).getTime() - now
      : progressInterval;
    // A budget increase can release a job ahead of its scheduled retry.
    const maxDelay =
      head.pauseReason === "budget_exceeded" ? budgetInterval : maxTimerDelay;
    interval = Math.min(
      interval,
      Math.max(progressInterval, deadline),
      maxDelay,
    );
  }
  return Number.isFinite(interval) ? interval : false;
}

export const maxFiles = 200;
export const maxFileBytes = 20 * 1024 * 1024;
export const maxExportBytes = 1024 * 1024 * 1024;
// Leave space for multipart framing within the server's request limit.
export const batchBytes = 32 * 1024 * 1024;
export const batchFiles = 50;

const naturalOrder = new Intl.Collator(undefined, { numeric: true });

function isHistoryFile(format: Format, name: string) {
  return (
    name.startsWith(formats[format].prefix) &&
    name.toLowerCase().endsWith(".json") &&
    // Account data keeps podcast plays in StreamingHistory_podcast_X.json.
    !(format === "privacy" && /podcast/i.test(name))
  );
}

/** Picks the matching history files of an export in name order. */
export function eligibleFiles(
  format: Format,
  selected: File[],
  includeRenamed = false,
) {
  const sorted = [...selected].sort((a, b) =>
    naturalOrder.compare(a.name, b.name),
  );
  const files = sorted.filter((file) => isHistoryFile(format, file.name));
  // Renamed exports must be selected on their own and explicitly included.
  const canIncludeRenamed =
    sorted.length > 0 &&
    sorted.every(
      ({ name }) =>
        name.toLowerCase().endsWith(".json") &&
        !/^(StreamingHistory|Streaming_History_)/i.test(name),
    );
  if (canIncludeRenamed && includeRenamed)
    return { files: sorted, skipped: [], canIncludeRenamed };
  return {
    files,
    skipped: sorted.filter((file) => !isHistoryFile(format, file.name)),
    canIncludeRenamed,
  };
}

export function validateFiles(files: File[]) {
  if (files.length > maxFiles)
    return `Choose up to ${maxFiles} files per import.`;
  const tooLarge = files.find((file) => file.size > maxFileBytes);
  if (tooLarge) return `${tooLarge.name} exceeds the 20 MB limit.`;
  if (files.reduce((total, file) => total + file.size, 0) > maxExportBytes)
    return "Choose files totaling 1 GiB or less per import.";
  return "";
}

/** Splits files into consecutive requests of bounded size. */
export function nextBatch(files: File[], start: number) {
  const batch: File[] = [];
  let bytes = 0;
  for (const file of files.slice(start)) {
    if (
      batch.length === batchFiles ||
      (batch.length && bytes + file.size > batchBytes)
    )
      break;
    batch.push(file);
    bytes += file.size;
  }
  return batch;
}
