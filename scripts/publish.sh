#!/usr/bin/env bash
# Publishes the latest mapping export as this repository's dated
# release of animap.json. Written for bash and for dash, Ubuntu's sh (both
# take set -o pipefail), so `sh scripts/publish.sh` runs it too.
#
# Usage: publish.sh [download DIR | release DIR]
#   download DIR  download the export into DIR
#   release DIR   verify the export in DIR, its checksum file included, and
#                 release it with the checksum file verify writes
#   (none)        both, through a temporary directory

# download reads ANIMAP_EXPORT_TOKEN, a token that reads the export
# repository's releases, and EXPORT_TAG (optional), the export release to
# read, by default that repository's latest release.

# release reads, all optional but GITHUB_SHA:
#   ACCEPT_SHRINK=1 or true  pass -accept-shrink to verify
#   ACCEPT_STALE=1 or true  pass -accept-stale to verify
#   REASON  why, required with either, which the release notes carry
#   APPROVED_SHA256  the sha256 of the one export allowed to be in another
#     version of the format than the latest release
#   DRY_RUN=1  stop before releasing; unset or empty is 0, and
#     any value but 0 or 1 is read as 1
#   GITHUB_OUTPUT  the file a dry run adds to: changed=true when it would
#     release, unproven=true when the export is released already and this
#     repository holds no attestation of it
#   GITHUB_SHA  the commit to tag; a dry run defaults to HEAD
set -euo pipefail

# take_export_token moves ANIMAP_EXPORT_TOKEN into an unexported variable
# before the script spawns anything, so only export_gh hands it to a command.
# The unset first drops an export attribute the name may have inherited.
take_export_token() {
  unset publish_export_token
  publish_export_token=${ANIMAP_EXPORT_TOKEN:-}
  unset ANIMAP_EXPORT_TOKEN
}
take_export_token

EXPORT_REPO=cplieger/animap-source
REPO="${GITHUB_REPOSITORY:-cplieger/animap}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
LATEST_URL="https://github.com/${REPO}/releases/latest/download/animap.json"

# read_switch prints 1 when $2, the value of the variable $1, is on and 0
# when it is off, and stops the run on a value it cannot read.
read_switch() {
  case "$2" in
    '' | 0 | false) echo 0 ;;
    1 | true) echo 1 ;;
    *)
      echo "publish: ERROR $1 is neither 1, true, 0, false nor empty" >&2
      exit 1
      ;;
  esac
}

bad_approval() {
  echo "publish: ERROR APPROVED_SHA256 is not a sha256 in lower-case hex" >&2
  exit 1
}

# read_options reads DRY_RUN, ACCEPT_SHRINK, ACCEPT_STALE and REASON.
# DRY_RUN decides whether a release is created, so a value it cannot read
# creates none; an override it cannot read, or one with no reason, stops the
# run.
read_options() {
  case "${DRY_RUN:-0}" in
    0 | 1) DRY_RUN="${DRY_RUN:-0}" ;;
    *)
      echo "publish: WARNING DRY_RUN is neither 0 nor 1, so this is a dry run" >&2
      DRY_RUN=1
      ;;
  esac
  ACCEPT_SHRINK=$(read_switch ACCEPT_SHRINK "${ACCEPT_SHRINK:-}") || exit 1
  ACCEPT_STALE=$(read_switch ACCEPT_STALE "${ACCEPT_STALE:-}") || exit 1
  APPROVED_SHA256=${APPROVED_SHA256:-}
  case "$APPROVED_SHA256" in
    '') ;;
    *[!0-9a-f]*) bad_approval ;;
    *) [ "${#APPROVED_SHA256}" -eq 64 ] || bad_approval ;;
  esac
  # One line, as the release notes print it.
  REASON=$(printf '%s' "${REASON:-}" | tr -s '[:space:]' ' ' | sed 's/^ //; s/ $//')
  if [ "$ACCEPT_SHRINK$ACCEPT_STALE" != 00 ] && [ -z "$REASON" ]; then
    echo "publish: ERROR ACCEPT_SHRINK and ACCEPT_STALE need REASON, the reason the release notes give" >&2
    exit 1
  fi
}

export_gh() {
  GH_TOKEN="$publish_export_token" gh "$@"
}

