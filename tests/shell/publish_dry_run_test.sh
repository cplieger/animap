#!/usr/bin/env bash
# scripts/publish.sh's options and its dry run: DRY_RUN creates a release
# only when it is 0, empty or unset; ACCEPT_STALE needs a reason; and a dry
# run downloads the export, verifies it against its checksum file, picks the
# tag and writes the notes, then stops before releasing. PUBLISH_SH points the
# suite at another copy for a red-check.
# SC2015: lib.sh verdict helpers return 0. SC2016: child scripts stay literal.
# shellcheck disable=SC2015,SC2016
set -u

# shellcheck source-path=SCRIPTDIR
. "$(dirname -- "$0")/lib.sh"
new_workdir >/dev/null
ENTRYPOINT="${PUBLISH_SH:-$REPO_ROOT/scripts/publish.sh}"
# shellcheck source-path=SCRIPTDIR
. "$(dirname -- "$0")/publish_stubs.sh"
load_function read_switch
load_function read_options
load_function bad_approval
export -f read_switch read_options bad_approval
setup_publish

# options <NAME=value|unset NAME>...: run the shipped read_options in a child
# with publish.sh's options and print what it settled on.
options() {
  _rc=0
  _out=$(env -u DRY_RUN -u ACCEPT_SHRINK -u ACCEPT_STALE -u REASON -u APPROVED_SHA256 "$@" bash -c \
    'set -euo pipefail; read_options; printf "DRY_RUN=%s ACCEPT_SHRINK=%s ACCEPT_STALE=%s REASON=%s\n" "$DRY_RUN" "$ACCEPT_SHRINK" "$ACCEPT_STALE" "$REASON"' \
    2>"$WORK/err") || _rc=$?
  _err=$(cat "$WORK/err")
}

# --- 0. the stubs answer as the cases assume -----------------------------------
publish DRY_RUN=1 ANIMAP_EXPORT_TOKEN="$EXPORT_TOKEN" GH_TOKEN="$PUBLIC_TOKEN" GITHUB_SHA="$SHA"
if [ "$_rc" -ne 0 ] || ! logged '^gh api repos/cplieger/animap-source/releases/latest --jq .tag_name \[export\]$' \
  || ! logged '^go run ./cmd/animap verify '; then
  no "precondition: a dry run reaches the stubs" "rc=$_rc out=$_out err=$_err log=$_log"
  report
  exit 1
fi
ok "precondition: a dry run reaches the export, verify and tag stubs"
rm -f "$STUB_DIR/leaked"
_rc=0
env LEAK="x${EXPORT_TOKEN}x" dirname /a/b >/dev/null 2>&1 || _rc=$?
if [ "$_rc" -ne 95 ] || [ "$(cat "$STUB_DIR/leaked" 2>/dev/null)" != dirname ]; then
  no "precondition: a wrapped command refuses the export token" "rc=$_rc"
  report
  exit 1
fi
ok "precondition: a wrapped command refuses to run with the export token in its environment"

# --- 1. DRY_RUN ------------------------------------------------------------------
for live in unset 0 ''; do
  if [ "$live" = unset ]; then options; else options DRY_RUN="$live"; fi
  [ "$_rc" -eq 0 ] && [ "$_out" = "DRY_RUN=0 ACCEPT_SHRINK=0 ACCEPT_STALE=0 REASON=" ] && [ -z "$_err" ] \
    && ok "DRY_RUN '$live' is a release run" \
    || no "DRY_RUN '$live'" "rc=$_rc out=$_out err=$_err"
done
options DRY_RUN=1
[ "$_rc" -eq 0 ] && [ "$_out" = "DRY_RUN=1 ACCEPT_SHRINK=0 ACCEPT_STALE=0 REASON=" ] && [ -z "$_err" ] \
  && ok "DRY_RUN=1 is a dry run" \
  || no "DRY_RUN=1" "rc=$_rc out=$_out err=$_err"
for bad in true yes 2 01 ' 0' '1 '; do
  options DRY_RUN="$bad"
  [ "$_rc" -eq 0 ] && [[ "$_out" == "DRY_RUN=1 "* ]] \
    && [ "$_err" = "publish: WARNING DRY_RUN is neither 0 nor 1, so this is a dry run" ] \
    && ok "DRY_RUN='$bad' is a dry run, and the run says why" \
    || no "DRY_RUN='$bad'" "rc=$_rc out=$_out err=$_err"
