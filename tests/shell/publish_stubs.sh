#!/usr/bin/env bash
# Runs the whole of scripts/publish.sh against stubs of everything that
# reaches the network or the clock: gh, curl, go, date and sleep,
# and a sha256sum that refuses to run, since verify checks and writes the
# checksum file ($SHA256SUM is the real one).
# Each stub logs its argv to $STUB_LOG and refuses an argv the script does
# not send. Every other command the script runs is wrapped, and stubs and
# wrappers alike refuse to run, recording their name in $STUB_DIR/leaked,
# while the export token is in their environment anywhere but gh's GH_TOKEN.
# Sourced by publish_*_test.sh after lib.sh and new_workdir.

# SC2016: the stub bodies stay literal.
# shellcheck disable=SC2016

EXPORT_TOKEN=test-export-token
PUBLIC_TOKEN=test-public-token
SHA=1111111111111111111111111111111111111111
HASH=$(printf '%064d' 0 | tr 0 a)
REPO_COPY="$WORK/repo"
SHA256SUM=$(command -v sha256sum)
STUB_LOG="$WORK/stub.log"
STUB_DIR="$WORK/stub"
export EXPORT_TOKEN PUBLIC_TOKEN SHA HASH REPO_COPY SHA256SUM STUB_LOG STUB_DIR

# setup_publish copies $ENTRYPOINT into a repository of its own, so a dry
# run's ./animap.json lands there, and writes the stubs and the export.
setup_publish() {
  mkdir -p "$REPO_COPY/scripts" "$STUB_DIR/bin" "$STUB_DIR/export" "$STUB_DIR/previous" "$STUB_DIR/tags"
  cp "$ENTRYPOINT" "$REPO_COPY/scripts/publish.sh"
  printf '{"version":2,"export":"fixture"}\n' >"$STUB_DIR/export/animap.json"
  (cd "$STUB_DIR/export" && "$SHA256SUM" animap.json >animap.json.sha256)
  write_stubs
  write_wrappers
  export PATH="$STUB_DIR/bin:$PATH"
}

# The commands publish.sh runs that are neither stubbed nor shell builtins.
WRAPPED="cat cmp cp cut dirname git grep jq mkdir mktemp mv rm sed tr wc"

# token_check [NAME]: the first lines of a stub or wrapper, which let the
# token through only in NAME. It reads its own environment with builtins
# alone, since any command it ran would inherit the token it looks for.
token_check() {
  cat <<EOF
#!/usr/bin/env bash
while IFS= read -r -d '' kv; do
  case "\$kv" in
    EXPORT_TOKEN=* | ${1:-EXPORT_TOKEN}=*) ;;
    *"\$EXPORT_TOKEN"*)
      printf '%s\n' "\${0##*/}" >>"\$STUB_DIR/leaked"
      printf 'stub %s: the export token is in the environment\n' "\${0##*/}" >&2
      exit 95
      ;;
  esac
done </proc/self/environ
EOF
}