export_tag() {
  if [ -n "${EXPORT_TAG:-}" ]; then
    et_tag=$EXPORT_TAG
  else
    et_tag=$(export_gh api "repos/${EXPORT_REPO}/releases/latest" --jq .tag_name) || exit 1
  fi
  case "$et_tag" in
    export-*[!A-Za-z0-9._-]* | export-) et_ok=0 ;;
    export-*) et_ok=1 ;;
    *) et_ok=0 ;;
  esac
  if [ "$et_ok" -eq 0 ]; then
    echo "publish: ERROR the export release ${et_tag} is not an export- tag" >&2
    exit 1
  fi
  printf '%s\n' "$et_tag"
}

download() {
  : "${publish_export_token:?set ANIMAP_EXPORT_TOKEN to a token that reads ${EXPORT_REPO} releases}"
  dl_tag=$(export_tag)
  mkdir -p "$1"
  export_gh release download "$dl_tag" --repo "$EXPORT_REPO" --pattern animap.json --pattern animap.json.sha256 --dir "$1" --clobber
  echo "publish: downloaded ${EXPORT_REPO} ${dl_tag}"
}

# fetch_previous downloads the latest release's animap.json and
# animap.json.sha256 into $1, which verify compares the export with. Its tag
# is read once, so both are one release's. Any failure stops the run, no
# release included: a run that compared with nothing would publish an export
# the shrink guard never saw.
fetch_previous() {
  fp_tag=$(gh api "repos/${REPO}/releases/latest" --jq .tag_name)
  gh release download "$fp_tag" --repo "$REPO" --pattern animap.json --pattern animap.json.sha256 --dir "$1"
}

# Print the jq filter $2 over GitHub API resource $1, or nothing when the
# resource does not exist. gh prints an error response's body on stdout, so
# the status is read from its stderr; any failure but a 404 aborts the run.
gh_get() {
  gg_rc=0
  gg_err=$(mktemp)
  gg_out=$(gh api "$1" --jq "$2" 2>"$gg_err") || gg_rc=$?
  if [ "$gg_rc" -eq 0 ]; then
    rm -f "$gg_err"
    printf '%s\n' "$gg_out"
    return 0
  fi
  if grep -Eq 'HTTP 404([^0-9]|$)' "$gg_err"; then
    rm -f "$gg_err"
    return 0
  fi
  cat "$gg_err" >&2
  rm -f "$gg_err"
  echo "publish: ERROR reading ${1} from the GitHub API failed (gh exit ${gg_rc})" >&2
  exit 1
}
tag_at() { gh_get "repos/${REPO}/git/ref/tags/$1" .object.sha; }

# pick_tag sets TAG to today's tag, or today's with the time when today's is
# released or at another commit than SHA, and at to the commit an existing
# TAG points at. Each lookup is its own assignment so a failed one stops the
# run: inside a test such as [ -n "$(...)" ] its status is dropped and it
# reads as absent.
pick_tag() {
  TAG="v$(date -u +%Y.%m.%d)"
  at=$(tag_at "$TAG")
  if [ -n "$at" ]; then
    released=$(gh_get "repos/${REPO}/releases/tags/${TAG}" .id)
    if [ "$at" != "$SHA" ] || [ -n "$released" ]; then
      TAG="${TAG}.$(date -u +%H%M)"
      at=$(tag_at "$TAG")
    fi
  fi
}

# check_tag stops the run unless $1 is a tag mapread's release reader takes
# for a data release (tagRE in mapread/fetch.go): readers refuse any other
# latest release.
check_tag() {
  case "$1" in
    v[0-9][0-9][0-9][0-9].[0-9][0-9].[0-9][0-9]) ct_ok=1 ;;
    v[0-9][0-9][0-9][0-9].[0-9][0-9].[0-9][0-9].[0-9][0-9][0-9][0-9]) ct_ok=1 ;;
    *) ct_ok=0 ;;
  esac
  if [ "$ct_ok" -eq 0 ]; then
    echo "publish: ERROR ${1} is not a vYYYY.MM.DD or vYYYY.MM.DD.HHMM tag, which readers of the latest release refuse" >&2
    exit 1
  fi
}

# tell_unproven asks for an attestation of the released file where this
# repository holds none: GitHub leaves the ones made before a repository moved
# with the old owner. Only the export itself is attested, byte for byte, since
# the content hash leaves out the date and verify reads over unknown fields.
tell_unproven() {
  if [ "$DRY_RUN" != 1 ] || [ -z "${GITHUB_OUTPUT:-}" ]; then
    return 0
  fi
  tu_sum=$(cut -d ' ' -f 1 "$WORK/previous/animap.json.sha256")
  if ! tu_found=$(gh_get "repos/${REPO}/attestations/sha256:${tu_sum}" '.attestations | length'); then
    echo "publish: WARNING whether the released file has an attestation is unknown; the next run asks again" >&2
  elif [ "${tu_found:-0}" -gt 0 ]; then
    return 0
  elif cmp -s "$WORK/release/animap.json" "$WORK/previous/animap.json"; then
    echo "publish: the released file has no attestation in ${REPO}"
    echo "unproven=true" >>"$GITHUB_OUTPUT"
  else
    echo "publish: WARNING the released file has no attestation and is not this export's; a run with the EXPORT_TAG it came from attests it" >&2
  fi
}

