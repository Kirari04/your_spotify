import { expect, test, type Page } from "@playwright/test";

type Job = {
  id: string;
  status: string;
  format: string;
  position: string;
  total?: string;
  createdAt: string;
  pauseReason?: string;
  retryAt?: string;
  failureReason?: string;
};

const oneJob: Job = {
  id: "1",
  status: "progress",
  format: "privacy",
  position: "4",
  total: "12",
  createdAt: "2026-10-10T10:00:00Z",
};

const accountFile = {
  name: "StreamingHistory_music_0.json",
  mimeType: "application/json",
  buffer: Buffer.from(
    JSON.stringify([
      {
        endTime: "2026-10-05 13:15",
        trackName: "Fixture Track",
        artistName: "Fixture Artist",
        msPlayed: 60_000,
      },
    ]),
  ),
};
const extendedFile = {
  name: "Streaming_History_Audio_2026_0.json",
  mimeType: "application/json",
  buffer: Buffer.from(
    JSON.stringify([
      {
        ts: "2026-10-05T13:15:00Z",
        ms_played: 60_000,
        spotify_track_uri: "spotify:track:fixture",
        master_metadata_track_name: "Fixture Track",
        master_metadata_album_artist_name: "Fixture Artist",
      },
    ]),
  ),
};

async function fixture(page: Page, initialJobs: Job[] = []) {
  const state = {
    jobs: initialJobs,
    counts: { lists: 0 },
    signedIn: true,
    uploadFailure: 0,
    actionConflict: false,
    failList: false,
    uploads: [] as { format: string | null; body: string; cookie?: string }[],
    actions: [] as { method: string; id: string }[],
    uploadGate: undefined as Promise<void> | undefined,
  };
  await page
    .context()
    .addCookies([
      {
        name: "test-session",
        value: "fixture",
        domain: "127.0.0.1",
        path: "/",
      },
    ]);
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const method = url.pathname.split("/").at(-1);
    if (method === "GetSession") {
      return route.fulfill({
        json: state.signedIn
          ? {
              user: {
                id: "fixture",
                displayName: "Fixture",
                timezone: "UTC",
                dateFormat: "en-GB",
              },
            }
          : {},
      });
    }
    if (method === "GetPreferences")
      return route.fulfill({ json: { preferences: {} } });
    if (method === "ListImports") {
      state.counts.lists++;
      if (state.failList)
        return route.fulfill({ status: 500, json: { code: "internal" } });
      return route.fulfill({ json: { imports: state.jobs } });
    }
    if (url.pathname === "/api/history-import/upload") {
      const format = url.searchParams.get("format");
      state.uploads.push({
        format,
        body: request.postData() ?? "",
        cookie: (await request.allHeaders()).cookie,
      });
      await state.uploadGate;
      if (state.uploadFailure)
        return route.fulfill({ status: state.uploadFailure });
      const job = {
        ...oneJob,
        status: "queued",
        format: format ?? "",
        position: "0",
        total: undefined,
      };
      state.jobs.unshift(job);
      return route.fulfill({ status: 201, json: job });
    }
    if (
      method === "PauseImport" ||
      method === "RetryImport" ||
      method === "DeleteImport"
    ) {
      const { id } = request.postDataJSON();
      state.actions.push({ method, id });
      if (state.actionConflict)
        return route.fulfill({ status: 409, json: { code: "aborted" } });
      const job = state.jobs.find((entry) => entry.id === id);
      if (!job)
        return route.fulfill({ status: 404, json: { code: "not_found" } });
      job.pauseReason = undefined;
      job.retryAt = undefined;
      if (method === "DeleteImport") {
        job.status = "failure-removed";
        return route.fulfill({ json: {} });
      }
      job.status = method === "PauseImport" ? "paused" : "progress";
      return route.fulfill({ json: { job } });
    }
    return route.fulfill({ status: 404 });
  });
  return state;
}

