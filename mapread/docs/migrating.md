# Migrating

Each section below is one change that needs an edit in your code, newest first. To see the steps between the version you pin and the one you move to, run `git diff mapread/<old tag>..mapread/<new tag> -- mapread/docs/migrating.md` in a clone of this repository, for example `git diff mapread/v0.3.4-dev.1..mapread/v0.4.0-dev.3 -- mapread/docs/migrating.md`.

## The census counts the episodes on TMDB TV

`Census` has an eighth count, `EpisodesOnTMDBTV`, in JSON `episodes_on_tmdb_tv`, 0 for a version 2 file. A program that only reads the file changes nothing. If yours publishes the file:

1. Set `EpisodesOnTMDBTV` in the floors you pass to `CheckFloors` for a version 3 file, and hold your first version 3 file to it too: the version 2 file before it has nothing to compare with.
2. Set it to 0 in the previous census and in the floors when your new file is version 2, or a change back from version 3 is refused.
3. Count the release you compare with anew, with `CensusOf` on its `animap.json`. A `census.json` you stored before has no such count, and an absent one reads as 0.
4. Write `Census` literals with field names.

## Version 3 marks parts and repeats on TMDB too

`TMDBPlacement` and `TMDBTarget` have the mark `Share`, and `AtTMDBTV` and `AtTMDBTVEpisodeID` answer with it in `Landing`. `mapread/v0.7.0-dev.2` and earlier can refuse a file with the mark, because they take two runs that only the mark tells apart for one run in two pieces.

1. Move to this version before the first version 3 release, even if you already read version 3 with an earlier one, and change `Refresher`'s `BuildID` with it.
2. If your program looks for the whole file of a TMDB TV episode, leave out a `Landing` or `TMDBPlacement` whose `Share` is `SharePart`, as you do on TheTVDB.
3. Write `TMDBPlacement` and `TMDBTarget` literals with field names.

## Version 3 marks parts and repeats

Several AniDB episodes can be one TheTVDB episode or one film: five short episodes shown in one broadcast, or a film AniDB lists in three parts. A version 3 file marks each of them `part`, and one that is a repeat of an episode `repeat`. `Placement` and `Landing` have the mark in `Share`, and `Episode` in `TMDBMoviesShare` for its films. Version 2 and `tvdb_order_only` have no mark, so an empty one says nothing there. The lookups answer with a marked episode as with any other.

1. Leave out a `Landing` or `Placement` whose `Share`, and for its films an `Episode` whose `TMDBMoviesShare`, is `SharePart` where your program looks for the whole file of a TheTVDB episode or a film. Decide for yourself about `ShareRepeat`: it can be a complete file of the same content.
2. Write `Target`, `Run`, `Placement`, `Landing` and `Episode` literals with field names, since those types gained a field, for version 2 too.
3. Do not write `share` in a target or `tmdb_movies_share` in a run of a version 2 file as a member of your own: `Decode` now refuses both names there.

## Version 3 targets keep their season and episode

In a version 3 file every `tvdb` target now has `season` and `episode`, whether or not it has `episode_ids`, as in version 2. No version 3 file has been published yet. `mapread/v0.6.0-dev.1` and `mapread/v0.7.0-dev.1` read an earlier form, in which a target with ids has neither, and refuse the published form with `ErrInvalid`.

1. Move to this version before the first version 3 release, even if you already read version 3 with one of those two.
2. Give `Refresher` a `BuildID` that changes with this update, or change the reader name you save with a refused release. `mapread.Version` is 3 before and after, so a saved refusal would otherwise still hold.
3. Set `Season` and `Episode` beside `EpisodeIDs` wherever your code or a test builds a version 3 `Document`. `Decode` no longer fills them in, and refuses a target whose ids are at another place of the official order.

## A broken file gets one answer

`Decode` reads the file with Go's `encoding/json/jsontext`. Every file the dataset has published is read as before. A broken file now gets the same refusal however its bytes arrive, where two readings of one file could refuse it as another version and as not a document.

1. Update a test or a log filter that matches the text of a `Decode` error. An error now names the place and never quotes the file: a repeated name says `anime[3]: a member name is repeated`, and malformed JSON says `anime[3]: not JSON in UTF-8 at byte 412`. The errors to match with `errors.Is`, and `Refusal`, are the same.
2. Expect `ErrInvalid` for a file that repeats a name inside a member this version does not know, and `ErrNotDocument` for one with half a surrogate pair in an escape, such as `\ud800`. Both were read before.