# write_wrappers puts a wrapper for each of $WRAPPED on PATH that runs the
# real command once its token check passes.
write_wrappers() {
  local name real
  for name in $WRAPPED; do
    real=$(command -v "$name") || {
      no "precondition: $name is installed" "PATH=$PATH"
      report
      exit 1
    }
    token_check >"$STUB_DIR/bin/$name"
    printf 'exec %q "$@"\n' "$real" >>"$STUB_DIR/bin/$name"
  done
  chmod +x "$STUB_DIR"/bin/*
}

verdict() {
  printf '{"content_hash":"%s","previous":"%s","changed":%s,%s"generated_at":"2026-10-20T08:30:00Z","revision":"rev-1","titles_dump":"2026-10-19","notice":"the notice","census":{"entries":21000,"entries_with_parts":13000,"rows_on_tvdb":7000,"episodes_on_tvdb":140000,"episodes_with_movies":2900,"anidb_episode_ids":290000,"tvdb_episode_ids":142000}}\n' \
    "$HASH" "$1" "$2" "${3:+\"stale\":$3,}${4:+\"shrunk\":true,\"previous_census\":$4,}" >"$STUB_DIR/verdict.json"
}

write_stubs() {
  token_check GH_TOKEN >"$STUB_DIR/bin/gh"
  cat >>"$STUB_DIR/bin/gh" <<'EOF'
case "${GH_TOKEN:-}" in
  "$EXPORT_TOKEN") token=export ;;
  "$PUBLIC_TOKEN") token=public ;;
  *) token=none ;;
esac
unset GH_TOKEN
printf 'gh %s [%s]\n' "$*" "$token" >>"$STUB_LOG"
public=repos/cplieger/animap
case "$*" in
  "api repos/cplieger/animap-source/releases/latest --jq .tag_name")
    [ "$token" = export ] || exit 97
    cat "$STUB_DIR/latest-export"
    ;;
  "release download "*" --repo cplieger/animap-source --pattern animap.json --pattern animap.json.sha256 --dir "*" --clobber")
    [ "$token" = export ] && [ "$#" -eq 12 ] || exit 97
    cp "$STUB_DIR/export/animap.json" "$STUB_DIR/export/animap.json.sha256" "${11}"
    ;;
  "api $public/releases/latest --jq .tag_name")
    [ "$token" = public ] && [ -f "$STUB_DIR/latest-release" ] || {
      echo 'gh: Not Found (HTTP 404)' >&2
      exit 1
    }
    cat "$STUB_DIR/latest-release"
    ;;
  "release download v2026.10.20 --repo cplieger/animap --pattern animap.json --pattern animap.json.sha256 --dir "*)
    [ "$token" = public ] && [ "$#" -eq 11 ] || exit 97
    mkdir "${11}"
    cp "$STUB_DIR"/previous/animap.json* "${11}"
    ;;
  "api $public/git/ref/tags/"*" --jq .object.sha" | "api $public/releases/tags/"*" --jq .id")
    [ "$token" = public ] && [ "$#" -eq 4 ] || exit 97
    answer="$STUB_DIR/tags/$(basename "$2")-$4"
    if [ -f "$answer" ]; then
      cat "$answer"
    else
      printf '{"message":"Not Found","status":"404"}\n'
      echo 'gh: Not Found (HTTP 404)' >&2
      exit 1
    fi
    ;;
  "api $public/attestations/sha256:"*" --jq .attestations | length")
    [ "$token" = public ] && [ "$2" = "$public/attestations/sha256:$(cut -d ' ' -f 1 "$STUB_DIR/previous/animap.json.sha256")" ] || exit 97
    case "$(cat "$STUB_DIR/attestations")" in
      none)
        printf '{"message":"Not Found","status":"404"}\n'
        echo 'gh: Not Found (HTTP 404)' >&2
        exit 1
        ;;
      broken)
        echo 'gh: Server Error (HTTP 502)' >&2
        exit 1
        ;;
      *) cat "$STUB_DIR/attestations" ;;
    esac
    ;;
  "api $public/git/refs -f ref=refs/tags/"*" -f sha=$SHA")
    [ "$token" = public ] && [ "$#" -eq 6 ] || exit 97
    printf '{}\n'
    ;;
  "release create "*" animap.json animap.json.sha256 --repo cplieger/animap --title "*" --latest --verify-tag --notes-file "*)
    [ "$token" = public ] && [ "$#" -eq 13 ] && [ "$9" = "$3" ] || exit 97
    cmp -s animap.json "$STUB_DIR/export/animap.json" || exit 96
    "$SHA256SUM" animap.json | cmp -s - animap.json.sha256 || exit 96
    printf '%s\n' "$3" >"$STUB_DIR/created"
    cp animap.json.sha256 "$STUB_DIR/sidecar.created"
    cp "${13}" "$STUB_DIR/notes.created"
    ;;
  *)
    echo "stub gh: unexpected argv: $*" >&2
    exit 99
    ;;
esac
EOF
  token_check >"$STUB_DIR/bin/curl"
  cat >>"$STUB_DIR/bin/curl" <<'EOF'
printf 'curl %s\n' "$*" >>"$STUB_LOG"
latest=https://github.com/cplieger/animap/releases/latest/download/animap.json
if [ "$*" = "-sI -o /dev/null -w %{redirect_url} --connect-timeout 10 --max-time 20 $latest" ]; then
  printf 'https://github.com/cplieger/animap/releases/download/%s/animap.json' "$(cat "$STUB_DIR/created" 2>/dev/null)"
else
  echo "stub curl: unexpected argv: $*" >&2
  exit 99
fi
EOF
  token_check >"$STUB_DIR/bin/go"
  cat >>"$STUB_DIR/bin/go" <<'EOF'
printf 'go %s\n' "$*" >>"$STUB_LOG"
[ "$PWD" = "$REPO_COPY" ] || exit 97
# verify -in DIR/animap.json -sidecar DIR/animap.json.sha256 -previous FILE
# -write-sidecar FILE, then -accept-shrink, -accept-stale and
# -approved-sha256 $HASH when given.
unexpected() {
  echo "stub go: unexpected argv: $*" >&2
  exit 99
}
[ "$(printf '%s ' "$1" "$2" "$3" "$4" "$6" "$8" "${10}")" = "run ./cmd/animap verify -in -sidecar -previous -write-sidecar " ] || unexpected "$@"
case "$5" in */animap.json) ;; *) unexpected "$@" ;; esac
case "$9" in */previous/animap.json) ;; *) unexpected "$@" ;; esac
case "${11}" in */animap.json.sha256) ;; *) unexpected "$@" ;; esac
[ "$7" = "$5.sha256" ] && [ "${11}" != "$7" ] || exit 97
rest=" ${*:12}"
rest=${rest#" -accept-shrink"} rest=${rest#" -accept-stale"} rest=${rest#" -approved-sha256 $HASH"}
[ -z "${rest# }" ] || unexpected "$@"
if [ ! -f "$5" ] || [ ! -f "$7" ] || [ ! -f "$9" ] || [ ! -f "$9.sha256" ]; then
  echo "verify: open: no such file or directory" >&2
  exit 1
fi
cmp -s "$5" "$STUB_DIR/export/animap.json" || exit 96
cp "$7" "$STUB_DIR/sidecar.given"
if [ -n "${STUB_GO_FAILS:-}" ]; then
  printf '%s\n' "$STUB_GO_FAILS" >&2
  exit 1
fi
(cd "$(dirname "$5")" && "$SHA256SUM" animap.json) >"${11}"
cp "${11}" "$STUB_DIR/sidecar.written"
cat "$STUB_DIR/verdict.json"
EOF
  token_check >"$STUB_DIR/bin/sha256sum"
  cat >>"$STUB_DIR/bin/sha256sum" <<'EOF'
printf 'sha256sum %s\n' "$*" >>"$STUB_LOG"
echo "stub sha256sum: publish.sh leaves the checksum file to verify" >&2
exit 99
EOF
  token_check >"$STUB_DIR/bin/date"
  cat >>"$STUB_DIR/bin/date" <<'EOF'
case "$*" in
  '-u +%Y.%m.%d') cat "$STUB_DIR/day" ;;
  '-u +%H%M') echo 1205 ;;
  '+%s') echo 1000 ;;
  *)
    echo "stub date: unexpected argv: $*" >&2
    exit 99
    ;;
