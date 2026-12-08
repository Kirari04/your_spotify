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

export const maxFiles = 200;
export const maxFileBytes = 20 * 1024 * 1024;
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

/**
 * Picks the streaming history files of an export in name order. If none of
 * the names match, all files are kept so renamed exports still upload.
 */
export function eligibleFiles(format: Format, selected: File[]) {
  const sorted = [...selected].sort((a, b) =>
    naturalOrder.compare(a.name, b.name),
  );
  const files = sorted.filter((file) => isHistoryFile(format, file.name));
  if (!files.length) return { files: sorted, skipped: [] as File[] };
  return {
    files,
    skipped: sorted.filter((file) => !isHistoryFile(format, file.name)),
  };
}

export function validateFiles(files: File[]) {
  if (files.length > maxFiles)
    return `Choose up to ${maxFiles} files per import.`;
  const tooLarge = files.find((file) => file.size > maxFileBytes);
  if (tooLarge) return `${tooLarge.name} exceeds the 20 MB limit.`;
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
