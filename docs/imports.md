# Import your listening history

YourSpotify starts collecting recent plays when you first sign in. To see older listens, ask Spotify for a copy of your data and upload it. Imported plays appear in **History** and count toward your statistics. YourSpotify checks for plays it already has as it imports.

## 1. Request your data from Spotify

Sign in on [Spotify's privacy page](https://www.spotify.com/account/privacy/), scroll to **Download your data**, select the data you want and confirm the request. Spotify sends you an email to confirm, and another email with a download link when the export is ready. This can take several days, and longer for extended streaming history.

| Spotify export | What it contains | Choose this when |
| --- | --- | --- |
| **Extended streaming history** | Every play since you created your account, with the exact song | You want your full history. Recommended. |
| **Account data** | Roughly the last year of plays, matched by song and artist name | You only need recent history or don't want to wait for the extended export |

You can request both. Extended streaming history covers everything in account data, so upload just one of them.

## 2. Unzip the download

Spotify sends a `.zip` file. Unzip it and look for the JSON files with your plays.

| Export | Files to upload | Files to skip |
| --- | --- | --- |
| Extended streaming history | `Streaming_History_Audio_….json` | `Streaming_History_Video_…`, PDFs and other files |
| Account data | `StreamingHistory_music_….json` | `StreamingHistory_podcast_…` and the other files |

## 3. Upload the files

1. In YourSpotify, open the account menu at the bottom of the sidebar. On a phone, select **More** in the bottom bar. Choose **Settings**, then open the **Imports** tab.
2. Under **Spotify export format**, select the export you downloaded.
3. Under **Spotify JSON files**, select all of the matching files at once. You can upload up to 50 files of up to 20 MiB each in one go.
4. Select **Upload files**.

![The Imports tab in Settings, dark mode. Callout 1 marks the Spotify export format choice with Extended streaming history selected. Callout 2 marks the Spotify JSON files picker showing 3 files. Callout 3 marks the Upload files button.](/screenshots/guide/imports-upload.png)

If the page warns that some filenames differ from the expected prefix, check that the selected export format matches your files.

## 4. Follow the progress

The import appears under **Import history** and shows how many entries it has worked through. You can leave the page or close the browser. The import continues on the server and picks up where it left off after a restart.

![The Imports tab in light mode with an extended streaming history import in progress. Callout 1 marks the progress bar reading 18,450 of 52,310 entries. Callout 2 marks the Pause button.](/screenshots/guide/imports-progress.png)

Large exports take a while because YourSpotify looks up song details with Spotify and stays within Spotify's request limits. The status explains any wait.

| Status | What it means |
| --- | --- |
| **Queued** or **In progress** | The import is waiting its turn or running. |
| **Waiting for Spotify** or **Waiting for the daily request budget** | Spotify asked YourSpotify to slow down, or today's request budget is used up. The import resumes on its own. |
| **Waiting for Spotify sign-in** | Spotify no longer accepts your sign-in. Reconnect Spotify when YourSpotify asks, and the import continues. |
| **Waiting to retry after a temporary error** | YourSpotify will try again automatically. |
| **Paused** | You paused it. Select **Resume** to continue. |
| **Failed** | The row explains the error. If **Retry** is available, select it to continue from the saved progress. |
| **Upload unavailable**, **Cleared** or **Failed and cleared** | The original upload is missing or has been removed. Upload the files again to start a new import. |
| **Complete** | YourSpotify finished processing the files. It skips duplicates and plays shorter than 30 seconds. |

Only one import runs at a time, so wait for it to finish or pause it before uploading more files.

## Manage imports

- **Pause** holds an import. **Resume** or **Retry** continues it from where it stopped.
- **Clear** is available for paused, waiting and failed imports. It stops the import and deletes its uploaded files. Plays it already added stay in your history.

YourSpotify keeps the uploaded files on the server's data volume so an unfinished import can continue or be retried without uploading again. A [full backup](./backup.md) includes them.

If you use a reverse proxy, allow uploads at least as large as your files. See [Reverse proxy](./go-rewrite.md#reverse-proxy).
