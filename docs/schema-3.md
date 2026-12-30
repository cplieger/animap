# animap.json schema, version 3

This page describes version 3 of `animap.json`. The first member of a file, `version`, says which version it has. A machine-readable copy is [animap.schema-3.json](animap.schema-3.json), a JSON Schema (draft 2020-12). The Go module [mapread](../mapread/README.md) reads both versions.

Version 3 has every member of [version 2](schema.md), with the same meaning. It adds three things:

- where each AniDB episode is on TMDB's TV shows
- TheTVDB's other episode orders, such as DVD order
- a mark for an AniDB episode that is only a part or a repeat of an episode or a film

## New members

| Where | Member | Type | Meaning |
| --- | --- | --- | --- |
| top level | `tvdb` | array | TheTVDB's episode orders, one row per series, by `series`. It follows `entries`. See [Episode orders](#episode-orders). |
| anime row | `tmdb_tv_id` | integer | The TMDB TV show most of the anime's episodes are on. Every TMDB target without its own `show` is on it. |
| run | `tmdb_tv` | array of TMDB targets | Where the episodes are on TMDB's TV shows. `[]` means they are on none. Absent means nothing is stated. See [TMDB targets](#tmdb-targets). |
| run | `tvdb_order_only` | array | TheTVDB episode ids of the run that only another order than the official one places. See [Order-only episodes](#order-only-episodes). |
| run | `tmdb_movies_share` | string | How much of the run's `tmdb_movies` each episode is. See [Parts and repeats](#parts-and-repeats). |
| target of `tvdb` | `share` | string | How much of the TheTVDB episode each episode is. |

## TMDB targets

A TMDB target has the form of a TheTVDB target. Episode `start` plus `i` of the run is season `S`, episode `E` plus `i` of the show, in TMDB's default order.

```json
{ "kind": "regular", "start": 1, "end": 2,
  "anidb_episode_ids": [ 1001, 1002 ],
  "tvdb": [ { "season": 1, "episode": 1, "episode_ids": [ 9001, 9002 ] } ],
  "tmdb_tv": [ { "season": 1, "episode": 1, "episode_ids": [ 50001, 50002 ] } ] }
```

| Field | Type | Meaning |
| --- | --- | --- |
| `show` | integer | The TMDB TV show the target is on, when it is not the row's `tmdb_tv_id`. It is never the row's `tmdb_tv_id`, and on a row with no `tmdb_tv_id` every target has one. |
| `season`, `episode` | integer | The season, 0 for specials, and the episode `start` is. |
| `episode_ids` | array of integers | One TMDB episode id per episode of the run, `start` first. A TMDB target always has them. |
| `share` | string | How much of the TMDB episode each episode is. |

An episode that no run covers has nothing stated on TMDB. Only `"tmdb_tv": []` says that an episode is on no TMDB TV show.

One TMDB episode has one episode id in the whole file, and one id names one TMDB episode. Several AniDB episodes can name the same one.

## Parts and repeats

Several AniDB episodes can be one episode elsewhere, such as five short episodes shown in one broadcast. AniDB can also list a repeat as an episode of its own.

| `share` | It means |
| --- | --- |
| absent | the AniDB episode is the whole episode or film |
| `part` | it is one of several AniDB episodes that together are the episode or film |
| `repeat` | it is a repeat of the episode or film, such as a rebroadcast |

`share` on a target speaks of that target alone. `tmdb_movies_share` speaks of the run's `tmdb_movies` and appears only beside them. A program that looks for the whole file of an episode leaves out what is marked `part`.

## Episode orders

TheTVDB can list the same episodes of a series in several orders. The file's targets use the official order, which is the order of broadcast. The table `tvdb` has rows only for series that the file names. A series has a row with `orders` when one of its targets has `episode_ids` or an order-only object names it. Any other series can have no row.

| Field | Type | Meaning |
| --- | --- | --- |
| `series` | integer | The TheTVDB series. |
| `orders` | array of orders | The series' orders, the official one first, then by `id`. TheTVDB's absolute order is left out. |
| `orders_incomplete` | `true` | The series has another order that the file could not read. |
| `dead` | `true` | TheTVDB removed the series. A dead row has no `orders`. |
| `merged_into` | integer | On a dead row, the series that took its place, when TheTVDB names one. |

An order has these fields:

| Field | Type | Meaning |
| --- | --- | --- |
| `type`, `id` | string, integer | TheTVDB's name for the kind of order, such as `official`, `dvd` or `regional`, and its id. |
| `name`, `alternate_name` | string | TheTVDB's name of the kind, and the series' own name for the order. |
| `records` | string | On an order other than the official one: `aired` when the official order has all its episodes, `own` when it has none of them, `mixed` otherwise. It appears only beside `episodes`. |
| `seasons` | array | The order's seasons, ascending: `season`, `ids` (TheTVDB's season ids) and `episodes`, the number of episodes the order places there. |
| `episodes` | array | Where the order places episodes: `season`, `episode` and `episode_ids`. The first id is at `episode`, and each later one is an episode on. |

