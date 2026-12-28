#!/usr/bin/env bash
# Answers the reports of wrong matches the latest export has checked, one
# comment for each, and closes those. Each is an open issue labelled mapping,
# which .github/ISSUE_TEMPLATE/mapping.yml sets.
#
# Reads ANIMAP_EXPORT_TOKEN, a token that reads the export repository's
# releases, and GH_TOKEN, one that writes this repository's issues. Nothing
# of an issue but its state and labels is read, and nothing but numbers and
# the release's tag is written.
set -euo pipefail

EXPORT_REPO=cplieger/animap-source
REPO="${GITHUB_REPOSITORY:-cplieger/animap}"

unset reports_export_token
reports_export_token=${ANIMAP_EXPORT_TOKEN:?set ANIMAP_EXPORT_TOKEN to a token that reads ${EXPORT_REPO} releases}
unset ANIMAP_EXPORT_TOKEN

# answered prints a line for each report the export in $1/census.json
# answers: the issue, how many matches were checked, how many of them
# changed and how many got no answer.
# A record with anything but whole numbers there stops the run.
answered() {
  jq -r '
    .issues // [] | .[] | [.issue, .checked, .changed, .open]
    | if all(.[]; type == "number" and . >= 0 and . == floor) then @tsv else error("an issue answer is not four whole numbers") end' "$1/census.json"
}

# comment writes the answer for $2 checked, $3 changed and $4 unanswered
# matches, in release $1, to stdout. Its first line marks it, so no run answers twice.
comment() {
  if [ "$2" -eq 0 ]; then
    printf '<!-- animap: not found -->\nThank you for the report. The mapping does not know the anime or the episode this issue names. Please edit the issue. Under the heading Anime, give the address of the anime at AniList or AniDB, such as https://anilist.co/anime/21. Under the heading Episode, give its number at that site, such as 12, or S1 for special 1 at AniDB, or remove what is there. A weekly run then reads it again.\n'
    return
  fi
  printf '<!-- animap: checked -->\nThank you for the report. This anime was checked again. Matches checked: %d. Matches changed: %d. ' "$2" "$3"
  if [ "$4" -gt 0 ]; then
    printf 'Matches with no clear answer: %d. ' "$4"
  fi
  if [ "$3" -eq 0 ]; then
    printf 'The file stays as it was. If a match is still wrong, leave a comment here with the episode and the page that shows it.\n'
  else
    printf '[Release %s](https://github.com/%s/releases/tag/%s) carries the change. If a match is still wrong, leave a comment here with the episode and the page that shows it.\n' "$1" "$REPO" "$1"
  fi
}

# answer comments on issue $1 as comment writes it, once, and closes it when
# its matches were checked. An issue closed or without the label is left, and
# so is an answered one somebody opened again. It runs without errexit, so
# each step returns by itself.
answer() {
  an_state=$(gh api "repos/${REPO}/issues/$1" --jq 'select(.state == "open" and .pull_request == null and any(.labels[]; .name == "mapping")) | .state_reason // "open"') || return 1
  [ -n "$an_state" ] || return 0
  comment "$TAG" "$2" "$3" "$4" >"$WORK/comment.md" || return 1
  an_mark=$(head -n 1 "$WORK/comment.md")
  an_said=$(gh api --paginate "repos/${REPO}/issues/$1/comments" --jq ".[] | select(.user.login == \"github-actions[bot]\" and (.body | startswith(\"${an_mark}\"))) | .id") || return 1
  if [ -z "$an_said" ]; then
    gh issue comment "$1" --repo "$REPO" --body-file "$WORK/comment.md" >/dev/null || return 1
    echo "reports: answered issue $1 (checked $2, changed $3)"
  fi
  if [ "$2" -gt 0 ] && { [ -z "$an_said" ] || [ "$an_state" != reopened ]; }; then
    gh issue close "$1" --repo "$REPO" --reason completed >/dev/null || return 1
  fi
}

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

tag=$(GH_TOKEN="$reports_export_token" gh api "repos/${EXPORT_REPO}/releases/latest" --jq .tag_name)
GH_TOKEN="$reports_export_token" gh release download "$tag" --repo "$EXPORT_REPO" --pattern census.json --dir "$WORK"
answered "$WORK" >"$WORK/answers.tsv"

# An answer names the release that carries the change, so it waits until this
# export is the latest one published here.
gh api "repos/${REPO}/releases/latest" >"$WORK/latest.json"
TAG=$(jq -r .tag_name "$WORK/latest.json")
hash=$(jq -r .content_hash "$WORK/census.json")
if ! jq -e --arg hash "content_hash: $hash" '.body | split("\n") | map(rtrimstr("\r")) | index($hash)' "$WORK/latest.json" >/dev/null; then
  echo "reports: ${TAG} is not made from ${tag}, so its answers wait"
  exit 0
fi
failed=0
while IFS="$(printf '\t')" read -r issue checked changed open; do
  if ! answer "$issue" "$checked" "$changed" "$open" </dev/null; then
    echo "reports: ERROR issue ${issue} was not answered, or not closed" >&2
    failed=1
  fi
done <"$WORK/answers.tsv"
exit "$failed"
