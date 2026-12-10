<script setup>
import SpotifySetupScreenshot from './.vitepress/theme/components/SpotifySetupScreenshot.vue'
</script>

# Install YourSpotify

This guide takes you from a computer without Docker to your first song in **History**. You don't need programming experience. You will copy a few commands into a terminal and fill in two small text files.

## What you are setting up

YourSpotify is *self-hosted*. It runs on a computer you control and keeps its listening history in a database on that computer.

YourSpotify checks your recent plays every few minutes while it is running. A laptop works for trying it out. For ongoing collection, use a computer that stays on, such as a home server or NAS that can run Docker. After a short break, YourSpotify can pick up plays that are still among the latest 50 tracks Spotify makes available to it. You can fill larger gaps by [importing your Spotify data](./imports.md).

### Before you start

You need:

- **A computer that can run Docker.** Windows, macOS or Linux on a 64-bit Intel or AMD processor (x86-64). YourSpotify uses about 50 MiB of memory, so a small server is plenty. The published image doesn't support ARM processors, such as a Raspberry Pi or a Mac with Apple silicon. On those, [build the image yourself](./go-rewrite.md#build-the-container-from-source).
- **A Spotify account for each person who will use it.** Free and Premium accounts can both be recorded.
- **Spotify Premium on the account that creates the Spotify app** in [step 3](#step-3-create-a-spotify-app). Spotify requires this for apps in development mode.
- **A terminal.** On Windows, open *PowerShell*. On macOS, open *Terminal*. On a Linux server, use the shell you already log in to.

Words like *container*, *port* and *reverse proxy* are explained in the [glossary](./glossary.md).

## Step 1: Install Docker

Docker runs YourSpotify in a *container*, a packaged copy of the app with everything it needs. Docker Compose starts the container with the settings you give it in a file.

- **Windows or macOS:** install [Docker Desktop](https://docs.docker.com/desktop/) and open it once so it finishes starting. Compose is included.
- **Linux:** install [Docker Engine](https://docs.docker.com/engine/install/) for your distribution, including the `docker-compose-plugin` package that the guide installs. To run `docker` without `sudo`, follow the [Linux post-installation steps](https://docs.docker.com/engine/install/linux-postinstall/). Otherwise, put `sudo` in front of each `docker` command in this guide.

Check that Compose works:

```bash [Terminal]
docker compose version
```

::: tip Checkpoint
You see a line such as `Docker Compose version v2.x.x`. If you see `command not found` or `'compose' is not a docker command`, see [Troubleshooting](#docker-or-compose-is-not-found).
:::

## Step 2: Choose how you will open YourSpotify

YourSpotify needs to know the address you will type into your browser. That address is called `PUBLIC_URL`. Spotify also needs to know where to send you back after you sign in, which is called the *redirect URI*. It is always `PUBLIC_URL` followed by `/oauth/spotify/callback`.

Pick **one** of these options and keep its two values for the next steps.

:::tabs
== On this computer

Use this if YourSpotify runs on the computer in front of you, such as your desktop or a laptop.

| Setting | Value to use |
| --- | --- |
| `PUBLIC_URL` | `http://127.0.0.1:8080` |
| Spotify redirect URI | `http://127.0.0.1:8080/oauth/spotify/callback` |

You will open `http://127.0.0.1:8080` in a browser on the same computer.

== On a server, through SSH

Use this if YourSpotify runs on a home server or virtual server you reach with `ssh`, and only you need to open it. An *SSH tunnel* makes the server's YourSpotify appear on your own computer, so the values are the same as on this computer.

| Setting | Value to use |
| --- | --- |
| `PUBLIC_URL` | `http://127.0.0.1:8080` |
| Spotify redirect URI | `http://127.0.0.1:8080/oauth/spotify/callback` |

Run the Docker and file setup steps on the server. Use the Spotify dashboard in a browser on your own computer. When you want to open YourSpotify, run this on **your own computer**, replacing `you@your-server` with how you normally connect.

```bash [Your computer]
ssh -L 8080:127.0.0.1:8080 you@your-server
```

Leave that window open and visit `http://127.0.0.1:8080` in your browser. YourSpotify keeps recording on the server when the tunnel is closed.

== At your own domain (HTTPS)

Use this if you want to open YourSpotify from anywhere, or share it with others, at an address such as `https://stats.example.com`. You need a domain name and a *reverse proxy* that provides HTTPS. Set that up by following [Reverse proxy](./go-rewrite.md#reverse-proxy).

Replace `stats.example.com` with your own hostname:

| Setting | Example |
| --- | --- |
| `PUBLIC_URL` | `https://stats.example.com` |
| Spotify redirect URI | `https://stats.example.com/oauth/spotify/callback` |

Spotify requires an `https://` redirect URI for this setup.

:::

::: warning Use 127.0.0.1, not localhost
For the same-computer and SSH options, use `127.0.0.1` exactly in Spotify and in your browser. The redirect URI must match character for character, with no trailing `/`. See [Spotify's redirect URI rules](https://developer.spotify.com/documentation/web-api/concepts/redirect_uri).
:::

<span id="configure-spotify"></span>

## Step 3: Create a Spotify app

YourSpotify talks to Spotify through a Spotify *app* that you create. It is free and takes a few minutes. Sign in with the Spotify account that has Premium.

1. Open the [Spotify developer dashboard](https://developer.spotify.com/dashboard) and sign in. If this is your first time, accept the developer terms and verify your email address if Spotify asks.
2. Select **Create app**.
3. Fill in the form:
   - **App name** and **App description**: anything, such as `YourSpotify`.
   - **Redirect URIs**: paste the redirect URI from [step 2](#step-2-choose-how-you-will-open-yourspotify). If Spotify shows an **Add** button next to the field, select it.
   - **Which API/SDKs are you planning to use?**: select **Web API**.
4. Accept Spotify's terms and select **Save**.

<SpotifySetupScreenshot step="create" />

Next, open the new app and select **Settings**. Under **Basic Information**:

5. Copy the **Client ID**.
6. Select **View client secret** and copy the **Client secret**.

<SpotifySetupScreenshot step="credentials" />

Keep both values for step 4. Treat the client secret like a password and keep it out of screenshots, chats and issues. If it leaks, rotate it in Spotify and update your `.env` file.

### Allow each Spotify account

New Spotify apps run in *development mode*. In development mode, Spotify allows up to 5 Spotify accounts per app, and only accounts you add can be used. **Add your own account too.**

1. In the app, select **Settings**, then the **Users Management** tab.
2. Select **Add new user** and enter the person's name and the email address of their Spotify account.

Accounts that aren't on this list can see the Spotify sign-in page but YourSpotify can't read their plays. Spotify's [quota modes page](https://developer.spotify.com/documentation/web-api/concepts/quota-modes) has the current rules.

## Step 4: Create the files

YourSpotify needs two files in one folder:

- `compose.yml` tells Docker which image to run, which port to use and where to keep data. You download it unchanged.
- `.env` holds your settings. The file name starts with a dot.

Create a folder and move into it.

```bash [Terminal]
mkdir yourspotify
cd yourspotify
```

Download the Compose file for your setup.

:::tabs
== macOS and Linux

```bash [Terminal]
curl -fsSL -o compose.yml https://raw.githubusercontent.com/Kirari04/your_spotify/main/docker-compose-example.yml
```

== Windows (PowerShell)

```powershell [PowerShell]
curl.exe -fsSL -o compose.yml https://raw.githubusercontent.com/Kirari04/your_spotify/main/docker-compose-example.yml
```

:::

Now create `.env` in the same folder with a text editor, such as `nano .env` on Linux or Notepad on Windows. In Notepad, choose **Save as type: All files** so it isn't saved as `.env.txt`. Paste the example below and replace the values with your own.

::: code-group

```dotenv [.env]
# From your Spotify app (step 3)
SPOTIFY_PUBLIC=paste_your_client_id_here
SPOTIFY_SECRET=paste_your_client_secret_here

# The address you chose in step 2
PUBLIC_URL=http://127.0.0.1:8080

# Your timezone, from the "TZ identifier" column of
# https://en.wikipedia.org/wiki/List_of_tz_database_time_zones
TIMEZONE=Europe/Paris
```

```yaml [compose.yml (downloaded, no changes needed)]
services:
  app:
    image: ${YOURSPOTIFY_IMAGE:-ghcr.io/kirari04/your_spotify:latest}
    restart: unless-stopped
    stop_grace_period: 60s
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - yourspotify-data:/data
    environment:
      PUBLIC_URL: ${PUBLIC_URL:-http://127.0.0.1:8080}
      SPOTIFY_PUBLIC: ${SPOTIFY_PUBLIC:-}
      SPOTIFY_SECRET: ${SPOTIFY_SECRET:-}
      TIMEZONE: ${TIMEZONE:-Europe/Paris}
      DISABLE_POLLING: ${DISABLE_POLLING:-false}
      DISABLE_MUSICBRAINZ: ${DISABLE_MUSICBRAINZ:-false}
      DISABLE_UPDATE_CHECK: ${DISABLE_UPDATE_CHECK:-false}
      PROMETHEUS_USERNAME: ${PROMETHEUS_USERNAME:-}
      PROMETHEUS_PASSWORD: ${PROMETHEUS_PASSWORD:-}

volumes:
  yourspotify-data:
```

:::

Write each value right after the `=`, without quotes or spaces. Compose reads `.env` automatically and fills in the `${…}` placeholders in `compose.yml`. Each person can later choose their own timezone in YourSpotify. All settings are described in [Configuration](./go-rewrite.md#environment-variables).

On macOS and Linux, make the file readable only by you, since it contains your client secret.

```bash [Terminal]
chmod 600 .env
```

Check that Compose can read the configuration before you start the app.

```bash [Terminal]
docker compose config --quiet
```

::: tip Checkpoint
The command prints nothing. If it prints an error, check that both files are in the folder you are in and that their names are exactly `compose.yml` and `.env`.
:::

<span id="start-yourspotify"></span>

## Step 5: Start YourSpotify

On an ARM computer, first follow [Build the container from source](./go-rewrite.md#build-the-container-from-source) and add `YOURSPOTIFY_IMAGE` to `.env` as shown there.

```bash [Terminal]
docker compose up -d
```

Docker downloads the image the first time, which can take a moment, then starts YourSpotify in the background. Because of `restart: unless-stopped`, Docker starts it again after a reboot as long as Docker itself starts.

```bash [Terminal]
docker compose ps -a
```

::: tip Checkpoint
Look for `app` under **SERVICE** and `Up` at the start of **STATUS**.

```text
NAME                 SERVICE  STATUS         PORTS
yourspotify-app-1    app      Up 10 seconds  127.0.0.1:8080->8080/tcp
```

If the status is `Restarting` or `Exited`, run `docker compose logs app` and see [Troubleshooting](#troubleshooting).
:::

## Step 6: Sign in

Open your `PUBLIC_URL`, for example `http://127.0.0.1:8080`, and select **Log in with Spotify**. Sign in with a Spotify account you added in [step 3](#allow-each-spotify-account) and agree to the permissions YourSpotify asks for.

![The YourSpotify sign-in page in dark mode. A callout marks the Log in with Spotify button below the text "Your complete listening history, on your own server."](/screenshots/guide/login.png)

The **first account that signs in becomes the administrator**. The administrator can close registrations and manage settings for everyone in the [admin panel](./dashboard.md#admin-panel), under **Admin** in the sidebar. Others can sign in the same way once you add them to your Spotify app. Afterwards, anyone can also set a password under **Settings → Account** to [log in without Spotify](./dashboard.md#password-sign-in).

## Step 7: See your first play

1. Play a song in any Spotify app and let it play for at least a minute, ideally to the end.
2. Wait a few minutes. YourSpotify checks Spotify every 2 minutes while you are listening. After a quiet spell it checks every 10 minutes, so the first play can take a little longer to appear.
3. Open **History** in YourSpotify and refresh the page.

![The History page in light mode. Callout 1 marks History in the sidebar. Callout 2 marks one listen in the Listens table: Example Song by Example Artist from Example Album, 3m 33s, played at 02:16 PM.](/screenshots/guide/history-first-play.png)

::: tip You're done
YourSpotify is now recording. Leave it running and it keeps adding plays on its own.
:::

If nothing appears after about 15 minutes, see [No plays appear in History](#no-plays-appear-in-history).

## Next steps

- [Import your past listening](./imports.md) to see years of history, not just plays from today.
- Choose your timezone, date format and the first day of the week under **Settings → Statistics**, then [explore the dashboard](./dashboard.md).
- [Back up your data](./backup.md) and learn how to update.
- To let friends use your instance, add them under **Users Management** in your Spotify app and send them your `PUBLIC_URL`. They need to reach that address, so this usually means the [HTTPS option](#step-2-choose-how-you-will-open-yourspotify).

## Troubleshooting

### Docker or Compose is not found

- On Windows and macOS, open Docker Desktop and wait until it says it is running, then open a new terminal window.
- On Linux, install the `docker-compose-plugin` package from Docker's instructions. The older `docker-compose` command with a hyphen is not the same thing.
- `permission denied while trying to connect to the Docker daemon` on Linux means your user can't use Docker yet. Use `sudo docker compose …` or follow the [post-installation steps](https://docs.docker.com/engine/install/linux-postinstall/) and log in again.

### "no matching manifest" when starting

Your computer has an ARM processor, and the published image is only built for x86-64. [Build the container from source](./go-rewrite.md#build-the-container-from-source) instead.

### "Port is already allocated" when starting

Another program already uses port 8080. Stop it, or make YourSpotify use a different port on the computer running Docker. This example uses 8081.

1. In `compose.yml`, change `"127.0.0.1:8080:8080"` to `"127.0.0.1:8081:8080"`.
2. Update the settings for your access method.
   - **Same computer or SSH:** set `PUBLIC_URL=http://127.0.0.1:8081` and save `http://127.0.0.1:8081/oauth/spotify/callback` in the Spotify dashboard. For SSH, use `-L 8081:127.0.0.1:8081` in your tunnel command. Open `http://127.0.0.1:8081` in your browser.
   - **HTTPS:** update the proxy if it forwards to `127.0.0.1:8080` on the host. Point it to `127.0.0.1:8081`. The HTTPS address and Spotify redirect stay the same.
3. Run `docker compose up -d` again.

### The page doesn't load

- Run `docker compose ps` and check that `app` is `Up`.
- If YourSpotify runs on a server, the address `127.0.0.1` only works on the server itself. Open the [SSH tunnel](#step-2-choose-how-you-will-open-yourspotify) first, or set up the HTTPS option.
- For the HTTPS option, check your reverse proxy and that your domain points to the server.

### Spotify shows "INVALID_CLIENT: Invalid redirect URI"

The redirect URI registered in your Spotify app doesn't exactly match `PUBLIC_URL` + `/oauth/spotify/callback`. Compare them character by character: `http` vs `https`, `127.0.0.1` vs `localhost`, the port, and a trailing `/`. After you change `.env`, run `docker compose up -d` to apply it.

### Spotify shows "INVALID_CLIENT: Invalid client"

`SPOTIFY_PUBLIC` doesn't match your app's Client ID. Copy it again from **Settings** in the Spotify developer dashboard, then run `docker compose up -d`.

### "Logging in with Spotify failed"

Run `docker compose logs app` to see the server's messages. Common causes:

- **Wrong client secret.** Copy it again with **View client secret**, update `.env`, and run `docker compose up -d`.
- **You opened a different address than `PUBLIC_URL`.** For example, `http://localhost:8080` instead of `http://127.0.0.1:8080`. Sign-in only works from the exact `PUBLIC_URL`.
- **The sign-in took longer than 10 minutes.** Start again from **Log in with Spotify**.

### Sign-in works, but nothing is recorded or Spotify says access is denied

- Check that the account is listed under **Users Management** in your Spotify app, with the email address of that Spotify account.
- Check that the account that owns the Spotify app has Spotify Premium.
- Development mode allows at most 5 accounts per app.

### "Registrations are closed"

The administrator has turned off new accounts under **Admin → Features**. Existing users can still sign in.

### No plays appear in History

- Wait at least 15 minutes after the song finished, then refresh **History**.
- Spotify doesn't share plays from a **private session**, and some devices don't report plays until they're back online.
- Check that `DISABLE_POLLING` is not set to `true` in `.env`.
- If YourSpotify shows a prompt to reconnect Spotify, follow it.
- Run `docker compose logs app` and look for lines mentioning Spotify.

### "Spotify is blocking requests from this server until …"

Spotify has temporarily limited requests from your app. YourSpotify waits and continues on its own. Administrators can see details under **Admin → Spotify & limits**. Accounts with [password sign-in](./dashboard.md#password-sign-in) can still log in and see their statistics in the meantime.