### Reading another order

To find AniDB's episode for season 2, episode 1 of the DVD order:

1. In the series' row, take the order whose `type` is `dvd`.
2. In its `episodes`, find the run that covers season 2, episode 1, and take the id there. Several runs can cover one episode, and then each has an id for it.
3. When a target of any anime run holds the id, it gives the episode's place in the official order. Every target at that place is an answer, with `episode_ids` or without.
4. When no target holds the id, the runs whose `tvdb_order_only` holds it are the answer. When none does, the file does not say which AniDB episode it is.

The AniDB episode is the run's `start` plus the number of episodes from the start of the target, or of the list, to the one you look for.

### Order-only episodes

Some TheTVDB episodes stand in another order and not in the official one, such as an episode cut in two for the DVD. An object of `tvdb_order_only` holds one such TheTVDB episode id per episode of the run, `start` first, in `episode_ids`. It has a `series` when that is not the row's `tvdb_id`. It is no place in the official order, so it does not count as a landing.

### Targets and the table

A target's `episode_ids` name episodes of the table. The official order of the series has each id at the target's season and episode. Where TheTVDB has several episodes at one place, a target there has no `episode_ids`.

## Order and checks

The rules of [version 2](schema.md#order-and-checks) hold for version 3 too. The first three below widen a rule of version 2.

- The JSON Schema cannot state these rules of version 3, which mapread checks when it reads:
  - `tvdb` last of the top-level members, after `entries`
  - a run of regular episodes past `last` with none of `tvdb`, `tvdb_order_only`, `tmdb_tv` and `tmdb_movies`
  - every run maximal, where two runs are one only if their TMDB targets also keep show, season and `share` and move on by one episode, their order-only objects keep the series, and their other marks are equal
  - a TMDB target's `show` other than its row's `tmdb_tv_id`, and on a row with no `tmdb_tv_id`, a `show` on every TMDB target
  - an order-only object's `series` other than its row's `tvdb_id`, and on a row with no `tvdb_id`, a `series` on every object
  - one id per episode of its run in a TMDB target and in an order-only object
  - one TMDB episode id per TMDB episode, and one TMDB episode per id, across the rows
  - the order of the TMDB targets, by show, season and episode, of the order-only objects, by series and first id, and in `tvdb` of the rows, of the orders after the first, of the seasons and of the runs
  - every TMDB target and every run of an order at most 1,048,576 at its last episode
  - every id of a target's `episode_ids` in the official order of its series, at the target's place and alone there
  - every order-only id in another order of its series and not in the official one, and no id twice for one episode
  - every row of `tvdb` for a series that an anime row, a target or an order-only object names
  - `merged_into` other than the row's own series
  - each `type` and each `id` of an order once in a row
  - `records` true to the order's episodes
  - a season's `episodes` equal to the number its runs place, and every run in a season that `seasons` lists
  - every run of an order maximal, and at a place with several episodes, a run for each
  - an episode id once in the official order and in one row only, and a season id once in the file

## When a release changes

The `content_hash` of a version 3 release covers `tvdb` too, beside the members it covers in [version 2](schema.md#when-a-release-changes).

## Size

A version 3 file built from the data of 28 December 2026 has 17.7 MB. It places 140,888 AniDB episodes on TMDB's TV shows.
