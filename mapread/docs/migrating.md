# Migrating

Each section below is one change that needs an edit in your code, newest first. To see the steps between the version you pin and the one you move to, run `git diff mapread/<old tag>..mapread/<new tag> -- mapread/docs/migrating.md` in a clone of this repository, for example `git diff mapread/v0.3.4-dev.1..mapread/v0.4.0-dev.3 -- mapread/docs/migrating.md`.

## A refused release is told from a failed download

`Latest` and `Fetch` errors now say whether a release was refused or a request failed, and `Fetch` checks that a workflow in the repository made the release.

1. Remember a tag as refused only when `mapread.Refusal(err) != nil`, never because the error is `ErrRelease` alone or carries a `*StatusError`. Every failed HTTP status on the sidecar, the asset and the release record, and any `Latest` status but 302, 301 and 308, is now a plain `*StatusError` that refuses nothing.
2. Name the new `ErrProvenance` in your refusal reasons. `Refusal` returns it first, before `ErrRedirect`, `ErrRelease`, `ErrChecksum`, `ErrVersion`, `ErrTooLarge`, `ErrNotDocument` and `ErrInvalid`.
3. Allow `api.github.com` where your app pins egress hosts. `Fetch` first reads the release record there, unauthenticated, within GitHub's 60 requests an hour per address.
4. Drop any shim that marks a `*StatusError` transient. It implements httpclient's `Transient` and `RetryAfterHint`, so 408 and every 5xx but 501, 505, 506, 508, 510 and 511 retry, and 425 and 429 no longer do.
5. Make every test fake that serves a release to `Fetch` also answer its record, at `/api/v3/repos/<owner>/<name>/releases/tags/<tag>` under `Source.Base`, or at `https://api.github.com/repos/<owner>/<name>/releases/tags/<tag>` for github.com. The record holds `tag_name`, `author.login` `github-actions[bot]`, and `assets` listing `animap.json` and `animap.json.sha256`, each with `uploader.login` `github-actions[bot]`. The `animap.json` asset's `digest` is `sha256:<hex of its bytes>`.
6. Write any `StatusError` literal with keyed fields, since the type gained unexported fields.

## IMDb ids are no longer in the format

1. Remove your reads of `Anime.IMDbIDs` and `Routes.IMDb`. An entry still routes by its TVDB series and TMDB movies.

## Format version 2

mapread reads only format version 2, the verified mapping export, and `Version` is 2. TVDB placements name their series, TMDB movies are stated per episode, and every entry has an AniList id.

1. Read the file's provenance from `Sources.Mapping.Revision` and `Sources.AniDB.TitlesDump`. `Sources.AnimeOfflineDatabase`, `AnimeLists`, `AniDBMirror` and `Overlay`, and their types, are gone.
2. Replace `Anime.TMDBTVID` and `Anime.TMDBMovieIDs` with the movies a run states, `Run.TMDBMovies`, which replaces `Run.TMDB`. `Anime` gained `MALIDs`.
3. Read a target's series from `Target.Series`, which is 0 when the target is on the anime's own `TVDBID`, or call `Anime.TVDBSeries` for every series an anime's episodes may land on. `Target` also gained `EpisodeIDs`, the TVDB episode ids where the file holds them.
4. Stop reading `Entry.Episodes`. `Entry.AniListID` is always set.
5. Keep only `AniDB` and `MAL` in `IDs`. `AnimeCountdown`, `AnimePlanet`, `AniSearch`, `ANN`, `Kitsu`, `LiveChart`, `NotifyMoe` and `Simkl` are gone.