done

# --- 2. the overrides and REASON ------------------------------------------------
for name in ACCEPT_SHRINK ACCEPT_STALE; do
  for off in '' 0 false; do
    options "$name=$off" REASON=ignored
    [ "$_rc" -eq 0 ] && [[ "$_out" == *" $name=0 "* ]] \
      && ok "$name '$off' keeps the check" \
      || no "$name '$off'" "rc=$_rc out=$_out err=$_err"
  done
  for on in 1 true; do
    options "$name=$on" REASON="$(printf 'rolled back\n to v2026.10.19.2223 ')"
    [ "$_rc" -eq 0 ] && [[ "$_out" == *" $name=1 "*"REASON=rolled back to v2026.10.19.2223" ]] && [[ "$_out" == *"=0 "*"=0 "* ]] \
      && ok "$name=$on overrides its check alone, with the reason on one line" \
      || no "$name=$on" "rc=$_rc out=$_out err=$_err"
  done
  for reason in unset '' '  ' "$(printf '\n\t')"; do
    if [ "$reason" = unset ]; then options "$name=1"; else options "$name=1" REASON="$reason"; fi
    [ "$_rc" -eq 1 ] && [ -z "$_out" ] \
      && [ "$_err" = "publish: ERROR ACCEPT_SHRINK and ACCEPT_STALE need REASON, the reason the release notes give" ] \
      && ok "$name=1 with the reason '$reason' stops the run" \
      || no "$name=1 with the reason '$reason'" "rc=$_rc out=$_out err=$_err"
  done
  for bad in yes 2 TRUE ' 1'; do
    options "$name=$bad" REASON=x
    [ "$_rc" -eq 1 ] && [ "$_err" = "publish: ERROR $name is neither 1, true, 0, false nor empty" ] \
      && ok "$name='$bad' stops the run" \
      || no "$name='$bad'" "rc=$_rc out=$_out err=$_err"
  done
done

# --- 3. a dry run without ACCEPT_STALE ------------------------------------------
dry=(DRY_RUN=1 ANIMAP_EXPORT_TOKEN="$EXPORT_TOKEN" GH_TOKEN="$PUBLIC_TOKEN" GITHUB_SHA="$SHA")
publish "${dry[@]}"
want_log="gh api repos/cplieger/animap-source/releases/latest --jq .tag_name [export]
gh release download export-2026-10-20 --repo cplieger/animap-source --pattern animap.json --pattern animap.json.sha256 --dir @WORK@/export --clobber [export]
gh api repos/cplieger/animap/releases/latest --jq .tag_name [public]
gh release download v2026.10.20 --repo cplieger/animap --pattern animap.json --pattern animap.json.sha256 --dir @WORK@/previous [public]
go run ./cmd/animap verify -in @WORK@/release/animap.json -sidecar @WORK@/release/animap.json.sha256 -previous @WORK@/previous/animap.json -write-sidecar @WORK@/animap.json.sha256
gh api repos/cplieger/animap/git/ref/tags/v2026.10.21 --jq .object.sha [public]"
# mktemp -d names its directory tmp.XXXXXXXXXX under $TMPDIR, else /tmp.
got_log=$(sed -E 's#[^ ]*/tmp\.[A-Za-z0-9]+#@WORK@#g' "$STUB_LOG")
[ "$_rc" -eq 0 ] && [ "$got_log" = "$want_log" ] \
  && ok "a dry run reads the latest export with the export token alone, verifies it without the token and looks up today's tag, in that order" \
  || no "dry run calls" "rc=$_rc log=$got_log err=$_err"
[ "$_rc" -eq 0 ] && [ ! -e "$STUB_DIR/leaked" ] \
  && ok "no command the dry run spawns but gh, under GH_TOKEN, sees the export token, dirname included" \
  || no "export token leaked" "rc=$_rc leaked=$(cat "$STUB_DIR/leaked" 2>/dev/null) err=$_err"
