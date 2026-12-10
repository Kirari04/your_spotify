import { fromJson } from "@bufbuild/protobuf";
import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { sha256 } from "@noble/hashes/sha2.js";
import { bytesToHex } from "@noble/hashes/utils.js";
import { DetailedError, Upload } from "tus-js-client";

import { transport } from "../api";
import {
  HistoryImportSchema,
  ImportService,
  type HistoryImport,
} from "../gen/yourspotify/v1/imports_pb";
import type { Format } from "./model";

export * from "./model";

export const importClient = createClient(ImportService, transport);

export function importFailureMessage(reason: string) {
  switch (reason) {
    case "missing_legacy_uploads":
      return "This import needs its original Spotify export files. Upload the complete export again to start a new import.";
    case "upload_incomplete":
      return "The upload stopped before all files arrived, so its files were discarded after a day. Upload the export again.";
    case "invalid_upload":
      return "The uploaded files could not be read as the selected Spotify export format. Check the files and upload them again.";
    case "planning_limit":
      return "This export is too large to compare with your listening history in one import. Upload smaller groups of history files.";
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

const uploadPath = "/api/history-import/upload";
const retryDelays = [1_000, 3_000, 8_000];
const chunkSizes = [512, 128, 32, 8].map((size) => size * 1024);

type UploadResume = { storageKey: string; key: string; chunkIndex: number };

export type UploadSession = {
  viewerId: string;
  format: Format;
  files: File[];
  resume?: UploadResume;
  importId?: string;
  progress: UploadProgress;
};

export type UploadProgress = { files: number; bytes: number };

const emptyProgress: UploadProgress = { files: 0, bytes: 0 };
const resumeLifetime = 7 * 24 * 60 * 60 * 1_000;

function storedUpload(storageKey: string) {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) ?? "null");
    if (
      saved &&
      /^[a-f0-9]{32}$/.test(saved.key) &&
      Number.isInteger(saved.chunkIndex) &&
      saved.chunkIndex >= 0 &&
      saved.chunkIndex < chunkSizes.length &&
      Date.now() - saved.updatedAt < resumeLifetime
    ) {
      return { key: String(saved.key), chunkIndex: Number(saved.chunkIndex) };
    }
  } catch {
    // Uploads still resume in memory if browser storage is unavailable.
  }
}

function rememberUpload({ storageKey, key, chunkIndex }: UploadResume) {
  try {
    localStorage.setItem(
      storageKey,
      JSON.stringify({ key, chunkIndex, updatedAt: Date.now() }),
    );
  } catch {
    // Uploads still resume in memory if browser storage is unavailable.
  }
}

export function forgetUpload(session: UploadSession) {
  const resume = session.resume;
  if (!resume || storedUpload(resume.storageKey)?.key !== resume.key) return;
  try {
    localStorage.removeItem(resume.storageKey);
  } catch {
    // Browser storage may be unavailable.
  }
}

export function newUploadSession(
  viewerId: string,
  format: Format,
  files: File[],
): UploadSession {
  return { viewerId, format, files, progress: emptyProgress };
}

function newUploadKey() {
  return bytesToHex(crypto.getRandomValues(new Uint8Array(16)));
}

/** Recognize the original bytes even when someone extracts the export again. */
async function prepareUpload(
  session: UploadSession,
  manifest: string,
  signal: AbortSignal,
) {
  const hash = sha256.create().update(new TextEncoder().encode(manifest));
  const readSize = 1 << 20;
  for (const file of session.files) {
    for (let offset = 0; offset < file.size; offset += readSize) {
      signal.throwIfAborted();
      const chunk = await file.slice(offset, offset + readSize).arrayBuffer();
      hash.update(new Uint8Array(chunk));
    }
  }
  signal.throwIfAborted();

  const prefix = `yourspotify.import-upload.${session.viewerId}.`;
  const storageKey = prefix + bytesToHex(hash.digest());
  try {
    for (let i = localStorage.length - 1; i >= 0; i--) {
      const key = localStorage.key(i);
      if (key?.startsWith(prefix) && !storedUpload(key))
        localStorage.removeItem(key);
    }
  } catch {
    // Expired records do not prevent an upload if browser storage is unavailable.
  }
  const saved = storedUpload(storageKey);
  return {
    storageKey,
    key: saved?.key ?? newUploadKey(),
    chunkIndex: saved?.chunkIndex ?? 0,
  };
}

function uploadError(status: number, chunk = false) {
  if (status === 401)
    return new ConnectError("Session expired", Code.Unauthenticated);
  if (status === 409)
    return new UploadError(
      chunk
        ? "The upload changed while sending a chunk. Resume the upload to continue."
        : "You have an unfinished upload. Clear it in import history, then try again.",
    );
  if (status === 404)
    return new UploadError(
      "This upload is no longer available. You can start it again.",
      true,
    );
  if (status === 507)
    return new UploadError(
      "History import storage is full. Clear an unneeded import or ask your administrator for help, then try again.",
    );
  if (status === 413)
    return new UploadError(
      chunk
        ? "The server or proxy rejected even the smallest upload chunk. Ask your administrator to check the request size limit."
        : "The server or proxy rejected the upload request. Check that the selected files total 1 GiB or less.",
    );
  if (status === 400)
    return new UploadError(
      "The files could not be read. Check the selected export format and files.",
    );
  if (status === 0)
    return new UploadError(
      "The connection was interrupted. Resume the upload to continue.",
    );
  return new UploadError("Could not upload the files. Try again.");
}

