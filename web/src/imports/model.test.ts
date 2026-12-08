import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import { HistoryImportSchema } from "../gen/yourspotify/v1/imports_pb";
import {
  batchBytes,
  batchFiles,
  eligibleFiles,
  importPollInterval,
  maxFileBytes,
  nextBatch,
  queuedBehind,
  validateFiles,
} from "./model";

const file = (name: string, size = 2) =>
  new File([new Uint8Array(size)], name, { type: "application/json" });
const names = (files: File[]) => files.map((entry) => entry.name);

describe("eligibleFiles", () => {
  it("keeps account data music history in natural order", () => {
    const picked = eligibleFiles("privacy", [
      file("StreamingHistory_music_10.json"),
      file("Userdata.json"),
      file("StreamingHistory_podcast_0.json"),
      file("StreamingHistory_music_2.json"),
    ]);
    expect(names(picked.files)).toEqual([
      "StreamingHistory_music_2.json",
      "StreamingHistory_music_10.json",
    ]);
    expect(names(picked.skipped)).toEqual([
      "StreamingHistory_podcast_0.json",
      "Userdata.json",
    ]);
    // Older account data exports omit the music infix.
    const older = eligibleFiles("privacy", [
      file("StreamingHistory1.json"),
      file("StreamingHistory0.json"),
    ]);
    expect(names(older.files)).toEqual([
      "StreamingHistory0.json",
      "StreamingHistory1.json",
    ]);
  });

  it("skips video history when audio history is selected", () => {
    const extended = eligibleFiles("full-privacy", [
      file("Streaming_History_Video_2020-2024.json"),
      file("Streaming_History_Audio_2021_1.json"),
      file("ReadMeFirst_ExtendedStreamingHistory.pdf"),
    ]);
    expect(names(extended.files)).toEqual([
      "Streaming_History_Audio_2021_1.json",
    ]);
    expect(extended.skipped).toHaveLength(2);
  });

  it("keeps unrelated data out of bulk uploads when the format does not match", () => {
    const selected = [
      file("Streaming_History_Video_2020-2024.json"),
      file("StreamingHistory_podcast_0.json"),
      file("StreamingHistory_music_0.json"),
      file("Userdata.json"),
    ];
    const result = eligibleFiles("full-privacy", selected, true);
    expect(result.files).toEqual([]);
    expect(result.skipped).toHaveLength(4);
    expect(result.canIncludeRenamed).toBe(false);
  });

  it("includes a renamed export only with explicit opt-in", () => {
    const selected = [file("b.json"), file("a.json")];
    expect(eligibleFiles("full-privacy", selected).files).toEqual([]);
    const renamed = eligibleFiles("full-privacy", selected, true);
    expect(names(renamed.files)).toEqual(["a.json", "b.json"]);
    expect(renamed.canIncludeRenamed).toBe(true);
  });
});

it("polls according to the first queued or waiting job", () => {
  const waiting = create(HistoryImportSchema, {
    id: "1",
    status: "waiting",
    pauseReason: "reauth_required",
  });
  const queued = create(HistoryImportSchema, { id: "2", status: "queued" });
  const uploading = create(HistoryImportSchema, {
    id: "3",
    status: "uploading",
  });
  expect(importPollInterval([queued, waiting], 0)).toBe(false);
  expect(importPollInterval([uploading, queued, waiting], 0)).toBe(15_000);
  waiting.pauseReason = "budget_exceeded";
  waiting.retryAt = timestampFromMs(90_000);
  expect(importPollInterval([queued, waiting], 0)).toBe(60_000);
  queued.status = "progress";
  expect(importPollInterval([queued, waiting], 0)).toBe(3_000);
});

describe("validateFiles", () => {
  it("allows a whole export and keeps the per-file limit", () => {
    const files = Array.from({ length: 200 }, (_, i) => file(`${i}.json`));
    expect(validateFiles(files)).toBe("");
    expect(validateFiles([...files, file("extra.json")])).toBe(
      "Choose up to 200 files per import.",
    );
    expect(validateFiles([file("big.json", maxFileBytes + 1)])).toBe(
      "big.json exceeds the 20 MB limit.",
    );
  });
});

describe("nextBatch", () => {
  it("bounds each request by bytes and file count", () => {
    const large = Array.from({ length: 5 }, (_, i) =>
      file(`${i}.json`, maxFileBytes),
    );
    expect(nextBatch(large, 0)).toHaveLength(1);
    expect(nextBatch(large, 4)).toHaveLength(1);
    expect(nextBatch(large, 5)).toHaveLength(0);

    const medium = Array.from({ length: 4 }, (_, i) =>
      file(`${i}.json`, batchBytes / 2),
    );
    expect(names(nextBatch(medium, 1))).toEqual(["1.json", "2.json"]);

    const small = Array.from({ length: batchFiles + 3 }, (_, i) =>
      file(`${i}.json`),
    );
    expect(nextBatch(small, 0)).toHaveLength(batchFiles);
    expect(nextBatch(small, batchFiles)).toHaveLength(3);
  });
});

describe("queuedBehind", () => {
  const job = (id: string, status: string) =>
    create(HistoryImportSchema, { id, status });

  it("reports queued imports with an older unfinished import", () => {
    const jobs = [
      job("12", "queued"),
      job("10", "paused"),
      job("9", "waiting"),
      job("3", "success"),
    ];
    expect(queuedBehind(jobs[0], jobs)).toBe(true);
    expect(queuedBehind(jobs[0], [jobs[0], jobs[1], jobs[3]])).toBe(false);
    expect(queuedBehind(job("8", "progress"), jobs)).toBe(false);
  });
});