[[ "$_out" == *"publish: DRY RUN, would release v2026.10.21 at $SHA; artifact at ./animap.json; the notes:"* ]] \
  && [[ "$_out" == *"content_hash: $HASH"*"revision: rev-1"*"titles_dump: 2026-10-19"*"AniList entries: 21000."*"TVDB episode ids: 142000."*"the notice"*"Verify the download:"* ]] \
  && [[ "$_out" != *"check overridden"* ]] \
  && cmp -s "$REPO_COPY/animap.json" "$STUB_DIR/export/animap.json" \
  && [ ! -e "$STUB_DIR/created" ] && ! logged '/git/refs ' \
  && ok "a dry run prints the tag and the notes, keeps ./animap.json, and tags and releases nothing" \
  || no "dry run outcome" "rc=$_rc out=$_out log=$_log"

publish "${dry[@]}" publish_export_token=inherited
[ "$_rc" -eq 0 ] && [[ "$_out" == *"publish: DRY RUN"* ]] && [ ! -e "$STUB_DIR/leaked" ] \
  && ok "a variable of the token copy's name in the environment does not carry the token to any command" \
  || no "inherited token copy" "rc=$_rc err=$_err"

# --- 4. a dry run with ACCEPT_STALE ---------------------------------------------
stale_export() { verdict earlier-shape true '["titles_dump is 20.0 days old","generated_at is 9.0 days old"]'; }
BEFORE_PUBLISH=stale_export publish "${dry[@]}" ACCEPT_STALE=1 REASON=held
[ "$_rc" -eq 0 ] && logged '^go run ./cmd/animap verify -in [^ ]+/release/animap.json -sidecar [^ ]+/release/animap.json.sha256 -previous [^ ]+/previous/animap.json -write-sidecar [^ ]+/animap.json.sha256 -accept-stale$' \
  && [[ "$_out" == *"publish: DRY RUN, would release v2026.10.21"* ]] \
  && grep -qx 'Published with a check overridden: held (titles_dump is 20.0 days old; generated_at is 9.0 days old)' "$WORK/out" \
  && [ ! -e "$STUB_DIR/created" ] \
  && ok "a dry run with ACCEPT_STALE passes -accept-stale and the notes give the reason and what was out of bound" \
  || no "dry run with ACCEPT_STALE" "rc=$_rc out=$_out log=$_log err=$_err"

publish "${dry[@]}" ACCEPT_STALE=1 REASON=held
[ "$_rc" -eq 0 ] && logged ' -accept-stale$' && [[ "$_out" == *"publish: DRY RUN"* ]] \
  && [[ "$_out" != *"overridden"* ]] \
  && ok "ACCEPT_STALE on a fresh export overrides nothing, and the notes say nothing of it" \
  || no "ACCEPT_STALE on a fresh export" "rc=$_rc out=$_out err=$_err"

publish "${dry[@]}" ACCEPT_STALE=1 REASON=
[ "$_rc" -eq 1 ] && [ -z "$_log" ] && [[ "$_err" == *"publish: ERROR ACCEPT_SHRINK and ACCEPT_STALE need REASON"* ]] \
  && ok "ACCEPT_STALE with an empty reason stops before any download" \
  || no "ACCEPT_STALE with an empty reason" "rc=$_rc log=$_log err=$_err"

STUB_GO_FAILS="verify: the export is stale" publish "${dry[@]}"
[ "$_rc" -eq 1 ] && [[ "$_err" == *"verify: the export is stale"* ]] && ! logged '/git/ref/tags/' \
  && ok "a verify that refuses the export stops the run before the tag lookup" \
  || no "verify refuses" "rc=$_rc log=$_log err=$_err"

publish "${dry[@]}" ACCEPT_SHRINK=true ACCEPT_STALE=true REASON=x
[ "$_rc" -eq 0 ] && logged '^go run ./cmd/animap verify -in [^ ]+ -sidecar [^ ]+ -previous [^ ]+ -write-sidecar [^ ]+ -accept-shrink -accept-stale$' \
  && ok "ACCEPT_SHRINK=true passes -accept-shrink" \
  || no "ACCEPT_SHRINK" "rc=$_rc log=$_log err=$_err"

