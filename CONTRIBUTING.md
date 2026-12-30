# Contributing to animap

The [shared rules](https://github.com/cplieger/.github/blob/main/CONTRIBUTING.md) apply here, apart from their release table.

## Scope

The mapping is kept in a private database, not in this repository, so a correction is an issue rather than a pull request. Fill in [the form for a wrong match](https://github.com/cplieger/animap/issues/new?template=mapping.yml) with the address of the anime at AniList or AniDB, and the episode if you know it.

A weekly run reads the address and the episode and checks those matches again. When it is done, a comment says how many it checked and how many changed, and the issue is closed. That takes one to five weeks. A run takes up to three reports from each person, and the others wait for the next run.

An app can link to the form with the fields filled in, for example `https://github.com/cplieger/animap/issues/new?template=mapping.yml&anime=https://anilist.co/anime/21&episode=4`.

## Rules

A new or changed field in `animap.json` lands in one change in every place that describes it:

- the types in `mapread`, with their check in `mapread`'s decoder
- `docs/animap.schema.json`
- `docs/animap.schema-3.json`
- `docs/schema.md`
- `docs/schema-3.md`
- the README's [API](README.md#api) list, and `mapread/README.md` when a lookup changes

The file is built with `mapread`'s encoder, so a format change reaches the file only after a `mapread` release. The tests compare the JSON Schema's member names with the types, and the schema with the decoder over `mapread`'s fixtures, but nothing catches stale prose in either page.

## Checks

Pull request CI never reads the published export. Before you merge a change to a path that starts the [publish workflow](.github/workflows/publish.yaml), run a dry run from the repository root with Go, `jq` and an authenticated `gh` CLI:

```sh
DRY_RUN=1 ANIMAP_EXPORT_TOKEN=<token> sh scripts/publish.sh
```

The token needs read access to the mapping database's releases. The dry run downloads the latest export, checks its checksum, verifies it against the latest release and prints the tag and notes it would publish, without releasing. `EXPORT_TAG` reads another export release, `ACCEPT_STALE=1` accepts an export older than the bounds, and `ACCEPT_SHRINK=1` a count under 90% of the latest release. Both need a `REASON`. `APPROVED_SHA256` names the one export that may be in another version of the format than the latest release. A manual run of the publish workflow with `dry_run` does the same in CI.

Without it, a change that fails a check merges green. Every publish run after the merge then fails, and the previous release stays the latest.

## Releases

Commit types cut no release here, although the repository carries the synced `cliff.toml`. The `mapread` Go module is released by a `mapread/vX.Y.Z` tag on `main`, never as a GitHub release, so the latest release stays the data file.
