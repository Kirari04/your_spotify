# Import your listening history

YourSpotify starts collecting recent plays when you first sign in. To see older listens, ask Spotify for a copy of your data and upload it. Imported plays appear in **History** and count toward your statistics. YourSpotify checks for plays it already has as it imports.

## 1. Request your data from Spotify

Sign in on [Spotify's privacy page](https://www.spotify.com/account/privacy/), scroll to **Download your data**, select the data you want and confirm the request. Spotify sends you an email to confirm, and another email with a download link when the export is ready. This can take several days, and longer for extended streaming history.

| Spotify export | What it contains | Choose this when |
| --- | --- | --- |
| **Extended streaming history** | Every play since you created your account, with the exact song | You want your full history. Recommended. |
| **Account data** | Roughly the last year of plays, matched by song and artist name | You only need recent history or don't want to wait for the extended export |

Account data lacks song IDs. YourSpotify checks the title and artist against Spotify search results and skips plays when no match is clear. Extended streaming history includes song IDs, so it can distinguish recordings with the same title and artist.

You can request both. Extended streaming history covers everything in account data, so upload just one of them.

## 2. Unzip the download

Spotify sends a `.zip` file. Unzip it and look for the JSON files with your plays.

| Export | Files to upload | Files to skip |
| --- | --- | --- |
| Extended streaming history | `Streaming_History_Audio_….json` | `Streaming_History_Video_…`, PDFs and other files |
| Account data | `StreamingHistory_music_….json` | `StreamingHistory_podcast_…` and the other files |

YourSpotify skips podcast and audiobook entries it recognizes inside the uploaded history files.

## 3. Upload the files

1. In YourSpotify, open the account menu at the bottom of the sidebar. On a phone, select **More** in the bottom bar. Choose **Settings**, then open the **Imports** tab.
2. Under **Spotify export format**, select the export you downloaded.
3. Under **Spotify JSON files**, select all the JSON files in the unzipped export. YourSpotify keeps the audio history files for the selected format. You can upload up to 200 history files totaling 1 GiB.
4. Select **Upload files**.

You can start an upload while another import is running. Your browser sends each file in chunks and shows upload progress. If the connection drops, the browser retries from the last saved chunk. If retries stop, select **Resume upload**. If you closed or reloaded the page, select the same export files again in the same browser and submit the upload. An upload expires after a day without a new chunk.

If you renamed the history files, select those files on their own and confirm that they match the chosen export format.

## 4. Follow the progress

The import appears under **Import history**. Once all the files arrive, it joins the queue and shows how many entries it has worked through. You can close the browser once the upload finishes. The server continues processing and picks up where it left off after a restart.

Large exports take a while because YourSpotify looks up song details with Spotify and stays within Spotify's request limits. The status explains any wait.

If an Extended streaming history import exceeds the limit for comparing plays with your existing history, upload smaller groups of files by date.

| Status | What it means |
| --- | --- |
| **Uploading files** | Your browser is still sending the export. |
| **Queued** or **In progress** | The import is waiting its turn or running. |
| **Waiting for Spotify** or **Paused to stay within the request limits** | Spotify asked YourSpotify to slow down, or your instance reached a request limit. The import resumes automatically. |
| **Waiting for Spotify sign-in** | Spotify no longer accepts your sign-in. Reconnect Spotify when YourSpotify asks, and the import continues. |
| **Waiting to retry after a temporary error** | YourSpotify will try again automatically. |
| **Paused** | You paused it. Select **Resume** to continue. |
| **Failed** | The row explains the error. If **Retry** is available, select it to continue from the saved progress. |
| **Upload unavailable**, **Cleared** or **Failed and cleared** | The original upload is missing or has been removed. Upload the files again to start a new import. |
| **Upload expired** | The upload was incomplete and the server deleted the partial files after a day. Upload the files again. |
| **Complete** | YourSpotify finished processing the files. It skips duplicates and plays shorter than 30 seconds. |

Each account's imports run one at a time in upload order. An import waiting for Spotify holds the imports behind it. If you pause it, the next import in your queue can start. When several accounts have imports ready, the account that started one least recently goes next.

## Manage imports

- **Pause** holds an import. **Resume** or **Retry** returns it to its place in the queue and continues it from where it stopped.
- **Clear** is available for unfinished uploads and for paused, waiting and failed imports. It stops the import and deletes its uploaded files. Plays it already added stay in your history.

YourSpotify keeps the uploaded files on the server's data volume so an unfinished import can continue or be retried without uploading again. A [full backup](./backup.md) includes them.

If you use a reverse proxy, allow requests with a 512 KiB body for the default upload chunk size. See [Reverse proxy](./go-rewrite.md#reverse-proxy).

## Request limits

Spotify can block an app for hours after heavy use without warning, and it does not publish its limits. To make this less likely, history imports, duplicate lookups and catalog details pause on your instance before they reach two limits that an administrator sets under **Admin → Spotify & limits**:

| Limit | Default | Minimum |
| --- | --- | --- |
| Requests per rolling hour | 300 | 50 |
| Requests per day (last 24 hours) | 4,500 | 500 |

Requests from every source count toward both limits, including the [Spotify player](./dashboard.md#spotify-player), collecting new plays, sign-in and token refreshes. Only background work pauses at a limit, so the player, collecting and sign-in keep working. A tab that plays music all day and collecting new plays for an active listener use about 110 requests an hour, which leaves an import about 190 requests an hour and about 1,800 a day with the defaults.

The rolling hour is counted in five-minute steps, so a request counts toward it for 60 to 65 minutes. Requests counted before the rolling hour existed, after an upgrade or a [MongoDB migration](./migration.md), only have hourly totals. They count as if they were sent at the end of their hour, so they can count toward the rolling hour for up to two hours after they were sent.

Paused work resumes on its own once the limit that paused it has room again: about a tenth of the hourly limit, or 250 requests of the daily limit. It resumes sooner if an administrator raises that limit and the other limit is not used up.

The defaults are cautious guesses. No value guarantees avoiding a Spotify block, because Spotify can also count requests from other apps that use the same client ID. Higher limits finish imports sooner and make a long block more likely. The **Admin → Spotify & limits** page shows whether background work is paused by a local limit or Spotify is blocking every request. During a Spotify block, all requests wait for the time Spotify sets.