shrunk_export() {
  verdict comparable true '["generated_at is 9.0 days old"]' '{"entries":42000,"entries_with_parts":13000,"rows_on_tvdb":7001,"episodes_on_tvdb":1,"episodes_with_movies":2900,"anidb_episode_ids":290000,"tvdb_episode_ids":300000}'
}
BEFORE_PUBLISH=shrunk_export publish "${dry[@]}" ACCEPT_SHRINK=1 ACCEPT_STALE=1 REASON="a duplicate source left"
[ "$_rc" -eq 0 ] && logged ' -accept-shrink -accept-stale$' && grep -qx 'Published with a check overridden: a duplicate source left (entries fell from 42000 to 21000; rows_on_tvdb fell from 7001 to 7000; tvdb_episode_ids fell from 300000 to 142000; generated_at is 9.0 days old)' "$WORK/out" \
  && ok "the notes of a release that shrank give the reason and every count that fell" \
  || no "ACCEPT_SHRINK notes" "rc=$_rc out=$_out err=$_err"

# --- 5. which export --------------------------------------------------------------
publish "${dry[@]}" EXPORT_TAG=export-2026-10-13.2
[ "$_rc" -eq 0 ] && ! logged 'animap-source/releases/latest' \
  && logged '^gh release download export-2026-10-13.2 --repo cplieger/animap-source ' \
  && ok "EXPORT_TAG names the export release read, with no latest lookup" \
  || no "EXPORT_TAG" "rc=$_rc log=$_log err=$_err"

for bad in v2026.10.19.2223 'export-../x' 'export-a b' "$(printf 'export-a\nexport-b')"; do
  publish "${dry[@]}" EXPORT_TAG="$bad"
  [ "$_rc" -eq 1 ] && [ -z "$_log" ] && [[ "$_err" == *"publish: ERROR the export release "*" is not an export- tag"* ]] \
    && ok "EXPORT_TAG '$bad' stops the run before any download" \
    || no "EXPORT_TAG '$bad'" "rc=$_rc log=$_log err=$_err"
done

latest_is_a_data_release() { printf 'v2026.10.19\n' >"$STUB_DIR/latest-export"; }
BEFORE_PUBLISH=latest_is_a_data_release publish "${dry[@]}"
[ "$_rc" -eq 1 ] && ! logged 'release download' && [[ "$_err" == *"the export release v2026.10.19 is not an export- tag"* ]] \
  && ok "a latest export release that is not an export- tag stops the run" \
  || no "latest not an export" "rc=$_rc log=$_log err=$_err"

latest_lookup_fails() { rm -f "$STUB_DIR/latest-export"; }
BEFORE_PUBLISH=latest_lookup_fails publish "${dry[@]}"
[ "$_rc" -eq 1 ] && ! logged 'release download' && [[ "$_err" != *"is not an export- tag"* ]] \
  && ok "a failed latest export lookup stops the run as that failure" \
  || no "latest lookup fails" "rc=$_rc log=$_log err=$_err"

publish DRY_RUN=1 GH_TOKEN="$PUBLIC_TOKEN" GITHUB_SHA="$SHA"
[ "$_rc" -ne 0 ] && [ -z "$_log" ] && [[ "$_err" == *"set ANIMAP_EXPORT_TOKEN"* ]] \
  && ok "no ANIMAP_EXPORT_TOKEN stops the run before any call" \
  || no "no token" "rc=$_rc log=$_log err=$_err"

other_sidecar() { printf '%064d  animap.json\n' 0 >"$STUB_DIR/export/animap.json.sha256"; }
BEFORE_PUBLISH=other_sidecar publish "${dry[@]}"
[ "$_rc" -eq 0 ] && logged '^go run ./cmd/animap verify ' \
  && cmp -s "$STUB_DIR/sidecar.given" "$STUB_DIR/export/animap.json.sha256" \
  && ok "the download step leaves the checksum to verify, which is given the downloaded animap.json.sha256" \
  || no "verify checks the checksum" "rc=$_rc log=$_log err=$_err"
(cd "$STUB_DIR/export" && "$SHA256SUM" animap.json >animap.json.sha256)

mismatch="verify: $WORK/export/animap.json.sha256: mapread: checksum mismatch: the export does not match its sidecar"
STUB_GO_FAILS="$mismatch" publish "${dry[@]}"
[ "$_rc" -eq 1 ] && [[ "$_err" == *"$mismatch"* ]] && ! logged '/git/ref/tags/' \
  && [ ! -e "$REPO_COPY/animap.json" ] \
  && ok "an export verify finds does not match its checksum stops the run before the tag lookup and keeps no ./animap.json" \
  || no "checksum mismatch" "rc=$_rc log=$_log err=$_err"