write_notes() {
  jq -r '
    "content_hash: \(.content_hash)",
    "revision: \(.revision)",
    "titles_dump: \(.titles_dump)",
    "",
    "AniList entries: \(.census.entries). AniList entries with AniDB parts: \(.census.entries_with_parts). Anime on TVDB: \(.census.rows_on_tvdb). AniDB episodes on TVDB: \(.census.episodes_on_tvdb). AniDB episodes with a TMDB movie: \(.census.episodes_with_movies). AniDB episode ids: \(.census.anidb_episode_ids). TVDB episode ids: \(.census.tvdb_episode_ids)." + (if (.census.episodes_on_tmdb_tv // 0) > 0 then " AniDB episodes on TMDB TV: \(.census.episodes_on_tmdb_tv)." else "" end),
    ""' "$1"
  # verify says what was out of bound only when an override let it pass. Its
  # shrunk stands for one count or more, so each count that fell is listed.
  wn_passed=$(jq -r '
    [(select(.shrunk) | .census as $now | .previous_census | to_entries[] | select($now[.key] < .value) | "\(.key) fell from \(.value) to \($now[.key])"),
      (.stale // [])[]] | join("; ")' "$1")
  if [ -n "$wn_passed" ]; then
    printf 'Published with a check overridden: %s (%s)\n\n' "$REASON" "$wn_passed"
  fi
  if [ "$(jq -r '.version_changed // false' "$1")" = true ]; then
    wn_version=$(jq -r .version "$1")
    wn_page=docs/schema.md
    if [ "$wn_version" != 2 ]; then
      wn_page=docs/schema-${wn_version}.md
    fi
    printf 'This release changes the file to version %s of the format, described in [%s](https://github.com/%s/blob/main/%s). A program that reads the file needs a reader that knows this version.\n\n' "$wn_version" "$wn_page" "$REPO" "$wn_page"
  elif [ "$(jq -r .previous "$1")" = earlier-shape ]; then
    printf 'This release changes the file to a new shape of format version 2, described in [docs/schema.md](https://github.com/%s/blob/main/docs/schema.md). Entries without an AniList id were removed by the change.\n\n' "$REPO"
  fi
  jq -r '.notice, ""' "$1"
  cat <<EOF
Verify the download:

\`\`\`sh
sha256sum -c animap.json.sha256
gh attestation verify animap.json --repo ${REPO} \\
  --signer-workflow ${REPO}/.github/workflows/publish.yaml --source-ref refs/heads/main
\`\`\`
EOF
}

# Poll $LATEST_URL until its redirect names tag $1. GitHub's latest-download
# redirect is cached and lags the release by a minute or more
# (https://github.com/cplieger/animap/actions/runs/38617059716), so the delay
# grows to 60 s and the poll gives up once 600 s have elapsed, curl time
# included, or after 30 polls. A failed curl is retried, never read as
# another tag.
await_latest() {
  al_delay=5
  al_polls=0
  al_start=$(date +%s)
  while :; do
    al_rc=0
    al_location=$(curl -sI -o /dev/null -w '%{redirect_url}' --connect-timeout 10 --max-time 20 "$LATEST_URL") || al_rc=$?
    al_polls=$((al_polls + 1))
    al_elapsed=$(($(date +%s) - al_start))
    if [ "$al_rc" -ne 0 ]; then
      al_location="nothing, curl exited ${al_rc}"
    else
      case "$al_location" in
        *"/$1/"*) return 0 ;;
      esac
    fi
    if [ "$al_elapsed" -ge 600 ] || [ "$al_polls" -ge 30 ]; then
      echo "publish: ERROR released $1 but after ${al_polls} polls over ${al_elapsed}s the latest download URL resolves to: ${al_location:-no redirect}" >&2
      return 1
    fi
    sleep "$al_delay"
    al_delay=$((al_delay * 2 > 60 ? 60 : al_delay * 2))
  done
}

release() {
  # What verify reads is the copy that is released.
  mkdir "$WORK/release"
  cp "$1/animap.json" "$1/animap.json.sha256" "$WORK/release"
  fetch_previous "$WORK/previous"
  set -- -in "$WORK/release/animap.json" -sidecar "$WORK/release/animap.json.sha256" \
    -previous "$WORK/previous/animap.json" -write-sidecar "$WORK/animap.json.sha256"
  if [ "$ACCEPT_SHRINK" = 1 ]; then
    set -- "$@" -accept-shrink
  fi
  if [ "$ACCEPT_STALE" = 1 ]; then
    set -- "$@" -accept-stale
  fi
  if [ -n "$APPROVED_SHA256" ]; then
    set -- "$@" -approved-sha256 "$APPROVED_SHA256"
  fi
  (cd "$ROOT" && go run ./cmd/animap verify "$@") >"$WORK/stats.json"
  HASH=$(jq -r .content_hash "$WORK/stats.json")
  ENTRIES=$(jq -r .census.entries "$WORK/stats.json")
  echo "publish: verified ${ENTRIES} AniList entries, content hash ${HASH}, previous release $(jq -r .previous "$WORK/stats.json")"
  if [ "$DRY_RUN" = 1 ]; then
    cp "$WORK/release/animap.json" "$ROOT/animap.json"
  fi
  if [ "$(jq -r .changed "$WORK/stats.json")" != true ]; then
    echo "publish: content hash ${HASH} equals the latest release's, nothing to publish"
    tell_unproven
    exit 0
  fi

  SHA="${GITHUB_SHA:-}"
  if [ -z "$SHA" ] && [ "$DRY_RUN" = 1 ]; then
    SHA=$(git -C "$ROOT" rev-parse HEAD)
  fi
  : "${SHA:?set GITHUB_SHA to the commit to tag}"
  pick_tag
  check_tag "$TAG"
  write_notes "$WORK/stats.json" >"$WORK/notes.md"
  if [ "$DRY_RUN" = 1 ]; then
    [ -z "${GITHUB_OUTPUT:-}" ] || echo "changed=true" >>"$GITHUB_OUTPUT"
    echo "publish: DRY RUN, would release ${TAG} at ${SHA}; artifact at ./animap.json; the notes:"
    cat "$WORK/notes.md"
    exit 0
  fi

  mv -f "$WORK/animap.json.sha256" "$WORK/release/animap.json.sha256"
  cd "$WORK/release"

  # The tag is created first, at the commit this run verified with: a tag
  # made by gh release create lands on main's head at release time, and the
  # token cannot create one at an older commit once main moved past changes
  # under .github/workflows/. A tag already at this commit is a rerun and is
  # reused.
  if [ -z "$at" ]; then
    if ! gh api "repos/${REPO}/git/refs" -f ref="refs/tags/${TAG}" -f sha="$SHA" >/dev/null 2>"$WORK/tagerr"; then
      cat "$WORK/tagerr" >&2
      head=$(gh_get "repos/${REPO}/git/ref/heads/main" .object.sha)
      if [ -n "$head" ] && [ "$head" != "$SHA" ]; then
        echo "publish: main moved from ${SHA} to ${head} and ${TAG} could not be tagged here; the run on the newer commit publishes"
        exit 0
      fi
      echo "publish: ERROR could not create tag ${TAG} at ${SHA}" >&2
      exit 1
    fi
  elif [ "$at" != "$SHA" ]; then
    echo "publish: ERROR tag ${TAG} already exists at ${at}, not at ${SHA}" >&2
    exit 1
  fi

  # --latest is explicit: dated tags are not semver, so GitHub's automatic
  # choice of the latest release cannot be trusted.
  gh release create "$TAG" animap.json animap.json.sha256 \
    --repo "$REPO" --title "$TAG" --latest --verify-tag --notes-file "$WORK/notes.md"

  await_latest "$TAG"
  echo "publish: released ${TAG} (${ENTRIES} AniList entries); latest pointer verified"
}

usage() {
  echo "usage: publish.sh [download DIR | release DIR]" >&2
  exit 2
}

main() {
  WORK=$(mktemp -d)
  trap 'rm -rf "$WORK"' EXIT
  case "${1:-}" in
    download)
      [ "$#" -eq 2 ] || usage
      download "$2"
      ;;
    release)
      [ "$#" -eq 2 ] || usage
      read_options
      release "$2"
      ;;
    '')
      [ "$#" -eq 0 ] || usage
      read_options
      download "$WORK/export"
      release "$WORK/export"
      ;;
    *) usage ;;
  esac
}

main "$@"
