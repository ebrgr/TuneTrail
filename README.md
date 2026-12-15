<div align="center">
  <img src="assets/brand/icon.png" alt="TuneTrail logo" width="180">

# TuneTrail

**Your music. Your journey.**

A self-hosted listening history.
</div>

TuneTrail records your listening history and presents statistics for artists, albums and tracks. It accepts scrobbles from ListenBrainz-compatible players and lets you manage separate listening profiles.

TuneTrail runs as a single Go application with server-rendered HTML, CSS and minimal JavaScript. The React frontend and native image-processing dependencies have been removed; the application runs without CGO or libvips. SQLite stores your data locally.

## Features

- Listening profiles, history, rankings and retrospectives.
- ListenBrainz-compatible submissions, profile-specific keys and optional relay.
- Import and export tools, and administration for profiles and music metadata.
- Themeable interface and support for existing SQLite data.

## Roadmap

- [x] Simplify the architecture using Go, HTML, CSS and minimal JavaScript.
- [ ] Restructure administration, improve user separation and refine the UI.
- [ ] Make all configuration options available through `conf.toml` or the UI.
- [ ] Add multilingual support to the UI.
- [ ] Integrate listening history from Spotify, Deezer and Tidal, and review ListenBrainz for listens not submitted by TuneTrail.
- [ ] Generate images for social media posts, such as Instagram feeds.

## Installation

See [DEPLOYMENT.md](DEPLOYMENT.md) for setup and upgrades. The target image is `ghcr.io/ebrgr/tunetrail:0.0.225`, for Linux amd64 and arm64. Earlier SUM images retain their original tags. A matching image must be published before it can be pulled; use the local build instructions if it is unavailable.

```sh
cp deploy/.env.example deploy/.env
# Set the administrator password and data directory in deploy/.env.
docker compose --env-file deploy/.env -f deploy/compose.yaml pull
docker compose --env-file deploy/.env -f deploy/compose.yaml up -d
```

Back up your data before upgrading. Rename the deployment keys in an existing
`deploy/.env` to `TUNETRAIL_*` once, preserving their values; see the
[upgrade table](DEPLOYMENT.md#update-an-existing-deployment-environment).
Set `TUNETRAIL_ADMIN_PASSWORD` before starting. See the
[profile and upgrade guide](docs/src/content/docs/guides/profiles.md) and
[player configuration](docs/src/content/docs/guides/scrobbler.md).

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