# --- 6. the comparison with the latest release ---------------------------------
# The workflow attests the export where its dry run says that it would release it, or that it is
# released and has no attestation here.
unchanged() { verdict comparable false; }
previous_release() { verdict comparable true; }
for case in "unchanged:" "previous_release:changed=true"; do
  : >"$WORK/output"
  BEFORE_PUBLISH=${case%%:*} publish "${dry[@]}" GITHUB_OUTPUT="$WORK/output"
  [ "$_rc" -eq 0 ] && [ "$(cat "$WORK/output")" = "${case#*:}" ] \
    && ok "a dry run of an export ${case%%:*} writes '${case#*:}' for the workflow" \
    || no "dry run output, ${case%%:*}" "rc=$_rc output=$(cat "$WORK/output") err=$_err"
done
released_export() {
  unchanged
  cp "$STUB_DIR/export/animap.json" "$STUB_DIR/export/animap.json.sha256" "$STUB_DIR/previous"
}
no_proof() { echo none >"$STUB_DIR/attestations"; }
moved() { released_export && no_proof; }
moved_other_bytes() { unchanged && no_proof; }
moved_github_fails() { released_export && echo broken >"$STUB_DIR/attestations"; }
for case in "released_export::" "moved:unproven=true:" \
  "moved_other_bytes::the released file has no attestation and is not this export's" \
  "moved_github_fails::whether the released file has an attestation is unknown"; do
  IFS=: read -r name output warning <<<"$case"
  : >"$WORK/output"
  BEFORE_PUBLISH=$name publish "${dry[@]}" GITHUB_OUTPUT="$WORK/output"
  [ "$_rc" -eq 0 ] && [ "$(cat "$WORK/output")" = "$output" ] && logged '/attestations/sha256:' \
    && { [ -n "$warning" ] && [[ "$_err" == *"publish: WARNING $warning"* ]] || [ -z "$warning$_err" ]; } \
    && ok "a dry run with nothing to release, $name, writes '$output' and warns '$warning'" \
    || no "attestation of the released file, $name" "rc=$_rc output=$(cat "$WORK/output") out=$_out err=$_err log=$_log"
done
BEFORE_PUBLISH=moved publish "${dry[@]}" DRY_RUN=0 GITHUB_OUTPUT="$WORK/output"
[ "$_rc" -eq 0 ] && ! logged '/attestations/' \
  && ok "a release run with nothing to release asks for no attestation" \
  || no "attestation in a release run" "rc=$_rc err=$_err log=$_log"

BEFORE_PUBLISH=unchanged publish "${dry[@]}"
[ "$_rc" -eq 0 ] && [[ "$_out" == *"publish: content hash $HASH equals the latest release's, nothing to publish"* ]] \
  && ! logged '/git/ref/tags/' && [[ "$_out" != *"DRY RUN"* ]] \
  && ok "an export equal to the latest release publishes nothing and looks up no tag" \
  || no "unchanged" "rc=$_rc out=$_out log=$_log"

BEFORE_PUBLISH=previous_release publish "${dry[@]}"
[ "$_rc" -eq 0 ] && [[ "$_out" != *"new shape"* ]] && [[ "$_out" == *"publish: DRY RUN"* ]] \
  && ok "a release after a comparable one does not announce the shape change" \
  || no "comparable previous" "rc=$_rc out=$_out"
publish "${dry[@]}"
[[ "$_out" == *"This release changes the file to a new shape of format version 2, described in [docs/schema.md](https://github.com/cplieger/animap/blob/main/docs/schema.md). Entries without an AniList id were removed by the change."* ]] \
  && ok "the first release after an earlier-shape one announces the shape change once" \
  || no "earlier-shape previous" "out=$_out"

# changed_to writes verify's verdict on an export that changes the version to
# TO, with PLACES episodes on TMDB TV.
changed_to() {
  verdict comparable true
  jq --argjson to "$TO" --argjson places "$PLACES" '.version = $to | .version_changed = true | .census.episodes_on_tmdb_tv = $places' \
    "$STUB_DIR/verdict.json" >"$WORK/changed.json" && mv "$WORK/changed.json" "$STUB_DIR/verdict.json"
}
TO=3 PLACES=140888
BEFORE_PUBLISH=changed_to publish "${dry[@]}"
[ "$_rc" -eq 0 ] && [[ "$_out" == *"This release changes the file to version 3 of the format, described in [docs/schema-3.md](https://github.com/cplieger/animap/blob/main/docs/schema-3.md)."* ]] \
  && [[ "$_out" == *"TVDB episode ids: 142000. AniDB episodes on TMDB TV: 140888."* ]] \
  && ok "the notes of the first version 3 release lead to that version's page and count the episodes on TMDB TV" \
  || no "change to version 3" "rc=$_rc out=$_out err=$_err"