for (const [label, format, file] of [
  ["Account data", "privacy", accountFile],
  ["Extended streaming history", "full-privacy", extendedFile],
] as const) {
  test(`uploads ${label} as repeated multipart fields with the session cookie`, async ({
    page,
  }) => {
    const state = await fixture(page);
    let finishUpload!: () => void;
    state.uploadGate = new Promise<void>((resolve) => {
      finishUpload = resolve;
    });
    await page.goto("/settings/imports");
    const picker = page.getByLabel("Spotify JSON files");
    await expect(picker).toBeVisible();
    await page.getByRole("radio", { name: label, exact: true }).check();
    await picker.setInputFiles([
      file,
      { ...file, name: file.name.replace("0.json", "1.json") },
    ]);
    await page.getByText("2 files selected", { exact: true }).click();
    await expect(page.getByText(file.name, { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Upload files" }).click();
    await expect(page.getByText("Uploading files…")).toHaveAttribute(
      "role",
      "status",
    );
    finishUpload();
    await expect(
      page.getByText("Upload received.", { exact: false }),
    ).toBeVisible();
    await expect(page.getByText("Queued", { exact: true })).toBeVisible();
    await expect(picker).toBeDisabled();
    expect(state.uploads).toHaveLength(1);
    const [upload] = state.uploads;
    expect(upload.cookie).toContain("test-session=fixture");
    expect(upload.format).toBe(format);
    expect(upload.body.match(/name="imports"/g)).toHaveLength(2);
    expect(upload.body).toContain(`filename="${file.name}"`);
    expect(upload.body).toContain(file.buffer.toString());
  });
}

test("validates the file count and size and retains files after upload failure on a phone", async ({
  page,
}) => {
  const state = await fixture(page);
  state.uploadFailure = 413;
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/settings/imports");
  const picker = page.getByLabel("Spotify JSON files");
  const upload = page.getByRole("button", { name: "Upload files" });
  await expect(page.getByText("No imports yet.")).toBeVisible();
  await expect(upload).toBeDisabled();
  await picker.setInputFiles(
    Array.from({ length: 51 }, (_, index) => ({
      ...accountFile,
      name: `StreamingHistory_music_${index}.json`,
    })),
  );
  await expect(page.getByRole("alert")).toHaveText(
    "Choose up to 50 files per import.",
  );
  await expect(upload).toBeDisabled();
  await picker.evaluate((input: HTMLInputElement) => {
    const transfer = new DataTransfer();
    transfer.items.add(
      new File(
        [new Uint8Array(20 * 1024 * 1024 + 1)],
        "StreamingHistory_large.json",
      ),
    );
    input.files = transfer.files;
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await expect(page.getByRole("alert")).toHaveText(
    "StreamingHistory_large.json exceeds the 20 MB limit.",
  );
  await expect(upload).toBeDisabled();
  expect(state.uploads).toHaveLength(0);

  await picker.setInputFiles(accountFile);
  await upload.click();
  await expect(page.getByRole("alert")).toHaveText(
    "Choose up to 50 files, each 20 MB or smaller.",
  );
  await expect(page.getByText("1 file selected")).toBeVisible();
  await expect(upload).toBeEnabled();
  await page.getByRole("radio", { name: "Extended streaming history" }).check();
  await expect(upload).toBeDisabled();
  await expect(page.getByText("1 file selected")).toHaveCount(0);
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBe(390);
});

test("polls active jobs, waits for a scheduled retry, and stops at sign-in wait", async ({
  page,
}) => {
  await page.clock.install({ time: new Date("2026-12-08T23:59:30Z") });
  const state = await fixture(page, [{ ...oneJob, status: "queued" }]);
  await page.goto("/settings/imports");
  await expect(page.getByText("Queued", { exact: true })).toBeVisible();
  state.jobs[0].status = "progress";
  state.jobs[0].position = "7";
  await page.clock.runFor(3_100);
  await expect(page.getByText("7 of 12 entries")).toBeVisible();
  await expect(page.getByRole("progressbar")).toBeVisible();

  Object.assign(state.jobs[0], {
    status: "waiting",
    pauseReason: "rate_limited",
    retryAt: "2026-12-09T00:00:00Z",
  });
  await page.clock.runFor(3_100);
  await expect(
    page.getByText("Waiting for Spotify", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("Scheduled to retry on", { exact: false }),
  ).toContainText("9 Dec 2026");

  const waitingLists = state.counts.lists;
  Object.assign(state.jobs[0], {
    pauseReason: "reauth_required",
    retryAt: undefined,
  });
  await page.clock.runFor(15_000);
  expect(state.counts.lists).toBe(waitingLists);
  await page.clock.runFor(10_000);
  await expect(page.getByText("Waiting for Spotify sign-in")).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Log in again with Spotify" }),
  ).toHaveAttribute("href", "/oauth/spotify");
  const lists = state.counts.lists;
  await page.clock.runFor(9_000);
  expect(state.counts.lists).toBe(lists);
});

test("pauses, resumes, and confirms clearing an import", async ({ page }) => {
  await page.clock.install();
  const state = await fixture(page, [{ ...oneJob }]);
  await page.goto("/settings/imports");
  await page.getByRole("button", { name: "Pause" }).click();
  await expect(page.getByText("Paused", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Resume" })).toBeEnabled();
  await expect.poll(() => state.counts.lists).toBe(2);
  await page.clock.runFor(7_000);
  expect(state.counts.lists).toBe(2);
  await page.getByRole("button", { name: "Resume" }).click();
  await expect(page.getByText("In progress", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Pause" }).click();
  await page.getByRole("button", { name: "Clear", exact: true }).click();
  const dialog = page.getByRole("alertdialog", { name: "Clear this import?" });
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);
  await page.getByRole("button", { name: "Clear", exact: true }).click();
  await dialog.getByRole("button", { name: "Clear import" }).click();
  await expect(page.getByText("Cleared", { exact: true })).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Import history", exact: true }),
  ).toBeFocused();
  expect(state.actions).toStrictEqual([
    { method: "PauseImport", id: "1" },
    { method: "RetryImport", id: "1" },
    { method: "PauseImport", id: "1" },
    { method: "DeleteImport", id: "1" },
  ]);
});

test("recovers from a list error and lets a failed job retry", async ({
  page,
}) => {
  const state = await fixture(page, [{ ...oneJob, status: "failure" }]);
  state.failList = true;
  await page.goto("/settings/imports");
  await expect(page.getByRole("alert")).toContainText(
    "Could not load import history.",
  );
  state.failList = false;
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByText("Failed", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(page.getByText("In progress", { exact: true })).toBeVisible();
});

test("a migrated incomplete export can be cleared or reuploaded", async ({
  page,
}) => {
  const state = await fixture(page, [
    { ...oneJob, status: "paused", failureReason: "missing_legacy_uploads" },
  ]);
  await page.goto("/settings/imports");
  await expect(page.getByText("Upload unavailable")).toBeVisible();
  await expect(
    page.getByText(/needs its original Spotify export files/),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "Resume" })).toHaveCount(0);
  await page.getByRole("button", { name: "Clear", exact: true }).click();
  await page.getByRole("button", { name: "Clear import" }).click();
  await expect(page.getByText("Cleared", { exact: true })).toBeVisible();
  expect(state.actions).toEqual([{ method: "DeleteImport", id: oneJob.id }]);
});
