import { fromJson } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, createClient } from "@connectrpc/connect";

import { transport } from "../api";
import {
  HistoryImportSchema,
  ImportService,
  type HistoryImport,
} from "../gen/yourspotify/v1/imports_pb";
import { isUnfinished, maxFiles, nextBatch, type Format } from "./model";

export * from "./model";

export const importClient = createClient(ImportService, transport);

const progressInterval = 3_000;
const uploadingInterval = 15_000;
const budgetInterval = 60_000;
const maxTimerDelay = 2 ** 31 - 1;

export function importPollInterval(jobs: HistoryImport[], now: number) {
  let interval = Infinity;
  for (const job of jobs) {
    // Another tab may be sending this upload.
    if (job.status === "uploading")
      interval = Math.min(interval, uploadingInterval);
    if (!isUnfinished(job)) continue;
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
    case "upload_incomplete":
      return "The upload stopped before all files arrived, so its files were discarded after a day. Upload the export again.";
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

export class UploadError extends Error {
  /** The server no longer holds this upload, so it must start over. */
  constructor(
    message: string,
    readonly restart = false,
  ) {
    super(message);
  }
}

/** One export upload. importId and sent follow the server's received files. */
export type UploadSession = {
  format: Format;
  files: File[];
  key: string;
  importId?: string;
  sent: number;
};

export type UploadProgress = { files: number; bytes: number };

export function newUploadSession(format: Format, files: File[]): UploadSession {
  const randomBytes = crypto.getRandomValues(new Uint8Array(16));
  const key = Array.from(randomBytes, (byte) =>
    byte.toString(16).padStart(2, "0"),
  ).join("");
  return { format, files, key, sent: 0 };
}

const retryDelays = [1_000, 3_000, 8_000];
const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

function sentBytes(session: UploadSession) {
  return session.files
    .slice(0, session.sent)
    .reduce((total, file) => total + file.size, 0);
}

async function readJob(response: Response) {
  const job = fromJson(HistoryImportSchema, await response.json());
  if (!job.id) throw new Error("Missing history import ID");
  return job;
}

function uploadError(status: number) {
  if (status === 401)
    return new ConnectError("Session expired", Code.Unauthenticated);
  if (status === 409)
    return new UploadError(
      "You have an unfinished upload. Clear it in import history, then try again.",
    );
  if (status === 404)
    return new UploadError(
      "This upload is no longer available. Choose the files and upload them again.",
      true,
    );
  if (status === 507)
    return new UploadError(
      "History import storage is full. Clear an unneeded import or ask your administrator for help, then try again.",
    );
  if (status === 413)
    return new UploadError(
      `Choose up to ${maxFiles} files, each 20 MB or smaller.`,
    );
  if (status === 400 || status === 422)
    return new UploadError(
      "The files could not be read. Check the selected export format and files.",
    );
  return new UploadError("Could not upload the files. Try again.");
}

const retryable = (status: number) =>
  status === 429 ||
  status === 500 ||
  status === 502 ||
  status === 503 ||
  status === 504;

async function send(url: string, batch: File[], key: string) {
  for (let attempt = 0; ; attempt++) {
    const body = new FormData();
    for (const file of batch) body.append("imports", file);
    let response: Response | undefined;
    try {
      response = await fetch(url, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Idempotency-Key": key },
        body,
      });
    } catch {
      response = undefined; // Network failure, the batch may have arrived.
    }
    if (response && !retryable(response.status)) return response;
    if (attempt === retryDelays.length) {
      if (response) return response;
      throw new UploadError(
        "The connection was interrupted. Resume the upload to continue.",
      );
    }
    await wait(retryDelays[attempt]);
  }
}

/**
 * Sends the session's remaining files in bounded batches. The server
 * reports how many files it holds, so a repeated batch after a lost response
 * continues at the right file. Returns the import once it is queued.
 */
export async function continueUpload(
  session: UploadSession,
  onProgress: (job: HistoryImport, progress: UploadProgress) => void,
) {
  const total = session.files.length;
  const totalBytes = session.files.reduce((sum, file) => sum + file.size, 0);
  for (;;) {
    const batch = nextBatch(session.files, session.sent);
    const query = session.importId
      ? `import=${session.importId}&offset=${session.sent}`
      : `format=${session.format}&files=${total}&bytes=${totalBytes}`;
    const response = await send(
      `/api/history-import/upload?${query}`,
      batch,
      session.key,
    );
    let job: HistoryImport;
    if (
      response.status === 409 &&
      response.headers.get("Content-Type")?.startsWith("application/json")
    ) {
      // The server already holds a different number of files.
      job = await readJob(response);
      if (job.status !== "uploading" && job.files !== total)
        throw new UploadError(
          "This upload was cleared before it finished. Choose the files and upload them again.",
          true,
        );
    } else if (response.ok) {
      job = await readJob(response);
    } else {
      throw uploadError(response.status);
    }
    session.importId = job.id;
    session.sent = Math.min(job.files, total);
    onProgress(job, { files: session.sent, bytes: sentBytes(session) });
    if (job.status !== "uploading") return job;
  }
}
