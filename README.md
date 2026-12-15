<div align="center">
  <img src="assets/brand/icon.png" alt="TuneTrail logo" width="180">

# TuneTrail

**Your music. Your journey.**

A self-hosted listening history.
</div>

TuneTrail is a self-hosted listening history. It records what you play, accepts scrobbles from any ListenBrainz-compatible player and turns them into statistics for artists, albums and tracks. One server can hold several listening profiles, each with its own history, keys and visibility.

It began as a fork of [Koito](https://github.com/gabehf/Koito) and has grown into a larger project (see [Origin](#origin)). Koito is a good fit if you want a lightweight server for your own listens. TuneTrail adds what a household or a small group needs on top of that: separate profiles, an administration area, a wider ListenBrainz-compatible API, a Rewind with shareable images, milestones, metadata rules and an ingestion health page. The interface is plain server-rendered HTML with a small amount of JavaScript, so there is no Node.js, React or CGO in the build, and the Alpine-based container image is about 30 MB compressed for amd64 and arm64. SQLite keeps your data in a single local directory.

## Features

- Listening profiles, public or private, each with its own history, statistics and submission keys.
- A ListenBrainz-compatible API for submitting listens and for reading statistics, so players, collectors and dashboards that speak ListenBrainz work unchanged. An optional relay forwards listens to another compatible server.
- A Home page with totals, a listening activity grid and clock, and rankings of artists, albums, tracks, genres, decades and countries. Favorites and search are one click away.
- Rewind for any month or year, with images you can download and share.
- Milestones with levels and the date each one was earned, plus Gold, Platinum and Diamond certifications for tracks and albums with many plays.
- Imports from Koito, Last.fm, ListenBrainz, Maloja and Spotify history files, and an export of your history.
- Metadata tools: MusicBrainz enrichment, manual edits, regex rules and image sources.
- An administration area for profiles and server settings, with logs and an ingestion health page that explains how duplicate listens were handled.
- Several themes, in English and Brazilian Portuguese.

## Roadmap

Done:

- [x] Simplify the architecture to Go, HTML, CSS and minimal JavaScript, without React, CGO or libvips.
- [x] Multiple listening profiles with their own administration.
- [x] A multilingual interface (English and Brazilian Portuguese).
- [x] Images for social media posts, from Rewind.
- [x] Spotify history files, and Deezer and TIDAL plays through external collectors.
- [x] Milestones with stored dates and play certifications.

Next:

- [ ] Make every configuration option available through `conf.toml` or the interface.
- [ ] More charts: a streamgraph of artists and genres over time, a listening-hours clock and a sessions view. Mockups are being reviewed.
- [ ] Accent colors taken from album covers, and more share cards.
- [ ] A larger milestones catalog.
- [ ] More ListenBrainz read endpoints, such as metadata and year in music.
- [ ] More metadata sources: Apple Music, Last.fm and Deezer.
- [ ] Detect skipped tracks and use them in milestones.
- [ ] A documentation and project website.
- [ ] A container that drops root privileges on its own.
- [ ] Version 1.0.

## Installation

The image is `ghcr.io/ebrgr/tunetrail`, for Linux amd64 and arm64. Use the `latest` tag to follow each release. It is the simplest way to stay up to date: pull the image and recreate the container when you want to upgrade. Use a version tag such as `0.0.225` instead when you want a fixed release, or a way back after an upgrade.

A minimal `compose.yaml`:

```yaml
services:
  tunetrail:
    image: ghcr.io/ebrgr/tunetrail:latest
    ports:
      - "127.0.0.1:4110:4110"
    environment:
      TUNETRAIL_DEFAULT_USERNAME: ana
      TUNETRAIL_DEFAULT_PASSWORD: change-me-now
      TUNETRAIL_SKIP_IMPORT: "true"
    volumes:
      - ./tunetrail:/etc/tunetrail
    restart: unless-stopped
```

Then run `docker compose up -d` and open http://127.0.0.1:4110. The first administrator is the user and password you set in `TUNETRAIL_DEFAULT_USERNAME` and `TUNETRAIL_DEFAULT_PASSWORD`; without them it is `default` with the password `changeme`, so change it after the first sign-in. The `latest` tag also moves on prerelease versions, and a new image is published with each release, so back up the data directory before you upgrade.

The repository also has a ready-made setup in `deploy/` that reads its settings from `deploy/.env`:

```sh
cp deploy/.env.example deploy/.env
# Set TUNETRAIL_ADMIN_PASSWORD and TUNETRAIL_DATA_DIR, and TUNETRAIL_IMAGE_TAG=latest to follow the latest release.
docker compose --env-file deploy/.env -f deploy/compose.yaml pull
docker compose --env-file deploy/.env -f deploy/compose.yaml up -d
```

See [DEPLOYMENT.md](DEPLOYMENT.md) for setup, upgrades and local builds. If you have an older `deploy/.env`, rename its keys to `TUNETRAIL_*` once and keep the values; the [upgrade table](DEPLOYMENT.md#update-an-existing-deployment-environment) lists them. The [profile and upgrade guide](docs/src/content/docs/guides/profiles.md) and the [player configuration](docs/src/content/docs/guides/scrobbler.md) cover the next steps. To bring in existing history, read the [importing guide](docs/src/content/docs/guides/importing.md), and set up your image sources before you import. All settings are in the [configuration reference](docs/src/content/docs/reference/configuration.md).

## Contributing

Bug reports and feature ideas are welcome as [GitHub issues](https://github.com/ebrgr/TuneTrail/issues). Open tasks from the roadmap are mirrored there, so check for an existing issue first. If you plan a code change, open an issue to talk it through, then read [DEVELOPMENT.md](DEVELOPMENT.md) and run `make check` before you send anything.

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md) and the [development roadmap](<backlog/docs/roadmaps/doc-001 - ROADMAP.md>). The current source version is **TuneTrail 0.0.225**; the 0.0.N version advances once per accepted task, when `make issue.publish` publishes it (for example, 0.0.142 to 0.0.143), and `make version.check` checks synchronized versions. Version 1.0 is reserved for a later decision.

## Origin

TuneTrail started as a fork of [Koito](https://github.com/gabehf/Koito), the self-hosted scrobble server written by Gabe Farrell. Thank you, Gabe, for building Koito and releasing it under the MIT license. This project would not exist without it.

The fork has since grown into a larger project with a wider scope. It adds multiple listening profiles, an administration area, a server-rendered web interface and a much broader ListenBrainz-compatible API, so most of the code is now new. A comparison of the Go backends, made on 15 December 2026 against Koito at commit `947be87a`:

| | Koito | TuneTrail |
| --- | ---: | ---: |
| Lines of Go, with tests | 17,033 | 134,108 |
| Lines of Go, without tests | 13,722 | 63,864 |
| Go files | 113 | 912 |

How much of Koito is still here:

- By content, 9,841 lines (58%) of Koito's current Go code still appear in the same file in TuneTrail. Of Koito's 113 Go files, 83 exist at the same path, 68 keep at least half of their lines, 7 are byte for byte identical and 30 no longer exist. Renamed or moved files are not counted, so these figures are a lower bound.
- By authorship (`git blame`), 10,906 lines of TuneTrail's Go (8.1%) still come from Koito. The other 123,189 (91.9%) were written for TuneTrail.
- By package, `internal` keeps 76% of Koito's lines, `imagecache` 72%, `queue` 56% and `engine`, which holds the HTTP handlers, 44%.
- The repository history carries 181 commits by Gabe Farrell and other Koito contributors, next to 948 commits by TuneTrail's author.

## Credits

See [LICENSE](LICENSE) for authorship and license details.