const retryable = (status: number) =>
  [0, 408, 429, 500, 502, 503, 504].includes(status);

async function requestJob(
  url: string,
  options: RequestInit & { signal: AbortSignal },
) {
  for (let attempt = 0; ; attempt++) {
    options.signal.throwIfAborted();
    let response: Response | undefined;
    try {
      response = await fetch(url, { credentials: "same-origin", ...options });
    } catch {
      options.signal.throwIfAborted();
    }
    const status = response?.status ?? 0;
    if (response?.ok) {
      const job = fromJson(HistoryImportSchema, await response.json());
      if (!job.id) throw new Error("Missing history import ID");
      if (
        job.status === "failure-removed" &&
        job.failureReason !== "invalid_upload" &&
        job.failureReason !== "planning_limit"
      )
        throw uploadError(404);
      return job;
    }
    if (!retryable(status) || attempt === retryDelays.length) {
      throw uploadError(status);
    }
    await new Promise((resolve) => setTimeout(resolve, retryDelays[attempt]));
  }
}

function tusFile(
  url: string,
  file: File,
  resume: UploadResume,
  signal: AbortSignal,
  onProgress: (offset: number) => void,
) {
  signal.throwIfAborted();
  return new Promise<number>((resolve) => {
    const onAbort = () => {
      void upload.abort().catch(() => undefined);
      resolve(0);
    };
    const finish = (status: number) => {
      signal.removeEventListener("abort", onAbort);
      resolve(status);
    };
    const upload = new Upload(file, {
      uploadUrl: url,
      headers: { "Idempotency-Key": resume.key },
      chunkSize: chunkSizes[resume.chunkIndex],
      storeFingerprintForResuming: false,
      retryDelays,
      onShouldRetry: (error) => {
        const status = error.originalResponse?.getStatus() ?? 0;
        return status === 409 || retryable(status);
      },
      onAfterResponse: (_request, response) => {
        if (
          signal.aborted ||
          (response.getStatus() !== 200 && response.getStatus() !== 204)
        )
          return;
        const offset = Number.parseInt(
          response.getHeader("Upload-Offset") ?? "",
          10,
        );
        if (offset >= 0 && offset <= file.size) onProgress(offset);
      },
      onSuccess: () => finish(204),
      onError: (error) =>
        finish(
          error instanceof DetailedError
            ? (error.originalResponse?.getStatus() ?? 0)
            : 0,
        ),
    });
    signal.addEventListener("abort", onAbort, { once: true });
    upload.start();
  });
}

export async function continueUpload(
  session: UploadSession,
  signal: AbortSignal,
  onJob: (job: HistoryImport) => void,
) {
  const manifest = JSON.stringify({
    format: session.format,
    files: session.files.map((file) => file.size),
  });
  const resume = (session.resume ??= await prepareUpload(
    session,
    manifest,
    signal,
  ));
  const start = () => {
    rememberUpload(resume);
    return requestJob(uploadPath, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Idempotency-Key": resume.key,
      },
      body: manifest,
      signal,
    });
  };
  let job: HistoryImport;
  try {
    job = await start();
  } catch (error) {
    if (!(error instanceof UploadError && error.restart)) throw error;
    // The previously saved upload was cleared or expired.
    resume.key = newUploadKey();
    session.importId = undefined;
    session.progress = emptyProgress;
    job = await start();
  }
  signal.throwIfAborted();
  session.importId = job.id;
  onJob(job);
  if (job.status !== "uploading") return job;

  const report = (files: number, bytes: number) => {
    session.progress = { files, bytes };
  };
  let bytes = session.files
    .slice(0, job.files)
    .reduce((sum, file) => sum + file.size, 0);
  report(job.files, bytes);
  for (let index = job.files; index < session.files.length; index++) {
    const file = session.files[index];
    const url = `${uploadPath}/tus/${job.id}/${index}`;
    for (;;) {
      const status = await tusFile(url, file, resume, signal, (offset) =>
        report(index, bytes + offset),
      );
      signal.throwIfAborted();
      if (status === 204) break;
      if (status !== 413 || resume.chunkIndex === chunkSizes.length - 1) {
        throw uploadError(status, true);
      }
      resume.chunkIndex++;
      rememberUpload(resume);
    }
    bytes += file.size;
    report(index + 1, bytes);
    if (index + 1 < session.files.length) onJob({ ...job, files: index + 1 });
  }
  return requestJob(`${uploadPath}?import=${job.id}`, { signal });
}
