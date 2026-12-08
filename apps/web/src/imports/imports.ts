import { fromJson } from "@bufbuild/protobuf";
import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";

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

export const importClient = createClient(
  ImportService,
  createConnectTransport({ baseUrl: `${window.location.origin}/api` }),
);

export function blocksUpload(job: HistoryImport) {
  return ["queued", "progress", "waiting"].includes(job.status);
}

export function shouldPoll(job: HistoryImport) {
  return blocksUpload(job) && job.pauseReason !== "reauth_required";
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
      "An import is already active. Pause it or wait for it to finish before uploading.",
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