esac
EOF
  token_check >"$STUB_DIR/bin/sleep"
  cat >>"$STUB_DIR/bin/sleep" <<'EOF'
printf 'sleep %s\n' "$*" >>"$STUB_LOG"
exit 98
EOF
  chmod +x "$STUB_DIR"/bin/*
}

# publish [NAME=value...] [-- ARG...]: run the copied script in its
# repository with only the given options set and the given arguments, under
# $PUBLISH_SHELL (bash by default), setting _rc, _out, _err and _log. Each
# run starts from the default answers: the latest export is
# export-2026-10-20, there is a latest release with one attestation and no
# tag today, and verify finds a changed export after an earlier-shape
# release. verify
# copies the sidecar it is given to $STUB_DIR/sidecar.given and the one it
# writes to sidecar.written, and gh release create the released one to
# sidecar.created. STUB_GO_FAILS, when set, is the error verify fails with.
# $BEFORE_PUBLISH, when set, names a function that changes them.
publish() {
  local assign=() arg
  while [ "$#" -gt 0 ]; do
    arg=$1
    shift
    [ "$arg" = -- ] && break
    assign+=("$arg")
  done
  printf 'export-2026-10-20\n' >"$STUB_DIR/latest-export"
  printf '2026.10.21\n' >"$STUB_DIR/day"
  rm -f "$STUB_DIR/leaked" "$STUB_DIR/created" "$STUB_DIR/notes.created" "$STUB_DIR/sidecar."* "$STUB_DIR"/tags/* "$REPO_COPY/animap.json"
  printf 'v2026.10.20\n' >"$STUB_DIR/latest-release"
  echo 1 >"$STUB_DIR/attestations"
  printf '{"version":2}\n' >"$STUB_DIR/previous/animap.json"
  (cd "$STUB_DIR/previous" && "$SHA256SUM" animap.json >animap.json.sha256)
  verdict earlier-shape true
  [ -z "${BEFORE_PUBLISH:-}" ] || "$BEFORE_PUBLISH"
  : >"$STUB_LOG"
  _rc=0
  (cd "$REPO_COPY" && env -u DRY_RUN -u ACCEPT_STALE -u REASON -u ACCEPT_SHRINK -u EXPORT_TAG -u GITHUB_SHA -u APPROVED_SHA256 \
    -u ANIMAP_EXPORT_TOKEN -u GH_TOKEN -u GITHUB_TOKEN -u GITHUB_REPOSITORY \
    "${assign[@]}" "${PUBLISH_SHELL:-bash}" scripts/publish.sh "$@") >"$WORK/out" 2>"$WORK/err" || _rc=$?
  _out=$(cat "$WORK/out")
  _err=$(cat "$WORK/err")
  _log=$(cat "$STUB_LOG")
}

# logged <pattern>: whether a stub logged a line matching the ERE.
logged() { grep -Eq -- "$1" "$STUB_LOG"; }
