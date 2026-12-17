# mapread

mapread gives a Go program the anime id mapping in animap's `animap.json`: which AniDB episodes an AniList entry is, which episodes AniDB lists with their AniDB episode ids, where each lands on TheTVDB and, in a version 3 file, on TMDB TV and in TheTVDB's other episode orders, and which TMDB movie it is.

It reads, checks and downloads the file in format version 2 or 3, keeps a value built from it on the newest release your program accepts, and answers lookups over it in memory. It depends on two small libraries by the same author, [jsonx](https://github.com/cplieger/go/tree/main/jsonx) for capped streaming JSON and [httpclient/v2](https://github.com/cplieger/go/tree/httpclient/v2.0.0-dev.13/httpclient) for the redirect policy and retry rule, needs Go 1.27.5 or later and is licensed under Apache-2.0.

## Why use it

mapread is built for tools that turn an AniList, AniDB, TVDB or TMDB id into the others, such as a Sonarr or Radarr helper, and must not guess.

- It applies the file's reading rule, so a lookup tells "lands nowhere" from "nothing stated" and from "no row", and flags a placement that rests only on a default.
- Every TVDB placement a lookup answers with (`Episode`, `OnTVDB`, `AtTVDB`, `Series`, `Routes`) names its series, so a special TVDB files under another show is found on that show.
- It gives the TVDB episode id of a placement where the file holds it, and finds the AniDB episodes on a TVDB episode by that id, so a reader whose series is numbered in another order than TVDB's official one can still place an episode.
- It tells an episode AniDB lists, with its AniDB episode id, from a number AniDB does not list, and both from an anime whose list the file does not hold.
- In a version 3 file it places each AniDB episode on TMDB TV (`Episode`, `AtTMDBTV`, `AtTMDBTVEpisodeID`, `TMDBTVShow`) and reads TheTVDB's other episode orders, DVD, alternate, regional and the rest (`Orders`, `InOrder`, `AtOrderSlot`, `OrderOnly`), so an episode of a series numbered in one of them can be placed by its slot or by its TVDB episode id.
- It shows ambiguity instead of hiding it: a TVDB or TMDB TV episode or a TMDB movie returns every AniDB episode on it.
- It refuses a file of a version other than 2 and 3 or of the earlier version 2 shape, or one that breaks a rule listed under [Decode rules](#decode-rules), with errors a caller can match, so a caller keeps its last good copy.
- It downloads a release at one tag only when GitHub's record shows the release and both its files made by a workflow in the repository (`github-actions[bot]`), and checks the file against its `.sha256` sidecar and the record's digest, with redirects allowed only to GitHub's hosts over HTTPS.
- `Refresher` keeps a value built from the file, such as an `Index`, on the newest release your program accepts. It remembers a release it refused and what judged it, so it downloads that release again only once your build, the caps or the format version change. It tries a request up to three times when the answer is transient and keeps what you hold when a refresh fails. It returns as soon as your context ends and puts no part of a request URL in its errors, because a release asset's URL carries a signed query.
- A program that publishes the file can run the checks animap's own releases pass. `CensusOf` counts six populations, `CheckShrink` refuses a release that keeps under 90% of one or drops one to 0, and `Sidecar` and `ParseSidecar` write and strictly read the `.sha256` file.
- Decoding streams the file under caps the caller sets, and every lookup returns a copy.

Read the file with `jq` instead if you need a one-off answer from a shell.

## Install

```sh
go get github.com/cplieger/animap/mapread@latest
```

Before you move to a newer version, read [docs/migrating.md](docs/migrating.md) for the edits each breaking change needs.

## Usage

```go
r := &mapread.Refresher[*mapread.Index]{
	Source:  mapread.Source{Repo: "cplieger/animap"},
	Client:  &http.Client{Timeout: 2 * time.Minute},
	Build:   func(f *mapread.Fetched) (*mapread.Index, error) { return mapread.NewIndex(f.Document), nil },
	BuildID: "myapp 1.4.0", // your app's version: each upgrade tries a refused release once more
}

next, x, out, err := r.Refresh(ctx, held)
switch out {
case mapread.Loaded:
	index = x // the new copy replaces the held one
case mapread.Rejected, mapread.StillRefused:
	log.Printf("staying on %q: %v", next.Tag, err)
case mapread.Failed:
	if se, ok := errors.AsType[*mapread.StatusError](err); ok && se.RateLimited() {
		wait = se.RetryAfterHint() // GitHub asks you to wait at least this long
	}
	log.Printf("keeping %q: %v", next.Tag, err)
}
held = next // persist it beside the copy it describes

e, ok := index.Entry(21) // AniList 21
if ok {
	for _, s := range index.TVDBSeasons(e) {
		fmt.Println(s.Series, s.Seasons)
	}
}
```

`Refresh` asks for the latest release. It returns `Unchanged` when that release is `held.Tag`, and `StillRefused` when `held` records it as refused by the same `Reader`: this package's format version, the decode caps and your `BuildID`. Otherwise it downloads and verifies the release and hands it to `Build`. `Loaded` returns your value, and `Rejected` records the refusal in `next`. `Failed` and `StillRefused` return `held` as it was. Persist `Held` as JSON beside your copy. Pass a `Held` with an empty `Tag` when you have lost the copy: the latest release then loads, even when it is the held one. Refresh never downloads an older release, so while the latest is one this Reader refused you hold no value until a release it accepts is published. `ExampleRefresher` shows a daily loop.

`Refresh` calls `Source.Latest`, then `Release.Fetch`, and a program that keeps its own state can call them directly. `Latest` reads only the redirect GitHub answers for the latest release, so comparing its tag with the one you hold costs one request, or two when the repository was transferred or renamed and its old name redirects to the new one. `Fetch` makes three: the release's record on the GitHub REST API (`api.github.com`), then the sidecar and the asset. The record is read unauthenticated, within GitHub's 60 requests an hour per address, so a client that pins its egress hosts must allow `api.github.com` beside `github.com` and GitHub's asset hosts. `Fetch` refuses with `ErrProvenance` a release the record does not show created by `github-actions[bot]`, the account a publishing workflow works as, or whose `animap.json` and sidecar that account did not upload, a record that gives `animap.json` no sha256 digest, and an `animap.json` that is not the bytes that digest names: a release or a file uploaded by hand or with a personal token is not taken, whatever its checksum. The check proves that a workflow in the repository made the release, not which workflow. A program that calls them itself remembers a tag as refused only when `Refusal` names a sentinel, never because the error carries a `*StatusError`: a plain failed status, a failed transfer, a release record that does not arrive whole or a cancellation says nothing about the release, and the same tag may download at the next refresh, while an `ErrRedirect` or `ErrRelease` refusal may also carry the `*StatusError` of the answer it judged. A rate-limited answer (`StatusError.RateLimited`) asks you to wait at least its `RetryAfterHint`. The package examples show `TVDBSeasons`, `AtTVDB`, `AtTVDBEpisodeID` and `Episode` over a small version 2 file, and `go test` keeps them true.

A program that publishes the file checks it before releasing it. `CheckShrink(prev, mapread.CensusOf(doc), acceptShrink)` compares its census with the census of the release it replaces, and `CheckFloors(floors, cur)` compares it with floors you choose when there is no release to compare with. `Sidecar(sha256.Sum256(b))` is the `animap.json.sha256` file to upload beside it. `Refresher` compares no census, because the publisher has run the check before the release exists, and a shrink it accepted on purpose reaches every reader.

## How a lookup reads an episode

An anime row lists runs of AniDB episodes of one kind. A run's `tvdb` lists the TVDB episodes its first episode lands on, each on the row's `tvdb_id` unless the target names its own `series`, and each later episode of the run lands one episode on. A target's `episode_ids`, when present, are the TVDB episode ids of those episodes, one per episode of the run; a target without them has none the file holds. A run with `"tvdb": []` lands nowhere on TVDB, and a run with no `tvdb` member states nothing there. A run's `tmdb_movies` are the TMDB movies each of its episodes is, several ids being aliases of one work; a run without it states no movie.

In a version 3 file a TVDB target takes one of two forms. A target in record form holds `episode_ids` and no `season` or `episode`: its episodes are those TVDB records, and mapread fills `Season` and `Episode` from the aired slot the file's `tvdb` table gives the first record, so `Target`, `Placement` and every aired-order lookup read it as they read a version 2 target. A target in slot form holds `season` and `episode` and no ids. A run's `tmdb_tv` lists the TMDB TV episodes its first episode is, each on the row's `tmdb_tv_id` unless the target names its own `show`, with one TMDB episode id per episode of the run, and each later episode of the run is one episode on; `"tmdb_tv": []` is on no TMDB TV episode, and a run with no `tmdb_tv` states nothing there, whether or not the row has a `tmdb_tv_id`. A run's `tvdb_order_only` lists TVDB records only a non-official order of a series places, one per episode of the run, on the row's `tvdb_id` unless the object names its own `series`. The `tvdb` table holds, for each TVDB series the file names, its episode orders, the official (aired) order first, or marks the series dead at TheTVDB.

An episode no run names lands nowhere on TVDB and is no movie when its number is from 1 to the kind's `last`, or when the row holds AniDB's list (`episodes_listed`); past `last` on a row without the list, the file does not place it. An anime with no `tvdb_id` is on TVDB only where a run lands, on the series its targets name. `Episode` applies this rule and gives TVDB a `Statement` in one of three states, `Lands` with its placements, `Nowhere` or `Unstated`, or none when the episode is off TVDB; only `Lands` carries placements. A `Placement` is not a row's `Target`: it names its series, never 0, and carries its TVDB episode id, 0 when the file holds none, and its default flag. Every other lookup applies the same rule.

On a version 3 file `Episode` also gives TMDB TV a `TMDBStatement` in the same three states: `Lands` with its placements, each naming its show, never 0, and its TMDB episode id, `Nowhere` for `[]`, and `Unstated` for a run with no `tmdb_tv` or an episode no run covers. It is nil on a version 2 file, where every TMDB TV and order lookup answers nothing.

`Episode` also says what AniDB's list holds. `Listed` is an episode AniDB lists, with its AniDB episode id in `ID`. `NotListed` is a number AniDB does not list on an anime whose list the file holds, and `ListingUnknown` an anime whose list the file does not hold. It returns false for a reference that names no episode (an unknown kind or a number below 1), for an anime with no row, or for a number outside the anime's runs and past its `last` when the file holds no list for it. `Episodes`, `AtTVDB`, `AtTVDBEpisodeID`, `AtTMDBTV`, `AtTMDBTVEpisodeID` and `AtTMDBMovie` give each AniDB episode's id beside it, 0 where AniDB does not list it.

`AtTVDBEpisodeID` answers a record a target names with every AniDB episode on its aired slot, and a record only `tvdb_order_only` names with the episodes that are it, `OrderOnly` true; any other id answers nothing, so does a record on an aired slot several records share, which no target names by id. `InOrder` gives every slot at which an order places a record, `AtOrderSlot` the AniDB episodes on an order's slot with the record each comes by, and `OrderOnly` an episode's order-only records.

`Routes` gives the ids an entry reaches. Its TVDB series are, per part, the series its episodes land on, in landing order, or the anime's `tvdb_id` when none of them lands. Its `Films` are the films its AniDB episodes state, one per work, each with the entry's AniDB episodes that are it, in entry order, and `NoFilm` counts its AniDB episodes that state no film, each AniDB episode of a combined entry episode on its own. The lookup states the facts and the caller picks the route: an entry with one film and `NoFilm` 0 is wholly that film. `Movies` lists the distinct works of an entry's episodes, and `Anime.TVDBSeries` every series an anime's episodes may land on, its `tvdb_id` first.

## Decode rules

`Decode` refuses a document, with `ErrInvalid` unless another error is named, when:

- its `version` is an integer other than 2 and 3 (`ErrVersion`, carrying a `*VersionError` with the version found), its `sources` names a member of the earlier version 2 shape, `anime_offline_database`, `anime_lists`, `anidb_mirror` or `overlay` (`ErrVersion`, with no `*VersionError`; those four names are retired and never name a `sources` member again), or its members are not `version`, `generated_at`, `sources`, `attribution`, `anime` and `entries` in that order, each once, followed on version 3 by `tvdb` (`ErrNotDocument`, as for a missing or null `anime` and a `version` that is null or not an integer); a member it does not know is skipped at every level, and a key repeated in one object, case-insensitively, is refused;
- it is not UTF-8 (`ErrNotDocument`), a known member is null or of another JSON type, an integer is not written with digits alone, or an episode number or count is below 1 or a season below 0;
- `generated_at` is not an RFC 3339 time in UTC, `sources.mapping.revision` is empty or over 100 bytes, `sources.anidb.titles_dump` is not a calendar date written `yyyy-mm-dd`, or the attribution's licences are not `ODbL-1.0` and `DbCL-1.0`;
- the anime are not ascending by `anidb_id`, a row has no `anidb_id` or one below 1 or carries nothing besides its id, `type` is not one of `TV`, `MOVIE`, `OVA`, `ONA`, `SPECIAL` and `UNKNOWN`, `tvdb_id` is below 1, `mal_ids` is empty, not ascending, repeats an id or holds an id below 1, `last` or `episodes` is empty, or an episode number, count or season is above 1,048,576;
- the runs are not ascending by kind (regular, special, credit, promotion, parody, other) and start, overlap, or two consecutive runs continue each other: the next number, AniDB listing both or neither, targets that keep their series, season and default flag one episode on and hold `episode_ids` on both or neither (on version 3, a record-form target's next aired slot), `tmdb_tv` stated alike (absent, `[]` or targets that keep their show and season one episode on), `tvdb_order_only` stated alike on the same series, and equal `tmdb_movies`, which must be written as one run;
- a run lacks `kind`, `start` or `end`, starts after its end, lists AniDB episode ids on a row without `episodes_listed`, not one per episode or below 1, ends past its kind's `last` (only a regular run of listed episodes stating none of `tvdb`, `tmdb_movies`, `tmdb_tv` and `tvdb_order_only` may), or lists no AniDB episode and states no landing: its `tvdb` is `[]`, or absent on a row with no `tvdb_id`, it has no `tmdb_movies`, and its `tmdb_tv` is `[]` or absent (`tvdb_order_only` is no landing);
- a run's `tmdb_movies` is empty, not ascending, repeats an id or holds an id below 1;
- on version 2 a target lacks `season` or `episode`, and on version 3 a target is neither in record form (`episode_ids`, no `season`, no `episode`) nor in slot form (`season` and `episode`, no `episode_ids`); a run's targets are not ascending by series (the target's `series`, else the row's `tvdb_id`), season and episode, each once, a record-form target's season and episode being its aired slot; a target's `series` is below 1 or is the row's `tvdb_id`; on a row with no `tvdb_id`, `tvdb` is `[]` or a target has no `series`; `default` is present and not true; a target's last landing is above 1,048,576; or a target's `episode_ids` are not one per episode of its run or hold an id below 1;
- one TVDB episode (series, season and episode) has two TVDB episode ids, or one id names two TVDB episodes, in any rows;
- on version 2, a row has `tmdb_tv_id`, a run has `tmdb_tv` or `tvdb_order_only`, or the document has `tvdb`: those names are version 3's;
- on version 3, `tmdb_tv_id` or a TMDB target's `show` is below 1, or a `show` is the row's `tmdb_tv_id`; on a row with no `tmdb_tv_id` a TMDB target has no `show`; a TMDB target lacks `season`, `episode` or `episode_ids`, its ids are not one per episode of its run or hold an id below 1, or its last landing is above 1,048,576; a run's TMDB targets are not ascending by show (the target's `show`, else the row's `tmdb_tv_id`), season and episode, each once; or `tmdb_tv` is null;
- one TMDB TV episode (show, season and episode) has two TMDB episode ids, or one id names two TMDB TV episodes, in any rows; several AniDB episodes may name the same pair;
- on version 3, `tvdb_order_only` is empty, an object lacks `episode_ids` or its ids are not one per episode of its run, an object's `series` is below 1 or is the row's `tvdb_id`, or a run's objects are not ascending by series (as for targets) and first id, or two of them name one record for the same episode; or an order-only record is not in a non-official order of its series' live row in `tvdb`, or is in that row's official order;
- on version 3, a record-form target's records are not all in the official order of its series on a live row, each the only record of its slot there, at consecutive episodes of one season;
- the `tvdb` rows are not ascending by `series`, each once, a row is named by no anime row's `tvdb_id`, target or order-only object, or a row is neither live (`orders`, no `dead`, no `merged_into`) nor dead (`dead`, no `orders`, no `orders_incomplete`), or its `merged_into` is below 1 or its own series;
- a live row's `orders` do not start with the official order and follow it ascending by type id, a type or a type id repeats, or an order is the absolute order; an order lacks `type` or `id`, its `id` is below 1, or its `type`, `name` or `alternate_name` is empty; the official order has `records`, another order has `records` without `episodes` or `episodes` without `records`, or its `records` is not what its records are (`aired` when all are in the official order, `own` when none are, `mixed` otherwise); or `orders`, `seasons`, a season's `ids` or a run's `episode_ids` is empty;
- a season, episode or count in `tvdb` is above 1,048,576, or a run there ends above it; an order's seasons are not ascending, a season's `ids` are not ascending or hold an id another season of the document holds, a season's `episodes` is not the number of episodes its runs place, the runs place an episode in a season `seasons` does not list, or a season has no placements and no `ids`; an order's runs are not ascending by season, episode and first record, a run continues the one before it, or a run of several records covers a slot that holds several records, each of which is its own run; or a record sits twice in the official order, or in two rows;
- an entry has no `anilist_id` or one below 1, the entries are not ascending by it, `ids` is empty, or `ids.anidb` or `ids.mal` is empty, not ascending and unique, or holds an id below 1;
- a part lacks `anidb_id` or `kind`, names an anime with no row, has one of `start` and `end`, starts after its end, ends past its anime's `last`, or is `combined` but not regular with no range; or `parts` is empty;
- it is over a cap (`ErrTooLarge`).

It does not check an entry's parts against its `ids.anidb`.

## API

- `Decode` reads a document under `Limits`: a zero field takes its `DefaultLimits()` value: 32 MiB, 131,072 rows per table, 256 KiB per row, and 2,097,152 AniDB episodes named by the entries' parts and as many named by the runs' `tmdb_movies`, counted once per movie. It refuses a document that is not UTF-8 with `ErrNotDocument`. `Version` is the newest format version this package reads, and `Versions` returns each version `Decode` reads. `Encode` writes the canonical form of the version `Document.Version` names, a record-form target with no season or episode on version 3. It checks nothing and has no default version: a program that builds a `Document` sets `Version` to the version it writes and, on version 3, sets `TVDB` (`[]` for no row). `ContentHash` is the SHA-256 of the version, attribution, anime and entries, and on version 3 the `tvdb` table, so `generated_at` and `sources` never change it. `Limits` is written in JSON as `max_document_bytes`, `max_rows`, `max_row_bytes` and `max_episodes`, the form a persisted `Reader` holds.
- `Source.Latest` and `Release.Fetch` download and verify a release. `Fetched.Bytes` is the document's size as downloaded, and `Fetched.SHA256` the sum its sidecar names.
- `Refresher[T]` needs a `Client` and a `Build`, and takes `Source`, `Limits` and `BuildID`. `Refresh(ctx, held)` returns the `Held` to keep, the value, an `Outcome` (`Unchanged`, `Loaded`, `StillRefused`, `Rejected` or `Failed`) and the cause. `Held` holds the `Tag` your value came from and the latest `Refused` release, with its `Reason` and the `Reader` that refused it. A `Reason` is `provenance`, `redirect`, `release`, `checksum`, `version`, `too_large`, `not_document` or `invalid`, after the sentinel it matches, or `build` for an error from `Build`, which `Refresh` wraps in `ErrBuild`. `StillRefused` answers with a `*RefusedError` that matches its reason's error. A `Latest` answer refused with `ErrRelease` is `Failed`, matches `ErrRelease` and records nothing, since no release was judged. `Refresh` tries each request up to three times when the answer is transient, and retries no refusal and no rate limit. A `*StatusError` in its error is a copy with an empty `URL`, which reads `HTTP <code>`, and a transport's own error is replaced by its cause, such as `request failed (timeout)`. `httpclient.CauseOf` reads that cause back from the error, and `errors.Is` matches `syscall.ECONNREFUSED`, `syscall.ECONNRESET` or `os.ErrDeadlineExceeded` for a refused connection, a reset or a timeout.
- `Census` holds six counts, written in JSON as `entries`, `entries_with_parts`, `rows_on_tvdb`, `episodes_on_tvdb`, `episodes_with_movies` and `anidb_episode_ids`, and `CensusOf` counts them in a decoded document. `CheckShrink(prev, cur, acceptShrink)` refuses a count below `KeepPercent`, 90%, of `prev`'s, compared in whole numbers as `cur*100 < prev*90`. `acceptShrink` lifts only that rule, and a count `prev` holds never falls to 0, even with it. `CheckFloors(floors, cur)` refuses a count below the floor you pass, with no override. Both return a `*ShrinkError` for the first failing count in that order, with its `Population`, `Was`, `Now`, `Extinct` and `Floor`, and it matches `ErrShrunk`. `Refusal` returns nil for `ErrShrunk`, which judges a file before it is published.
- `AssetName` and `SidecarName` are a release's two file names. `Sidecar(sum)` is `sha256sum`'s line for `animap.json`, 64 lower-case hex digits, two spaces and the name, which `sha256sum -c` checks. `ParseSidecar` accepts only that line, its final newline optional, and refuses anything else with `ErrChecksum` without quoting it. It reads all it is given, so cap the read yourself. `Fetch` reads a release's sidecar with it.
- `NewIndex` and its lookups: `Entry`, `Anime`, `Episodes`, `Episode`, `Routes`, `Movies`, `OnTVDB`, `TVDBSeasons`, `AtTVDB`, `AtTVDBEpisodeID`, `AtTMDBMovie` and `Series`, and on a version 3 file `AtTMDBTV`, `AtTMDBTVEpisodeID`, `TMDBTVShow`, `Orders`, `InOrder`, `AtOrderSlot` and `OrderOnly`, which answer nothing on a version 2 file. `OnTVDB` reads one entry episode on TVDB, on each series it lands on and on its anime's own series, where an episode filed only elsewhere lands on no season; its `On` answers for any series, and an entry episode one of whose AniDB episodes has an `Unstated` statement reads as unstated on every series it does not land on, never as fully stated there, while one off TVDB reads as landing nowhere there. `TVDBSeasons` groups those readings on every series one of the entry's episodes names, counting every entry episode on each: an entry episode rests on a default on a season when any of its AniDB episodes lands there by default. `AtTVDBEpisodeID` finds every AniDB episode on the TVDB episode an id names, as `AtTVDB` does there, and on a version 3 file the episodes that are a record only `tvdb_order_only` names, sorted as `AtTVDB`. `Part.Identity` tells the part that is a whole anime.
- Errors to match with `errors.Is`: `ErrVersion` (with `*VersionError` naming the version found, none for the earlier version 2 shape), `ErrNotDocument`, `ErrInvalid`, `ErrTooLarge`, `ErrChecksum`, `ErrRelease`, `ErrRedirect` and `ErrProvenance`. Each refuses the release or its document, and `Refusal` returns the one an error matches, the first of `ErrProvenance`, `ErrRedirect`, `ErrRelease`, `ErrChecksum`, `ErrVersion`, `ErrTooLarge`, `ErrNotDocument` and `ErrInvalid`, or nil. `ErrProvenance` is a release GitHub does not report as created by `github-actions[bot]`, an `animap.json` or sidecar it does not report uploaded by that account, each listed once, a record that gives `animap.json` no sha256 digest, or an `animap.json` whose bytes are not the ones that digest names. `ErrRelease` is a tag that is not a dated data release, a release record naming another tag or none, or over 1 MiB, a `Latest` 302 to anything else or with a `Location` that is missing or does not parse, and a repository move `Latest` cannot follow; `ErrRedirect` is a `Fetch` redirect off HTTPS, or to a host other than the API's for the record and other than the source's and GitHub's asset hosts for the assets. A redirect refusal and a `Latest` 302 or move carry the answer's `*StatusError`; a chain past five hops is no `ErrRedirect` but the last hop's plain `*StatusError`.
- Every other failed HTTP status, a redirect `Fetch` did not follow included, is a plain `*StatusError` with its URL and code, for `errors.As`, and refuses nothing. `IsTransient` is true for a 408 and a 5xx other than 501, 505, 506, 508, 510 and 511, so httpclient's `IsTransient` retries it; `RateLimited` is true for a 429 and a 403 carrying `Retry-After` or `X-RateLimit-Remaining: 0`, as GitHub marks a rate limit, and neither is transient; `RetryAfterHint` is the wait such an answer names in `Retry-After` or `X-RateLimit-Reset`, at most 60 seconds. A 200 refused for its content, an empty, truncated or failed read, a release record that does not decode and a cancellation carry no `*StatusError`, and only the content refusal matches a sentinel. A URL in an error has no userinfo, query or fragment, and a refused `Source.Base` is not quoted.

Decoding holds the whole document and its index in memory: set `Limits.MaxDocumentBytes` to what your memory allows.

The full reference is on [pkg.go.dev](https://pkg.go.dev/github.com/cplieger/animap/mapread).

## Contributing

See [CONTRIBUTING.md](../CONTRIBUTING.md).

## Disclaimer

This project is built with care and follows security best practices, but it is intended for personal / self-hosted use. No guarantees of fitness for production environments. Use at your own risk.

This project was built with AI assistance. The human maintainer defines architecture, supervises implementation, and makes all final decisions.

## License

Apache-2.0. See [LICENSE](LICENSE).