`github.com/cplieger/go/jsonx` is no longer a dependency.

## The census counts TheTVDB's episode ids

`Census` has a seventh count, `TVDBEpisodeIDs`, in JSON `tvdb_episode_ids`. A program that only reads the file changes nothing. If yours publishes the file:

1. Set `TVDBEpisodeIDs` in the floors you pass to `CheckFloors`. At 0, a file could lose every id and pass.
2. Count the release you compare with anew, with `CensusOf` on its `animap.json`. A `census.json` you stored before has no such count, and an absent one reads as 0.
3. Write `Census` literals with field names.

## The census checks are methods

`CheckShrink` and `CheckFloors` are now methods of `Census`, called on the census they judge, so a call names the new census once, before the dot, and the census it is compared with, or the floors, as the argument.

1. Replace `mapread.CheckShrink(prev, cur, acceptShrink)` with `cur.CheckShrink(prev, acceptShrink)`.
2. Replace `mapread.CheckFloors(floors, cur)` with `cur.CheckFloors(floors)`.

`CheckShrink` also judges a count near `math.MaxInt` correctly now. It compared `cur*100` with `prev*90`, and either product wraps for a large enough count (above `math.MaxInt / 100` for `cur`, above `math.MaxInt / 90` for `prev`), so such a release could pass or be refused wrongly. It now compares each count with the least whole count that keeps 90% of `prev`'s, which it computes without multiplying the count. For counts of 0 or more the verdicts are unchanged wherever both products fit in an `int`, and no edit is needed for this.

## Format version 3

mapread now reads format versions 2 and 3, and `Version` is 3, the newest it reads; `Versions` returns both. Version 3 adds where each AniDB episode is on TMDB TV (`Anime.TMDBTVID`, `Run.TMDBTV`, `Episode.TMDBTV`, and the lookups `AtTMDBTV`, `AtTMDBTVEpisodeID` and `TMDBTVShow`) and TheTVDB's other episode orders, DVD, alternate, regional and the rest, never absolute (the document's `TVDB` table, `Run.TVDBOrderOnly`, `Landing.OrderOnly`, and the lookups `Orders`, `InOrder`, `AtOrderSlot` and `OrderOnly`). `Target`, `Placement` and every aired-order lookup answer as before, except for the few TheTVDB episode ids version 3 does not state (an id on a series TheTVDB marked dead, or on a slot whose earlier episode TheTVDB removed), where `AtTVDBEpisodeID` answers nothing and `Placement.ID` is 0. On a version 2 file the new lookups answer nothing.

1. Replace `Routes.TMDBMovies` with `Routes.Films`, one entry per film with the entry's AniDB episodes that are that film, and `Routes.NoFilm`, the number of the entry's AniDB episodes that state no film. To keep the old behaviour, use `Films[0].TMDBMovies` when `len(Films) == 1` and `NoFilm == 0`, and nothing otherwise.
2. Write `Anime`, `Run`, `Document`, `Episode` and `Landing` literals with field names, since those types gained fields.
3. Set `Document.Version` to the version you write wherever your code builds a `Document` for `Encode` with `Version: mapread.Version`: that is now 3, and `Encode` writes the version you name without checking it. A program that keeps writing version 2 sets 2. A program that writes version 3 sets `TVDB` too (an empty list is fine).
4. Use version 4 where a test needs a version this package does not read.
5. Update a test that matches a `*VersionError`'s text: it now says "this reader reads versions 2 to 3".
6. If your program skips a release it saved as refused, instead of through `Refresher`, save with the refusal the reader that judged it, at least `mapread.Version`, and try the release once more when that reader differs or was not saved. Otherwise a build on this version can keep skipping a version 3 release an earlier build refused, for as long as that release is the latest. `Refresher` already does this.
7. Build with JSON v2 on, Go's default: `Encode` writes through `encoding/json/v2`, so a build with `GOEXPERIMENT=nojsonv2` fails.

The dataset still publishes version 2. It publishes version 3 from release vYYYY.MM.DD: an app on `mapread/v0.7.0-dev.1` or earlier refuses that release and every later one until it updates. It can keep using a copy it already saved, if it saves one, and a new install has no data. Update before that release to avoid the gap.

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
