# Use the dashboard

## First steps

After you [install YourSpotify](./installation.md) and sign in, a new account opens on **History** with a short getting-started guide. It offers to set up [password sign-in](#password-sign-in) and explains that YourSpotify records new plays by itself, while [importing your Spotify data](./imports.md) brings in older ones. Choose **Set up later** to skip password sign-in. Closing the guide ends it for good. If you leave History while it is open, for example with the browser's back button, it opens again on your next visit to History.

When the first import that adds plays finishes, YourSpotify welcomes your history once on **History**, **Overview** or **Settings → Imports**, with the number of imported plays that are still in your history and the year they go back to. It works the same way: closing it ends it, and leaving the page while it is open shows it again on the next of those pages you visit. **Explore my stats** opens **Overview** at **All time** and briefly points out the period selector and **Charts**. If you never import, History suggests your stats once your first plays arrive. To see these screens again, open **Settings → Account → Welcome screens**. They open on top of Settings, and replaying them changes nothing in your account. The listening history tour becomes available after an import adds plays.

The steps below cover the same ground:

1. **Check your settings.** Open the account menu at the bottom of the sidebar (on a phone, **More**), then go to **Settings → Statistics**. Choose your timezone so plays show at the right time of day. You can also set your date format, the first day of the week, and whether rankings use play counts or listening duration.
2. **Watch History fill up.** **History** lists your recorded plays, newest first. New plays usually appear a few minutes after they finish.
3. **Bring in your past.** Charts and insights look sparse until YourSpotify has enough history. [Import your Spotify data](./imports.md) to fill in earlier years.
4. **Explore.** Use **Overview** for totals and trends, **Charts** for your top songs, artists and albums, and the [insights](#listening-insights) for patterns. Press <kbd>Ctrl</kbd>+<kbd>K</kbd> (<kbd>⌘</kbd>+<kbd>K</kbd> on a Mac) or select **Search** to jump to any song, artist or album.
5. **Share if you like.** Under **Settings → Account**, create a read-only link to your statistics for friends.
6. **Add a password if you like.** [Password sign-in](#password-sign-in) lets you log in without Spotify.

Charts, Overview, and Recap give the main artist and each featured artist one play and its full duration. An artist's share is the percentage of all your plays that credit that artist. A play can count toward several artists' shares. The rank on an artist's page uses the same plays as its calendar and history.

Administrators manage the whole instance in the [admin panel](#admin-panel).

## Listening insights

- **Taste** shows genres, release years, and how the age of the music you listen to changes over time.
- **Habits** includes streaks, a listening calendar, time-of-day breakdowns, and your longest sessions.
- **Discoveries** surfaces new tracks and artists, comebacks, and songs you got hooked on.
- **Your story** finds forgotten favorites and evergreen songs and shows how your listening changed across eras.
- **On this day** revisits what you heard on the same date in previous years.
- **Recap** compares a year with the previous one and lets you export a shareable image.

## Affinity

**Affinity**, under **Collaborative**, compares your listening with other people on the same instance. Pick one or more people at the top of the page: you are always included, and when only one other person uses the instance, they are picked for you. Then choose whether to compare songs, artists or albums, and how to rank them:

- **In common** puts first what you all play. Each song, artist or album counts as much as the person who plays it least, so only what everyone played is listed.
- **Blended** averages everyone's share, so one person's favorite can rank high even if the others rarely play it.

The results update as soon as you change the people, the options or the [period](#periods). A sentence above the list says how many songs, artists or albums you all played in the period. Each row shows everyone's plays with a bar for the share of their own listening, in the same color as their name above. If you have nothing in common, the page suggests a longer period, artists, or the blended ranking.

Affinity credits each play to its main artist.

The address keeps the people, the options and the period, so you can share a comparison, reload it, or go back to an earlier one. Administrators can turn Affinity off under **Admin → Features**.

## Periods

Overview, Charts, History and the insights show one period at a time. The buttons at the top of the page choose a period that ends now:

- **24h**: the last 24 hours, hour by hour.
- **7d** and **30d**: the last 7 or 30 days including today, day by day.
- **12m**: the last 12 months including the current one, month by month.
- **All time**: everything since your first recorded play.

Overview, Charts and the insights open on the default period from **Settings → Statistics**, which is the last 30 days unless you change it. History opens on the last 30 days, and song, artist and album pages keep the period of the page you came from. Days and months follow the timezone in your settings, and shared statistics follow the owner's.

The arrows beside the dates move the period back or forward by its own length: on the last 30 days, the left arrow shows the 30 days before them. While you look at an earlier period, the dates show which one it is, and the right arrow brings you back to the period that ends now. "vs previous period" compares the figures with the period of the same length just before.

Select the dates to open the calendar and choose a single day or a range of days. Its shortcuts include **Last 90 days**, **This month**, **Last month**, **This year** and **Last year**. After choosing a calendar month or year, the arrows step a month or a year at a time. Recap, On this day and Your story always use calendar dates.

The address keeps the period, so a link, including one to shared statistics, opens the same dates. Add `?period=24h`, `7d`, `30d`, `12m` or `all` to choose a period that ends now.

## Spotify player

When Spotify is playing on one of your devices, a player appears at the bottom of the dashboard. It shows the artwork, track, artists, device, and elapsed time, and links to the song's page and to Spotify. You can pause, resume, skip, seek, and change shuffle, repeat, and volume. On a phone, tap the artwork or swipe up on the compact player to open the full controls. Swipe down from the full player's header or tap the down arrow to close it.

The options menu on songs in **History**, the charts, the overview, song and artist pages, and album tracklists offers **Play** and **Add to queue**. In **History**, these actions also apply to a selection of listens: up to 100 tracks can be played and up to 20 can be queued at once. Wherever a song is listed with its artwork, including History, the charts, the overview, song, artist and album pages, the insights, and search, clicking the artwork plays the song. A play button appears over the artwork when you hover over the row or move keyboard focus to it, and touch screens show a small play badge on the artwork instead. An album's tracklist leaves out the artwork, so there the track number turns into the play button in the same way. Shared statistics pages, local files, and tracks without a Spotify ID have no play button.

Spotify only accepts playback commands from Premium accounts and from devices that allow remote control. While the page is visible, the player reads playback about once a minute and again right after each song ends, and the elapsed time advances in between. If Spotify keeps reporting a song after it should have ended, the player checks less often, down to once a minute. Changes you make in YourSpotify show right away in every open tab, and changes made in another Spotify app can take up to a minute to appear. One visible tab reads playback for all of your open tabs in the browser and passes each reply to the others, so a newly opened tab shows the player right away and more tabs do not mean more requests to Spotify. When that tab closes or is hidden, another visible tab takes over. The player pauses when Spotify limits requests. If your Spotify sign-in does not include access to playback, the player asks you to reconnect Spotify. Shared statistics never show the player.

## Saving and removing

You can save lists such as hooked songs, forgotten favorites, and evergreen songs as Spotify playlists. Remove individual listens from **History** to exclude them from statistics. Use **Undo** or the removed listens list in Settings to restore them.

## Password sign-in

Every account starts by signing in with Spotify. After that, you can also log in with a username and password, for example in a new browser while Spotify is blocking the server. You get the same account, role and statistics either way, and YourSpotify keeps collecting your plays through your Spotify connection.

To turn it on, open **Settings → Account** and find **Password sign-in**. The username field suggests a name made from your Spotify username, or from your display name when that gives nothing usable. Keep it or choose another, enter a password twice and select **Turn on password sign-in**. Usernames have 3 to 32 lowercase letters, digits, dots, hyphens or underscores, start and end with a letter or digit, and are unique on the instance regardless of capitalization. Passwords need at least 8 characters. Come back to the same panel to change your username or password; leave the password fields empty to keep the current password.

On the login page, enter your username and password below **Log in with Spotify**. After several wrong passwords in a row, YourSpotify makes you wait before trying again, starting at 30 seconds and up to 15 minutes.

If you forget your password, ask an administrator for a reset link. The link works once and expires after an hour. It opens a page where you set a new password, and accounts without a username choose one there too. Saving it signs your account out on every device; then log in with the new password. If no administrator can log in, the person running the server can [reset a password from the command line](./go-rewrite.md#reset-a-password-from-the-command-line).

## Spotify connection

Spotify's six-month refresh token lifetime starts when you authorize YourSpotify. **Settings → Account → Spotify connection** shows the estimated expiry date when the authorization date is known. A dashboard banner appears two weeks before that date. Select **Reconnect Spotify** to authorize again and keep collecting listens. If Spotify rejects the connection, YourSpotify asks you to reconnect so it can resume collecting your plays.

The Spotify connection panel charts the last 30 days of tracking and shows the last successful check and total interruption count. The timeline marks resolved and ongoing interruptions and hatches periods without a complete record. Open **Interruption details** for the exact start, end and duration of each recent gap. Administrators can see the same chart for each account under **Admin → Users**.

A required Spotify sign-in opens an interruption that stays visible after reconnecting and ends with the next successful check. If at least an hour passed before Spotify rejected the connection, the interruption starts at the last successful check. YourSpotify also records an interruption when at least an hour passes between successful checks. Each account retains its 50 most recent interruptions. Some plays may be missing during an interruption. Spotify can return recent plays when collection resumes.

After an hour without a successful check, the timeline shows an ongoing delay from the last check. The interruption enters the recorded count when tracking resumes or Spotify requires a new sign-in.

The chart highlights where dates in completed import files overlap an interruption. **Interruption details** shows whether those files span the entire gap or overlap part of it. YourSpotify uses the first and last music timestamps from each file. Some plays may still be missing, and imports recorded without file dates show no overlap indicator.

## Admin panel

Administrators open the admin panel with **Admin** in the sidebar or the account menu, or under **More** on a phone. Other people don't see it, and the server refuses its requests from anyone who is not an administrator. Each section has its own address:

- **Overview** shows the number of accounts and stored listens, the size of the database, the version, Spotify request use against the limits, background work, and the instance switches. When a newer release is out, it names the version and links to its release notes.
- **Users** lists every account with its role and its username for [password sign-in](#password-sign-in). Make someone an administrator, remove the role, delete an account with its history, or close registrations. The instance always keeps at least one administrator. **Reset link** creates a password reset link for an account. Copy it and send it to that person yourself; YourSpotify does not send email. Creating a new link replaces the account's earlier one.
- **Spotify & limits** shows the requests YourSpotify sent to Spotify by period and source, recent rate limits, any block from Spotify, and the [request limits](./imports.md) that pause background work.
- **Data & maintenance** shows history imports from every account, MusicBrainz genre lookups, and the lookup and merge of duplicate songs by ISRC, and explains how to [back up](./backup.md).
- **Features** turns registrations and [Affinity](#affinity) on or off for everyone.

When a newer release is out, administrators see a popup in the bottom-right corner on every page, with links to the [update steps](./backup.md#update-with-docker-compose) and the release notes, and **Admin** in the navigation gets a dot. Closing the popup hides it for a day. The next release shows it again right away. To turn the check off, set `DISABLE_UPDATE_CHECK`.

**Settings** holds only your own account: your display name, theme, Spotify connection, share link and password sign-in, your time zone and statistics preferences, removed listens, blacklisted artists, and your imports.
