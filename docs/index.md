---
layout: home

hero:
  name: YourSpotify
  text: Your listening history, self-hosted
  tagline: Explore your Spotify stats, revisit old favorites, and create yearly recaps from the music you play.
  image:
    src: /screenshots/overview-dark.png
    alt: Listening overview showing play counts, trends, and top tracks
  actions:
    - theme: brand
      text: Install with Docker Compose
      link: /installation
    - theme: alt
      text: View screenshots
      link: /screenshots

features:
  - title: About 90% less RAM
    details: One Go container with SQLite averaged about 50 MiB of RAM in our homelab, compared with 474 MiB for upstream 1.20.0.
    link: /about#resource-usage
  - title: Import past listens
    details: Bring your Spotify export into your listening history.
    link: /imports
  - title: Migrate from MongoDB
    details: Move an existing YourSpotify installation to SQLite.
    link: /migration
  - title: Back up and update
    details: Keep a copy of your listening history and retained uploads.
    link: /backup
---
