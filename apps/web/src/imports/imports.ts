import { fromJson } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, createClient } from "@connectrpc/connect";

import { transport } from "../api";
import {
  HistoryImportSchema,
  ImportService,
  type HistoryImport,
} from "../gen/yourspotify/v1/imports_pb";

export const formats = {
  privacy: { label: "Account data", prefix: "StreamingHistory" },
  "full-privacy": {
    label: "Extended streaming history",
    prefix: "Streaming_History_Audio",
  },
} as const;

export type Format = keyof typeof formats;

export const importClient = createClient(ImportService, transport);

export function blocksUpload(job: HistoryImport) {
  return ["queued", "progress", "waiting"].includes(job.status);
}

const progressInterval = 3_000;
const budgetInterval = 60_000;
const maxTimerDelay = 2 ** 31 - 1;

export function importPollInterval(jobs: HistoryImport[], now: number) {
  let interval = Infinity;
  for (const job of jobs) {
    if (!blocksUpload(job)) continue;
    if (job.status !== "waiting") return progressInterval;
    if (job.pauseReason === "reauth_required") continue;

    const deadline = job.retryAt
      ? timestampDate(job.retryAt).getTime() - now
      : progressInterval;
    // A budget increase can release a job ahead of its scheduled retry.
    const maxDelay =
      job.pauseReason === "budget_exceeded" ? budgetInterval : maxTimerDelay;
    interval = Math.min(
      interval,
      Math.max(progressInterval, deadline),
      maxDelay,
    );
  }
  return Number.isFinite(interval) ? interval : false;
}

export function importFailureMessage(reason: string) {
  switch (reason) {
    case "missing_legacy_uploads":
      return "This import needs its original Spotify export files. Upload the complete export again to start a new import.";
    case "invalid_upload":
      return "The uploaded files could not be read as the selected Spotify export format. Check the files and upload them again.";
    case "spotify_request":
      return "Spotify rejected a request while processing this import.";
    case "temporary_failure":
      return "The import reached its automatic retry limit after repeated temporary errors.";
    case "storage_failure":
      return "The server could not save the import. Contact your administrator if this keeps happening.";
    default:
      return "";
  }
}

export function validateFiles(files: File[]) {
  if (files.length > 50) return "Choose up to 50 files per import.";
  const tooLarge = files.find((file) => file.size > 20 * 1024 * 1024);
  if (tooLarge) return `${tooLarge.name} exceeds the 20 MB limit.`;
  return "";
}

export class UploadError extends Error {}

export async function uploadImport(format: Format, files: File[]) {
  const body = new FormData();
  for (const file of files) body.append("imports", file);

  const response = await fetch(`/api/history-import/upload?format=${format}`, {
    method: "POST",
    credentials: "same-origin",
    body,
  });
  if (response.status === 401)
    throw new ConnectError("Session expired", Code.Unauthenticated);
  if (response.status === 409)
    throw new UploadError(
      "An import or upload is already active for your account. Wait for it to finish, or pause an active import.",
    );
  if (response.status === 429)
    throw new UploadError(
      "The server is handling too many uploads. Try again in a moment.",
    );
  if (response.status === 507)
    throw new UploadError(
      "History import storage is full. Clear an unneeded import or ask your administrator for help, then try again.",
    );
  if (response.status === 413)
    throw new UploadError("Choose up to 50 files, each 20 MB or smaller.");
  if (response.status === 400 || response.status === 422)
    throw new UploadError(
      "The files could not be read. Check the selected export format and files.",
    );
  if (!response.ok)
    throw new UploadError("Could not upload the files. Try again.");

  const job = fromJson(HistoryImportSchema, await response.json());
  if (!job.id) throw new Error("Missing history import ID");
  return job;
}