TO=2 PLACES=0
BEFORE_PUBLISH=changed_to publish "${dry[@]}"
[ "$_rc" -eq 0 ] && [[ "$_out" == *"version 2 of the format, described in [docs/schema.md](https://github.com/cplieger/animap/blob/main/docs/schema.md)."* ]] \
  && [[ "$_out" != *"TMDB TV"* ]] \
  && ok "the notes of a way back lead to version 2's page and leave the count out" \
  || no "change back to version 2" "rc=$_rc out=$_out err=$_err"

for gone in animap.json animap.json.sha256; do
  lost() { rm "$STUB_DIR/previous/$gone"; }
  BEFORE_PUBLISH=lost publish "${dry[@]}"
  [ "$_rc" -eq 1 ] && [[ "$_err" == *"verify: open: no such file or directory"* ]] && ! logged '/git/ref/tags/' \
    && ok "a latest release without its $gone stops the run in verify" \
    || no "a latest release without $gone" "rc=$_rc log=$_log err=$_err"
done

no_release() { rm "$STUB_DIR/latest-release"; }
BEFORE_PUBLISH=no_release publish "${dry[@]}"
[ "$_rc" -eq 1 ] && ! logged '^go ' && ! logged 'release download [^ ]* --repo cplieger/animap ' \
  && ok "a latest release that cannot be read stops the run before verify" \
  || no "no latest release" "rc=$_rc log=$_log err=$_err"

# --- 7. the shell the local command line uses -----------------------------------
if command -v dash >/dev/null 2>&1; then
  PUBLISH_SHELL=dash BEFORE_PUBLISH=stale_export publish "${dry[@]}" ACCEPT_STALE=1 REASON=held
  [ "$_rc" -eq 0 ] && [[ "$_out" == *"publish: DRY RUN, would release v2026.10.21"*"overridden: held (titles_dump"* ]] \
    && [ ! -e "$STUB_DIR/leaked" ] \
    && ok "under dash, as sh runs it, the dry run behaves the same and no command but gh sees the export token" \
    || no "dry run under dash" "rc=$_rc out=$_out err=$_err"
else
  skip "dry run under dash" "dash is not installed"
fi

# --- the one file approved to change the version ----------------------------------
publish DRY_RUN=1 APPROVED_SHA256="$HASH" ANIMAP_EXPORT_TOKEN="$EXPORT_TOKEN" GH_TOKEN="$PUBLIC_TOKEN" GITHUB_SHA="$SHA"
[ "$_rc" -eq 0 ] && logged "^go run ./cmd/animap verify .* -approved-sha256 $HASH\$" \
  && ok "APPROVED_SHA256 reaches verify" \
  || no "APPROVED_SHA256 reaches verify" "rc=$_rc err=$_err log=$_log"
publish "${dry[@]}" ACCEPT_SHRINK=1 ACCEPT_STALE=1 REASON=held APPROVED_SHA256="$HASH"
[ "$_rc" -eq 0 ] && logged "^go run ./cmd/animap verify .* -accept-shrink -accept-stale -approved-sha256 $HASH\$" \
  && ok "APPROVED_SHA256 goes beside both overrides" \
  || no "APPROVED_SHA256 beside both overrides" "rc=$_rc err=$_err log=$_log"
for bad in x "${HASH}0" "${HASH%?}" "$(printf '%s' "$HASH" | tr a A)" "$HASH -accept-stale"; do
  options APPROVED_SHA256="$bad"
  [ "$_rc" -ne 0 ] && [ "$_err" = "publish: ERROR APPROVED_SHA256 is not a sha256 in lower-case hex" ] \
    && ok "APPROVED_SHA256 '${bad:0:12}' stops the run" \
    || no "APPROVED_SHA256 '${bad:0:12}'" "rc=$_rc out=$_out err=$_err"
done

report
