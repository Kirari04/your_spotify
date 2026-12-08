---
layout: home

hero:
  name: YourSpotify
  text: Your listening history, self-hosted
  tagline: Record every song you play on Spotify, explore your stats, revisit old favorites, and create yearly recaps. It runs on your own computer or server, so your history stays with you.
  image:
    src: /screenshots/overview-dark.png
    alt: Overview with the top artist of the year, listening totals, listening over time, and the top songs
  actions:
    - theme: brand
      text: Get started
      link: /installation
    - theme: alt
      text: View screenshots
      link: /screenshots
    - theme: alt
      text: Coming from MongoDB?
      link: /migration

features:
  - title: Install step by step
    details: From installing Docker to your first recorded song, with checkpoints and fixes for common problems.
    link: /installation
  - title: Import past listens
    details: Upload your Spotify data export to see years of history, not just what you play from today.
    link: /imports
  - title: Explore your stats
    details: History, charts, listening habits, discoveries, and yearly recaps.
    link: /dashboard
  - title: About 90% less RAM
    details: One Go container with SQLite averaged about 50 MiB of RAM in our homelab, compared with 474 MiB for upstream 1.20.0.
    link: /about#resource-usage
  - title: Back up and update
    details: Keep a copy of your listening history and update safely.
    link: /backup
  - title: New to self-hosting?
    details: Plain explanations of Docker, ports, redirect URIs, and other terms.
    link: /glossary
---
