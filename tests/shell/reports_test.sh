#!/usr/bin/env bash
# scripts/reports.sh against a stub of gh: which reports it answers, with
# which words, which it closes, and what stops it. The stub logs each call
# with the token it got and refuses an argv the script does not send.
# REPORTS_SH points the suite at another copy for a red-check.
# SC2015: lib.sh verdict helpers return 0. SC2016: the stub stays literal.
# shellcheck disable=SC2015,SC2016
set -u

# shellcheck source-path=SCRIPTDIR
. "$(dirname -- "$0")/lib.sh"
new_workdir >/dev/null

ENTRYPOINT="${REPORTS_SH:-$REPO_ROOT/scripts/reports.sh}"
STUB="$WORK/stub"
export STUB
mkdir -p "$STUB/bin"
cat >"$STUB/bin/gh" <<'EOS'
#!/usr/bin/env bash
printf 'gh %s [%s]\n' "$*" "${GH_TOKEN:-none}" >>"$STUB/log"
if [ -n "${ANIMAP_EXPORT_TOKEN:-}" ]; then
  echo "stub gh: the export token is in the environment" >&2
  exit 95
fi
own=repos/cplieger/animap
case "$*" in
  "api repos/cplieger/animap-source/releases/latest --jq .tag_name") [ "$GH_TOKEN" = export ] && echo export-2026-10-20 ;;
  "release download export-2026-10-20 --repo cplieger/animap-source --pattern census.json --dir "*)
    [ "$GH_TOKEN" = export ] && cp "$STUB/census.json" "$9"
    ;;
  "api $own/releases/latest") [ "$GH_TOKEN" = public ] && cat "$STUB/release.json" ;;
  "api $own/issues/"*" --jq "*) [ "$GH_TOKEN" = public ] && jq -r "$4" "$STUB/issue-${2##*/}.json" ;;
  "api --paginate $own/issues/"*"/comments --jq "*)
    n=${3%/comments}
    [ "$GH_TOKEN" = public ] && jq -r "$5" "$STUB/comments-${n##*/}.json"
    ;;
  "issue comment "*" --repo cplieger/animap --body-file "*) [ "$GH_TOKEN" = public ] && cp "$7" "$STUB/said-$3" ;;
  "issue close "*" --repo cplieger/animap --reason completed") [ "$GH_TOKEN" = public ] && : >"$STUB/closed-$3" ;;
  *)
    echo "stub gh: unexpected argv: $*" >&2
    exit 99
    ;;
esac
EOS
chmod +x "$STUB/bin/gh"

HASH=$(printf '%064d' 0 | tr 0 a)

# issue N STATE LABEL [REASON]: public issue N as the API gives it, with no
# comment, REASON why it is in STATE.
issue() {
  printf '{"number":%s,"state":"%s","state_reason":'"${4:-null}"',"labels":[{"name":"bug"},{"name":"%s"}],"body":"$(touch %s/ran)"}\n' "$1" "$2" "$3" "$STUB" >"$STUB/issue-$1.json"
  printf '[]\n' >"$STUB/comments-$1.json"
}

# reports ANSWERS: run the script on an export whose record holds ANSWERS,
# setting _rc and _err.
reports() {
  rm -f "$STUB"/said-* "$STUB"/closed-* "$STUB/log"
  printf '{"content_hash":"%s"%s,"census":{}}\n' "$HASH" "${1:+,\"issues\":$1}" >"$STUB/census.json"
  _rc=0
  env -u GITHUB_REPOSITORY ANIMAP_EXPORT_TOKEN=export GH_TOKEN=public PATH="$STUB/bin:$PATH" bash "$ENTRYPOINT" >"$WORK/out" 2>"$WORK/err" || _rc=$?
  _err=$(cat "$WORK/err")
}

# said N PATTERN: whether the comment on issue N holds the ERE.
said() { [ -f "$STUB/said-$1" ] && grep -Eq -- "$2" "$STUB/said-$1"; }
silent() { ! ls "$STUB"/said-* "$STUB"/closed-* >/dev/null 2>&1; }

printf '{"tag_name":"v2026.10.20","body":"content_hash: %s\\r\\nrevision: x"}\n' "$HASH" >"$STUB/release.json"
for n in 5 6 7; do issue "$n" open mapping; done

reports '[{"issue":5,"checked":25,"changed":3,"open":0},{"issue":6,"checked":2,"changed":0,"open":3},{"issue":7,"checked":0,"changed":0,"open":0}]'
[ "$_rc" -eq 0 ] && ok "three answers" || no "three answers" "exit $_rc: $_err"
said 5 'Matches checked: 25\. Matches changed: 3\. \[Release v2026\.10\.20\]\(https://github\.com/cplieger/animap/releases/tag/v2026\.10\.20\)' && [ -f "$STUB/closed-5" ] \
  && ok "a changed one names the release and is closed" || no "a changed one names the release and is closed" "$(cat "$STUB/said-5")"
said 6 'Matches checked: 2\. Matches changed: 0\. Matches with no clear answer: 3\. The file stays as it was' && [ -f "$STUB/closed-6" ] \
  && ok "an unchanged one is closed" || no "an unchanged one is closed" "$(cat "$STUB/said-6")"
said 7 'does not know the anime or the episode' && [ ! -f "$STUB/closed-7" ] \
  && ok "one with no anime stays open" || no "one with no anime stays open" "$(cat "$STUB/said-7")"
[ ! -e "$STUB/ran" ] && ok "an issue's text is never run" || no "an issue's text is never run" ""

mine='[{"id":1,"user":{"login":"github-actions[bot]"},"body":"%s\\nThank you"}]\n'
# shellcheck disable=SC2059
printf "$mine" '<!-- animap: checked -->' >"$STUB/comments-5.json"
# shellcheck disable=SC2059
printf "$mine" '<!-- animap: not found -->' >"$STUB/comments-6.json"
printf '[{"id":1,"user":{"login":"someone"},"body":"<!-- animap: checked -->"}]\n' >"$STUB/comments-7.json"
reports '[{"issue":5,"checked":25,"changed":3,"open":0},{"issue":6,"checked":2,"changed":0,"open":0},{"issue":7,"checked":2,"changed":0,"open":0}]'
[ "$_rc" -eq 0 ] && [ ! -f "$STUB/said-5" ] && [ -f "$STUB/closed-5" ] \
  && ok "one answered and not closed is closed without a second comment" || no "one answered and not closed is closed without a second comment" "exit $_rc: $_err"
[ -f "$STUB/closed-6" ] && ok "one that names its anime at last is answered" || no "one that names its anime at last is answered" "$_err"
[ -f "$STUB/closed-7" ] && ok "a person's copy of the mark counts for nothing" || no "a person's copy of the mark counts for nothing" "$_err"

issue 5 open mapping '"reopened"'
# shellcheck disable=SC2059
printf "$mine" '<!-- animap: checked -->' >"$STUB/comments-5.json"
reports '[{"issue":5,"checked":25,"changed":3,"open":0}]'
[ "$_rc" -eq 0 ] && silent && ok "an answered one opened again is left" || no "an answered one opened again is left" "exit $_rc: $_err"

issue 5 open mapping '"reopened"'
reports '[{"issue":5,"checked":25,"changed":3,"open":0}]'
[ -f "$STUB/said-5" ] && [ -f "$STUB/closed-5" ] && ok "one opened again before its answer is answered and closed" || no "one opened again before its answer is answered and closed" "exit $_rc: $_err"

issue 5 open mapping
rm "$STUB/issue-6.json"
reports '[{"issue":6,"checked":2,"changed":0,"open":0},{"issue":5,"checked":25,"changed":3,"open":0}]'
[ "$_rc" -ne 0 ] && [ -f "$STUB/closed-5" ] && printf '%s' "$_err" | grep -q 'issue 6 was not answered' \
  && ok "one that fails is named and stops no other" || no "one that fails is named and stops no other" "exit $_rc: $_err"

issue 5 closed mapping '"completed"'
issue 6 open question
reports '[{"issue":5,"checked":25,"changed":3,"open":0},{"issue":6,"checked":2,"changed":0,"open":0}]'
[ "$_rc" -eq 0 ] && silent && ok "a closed one and one without the label are left" || no "a closed one and one without the label are left" "exit $_rc: $_err"

issue 5 open mapping
for bad in '[{"issue":"5","checked":1,"changed":0,"open":0}]' '[{"issue":5,"checked":1}]' '[{"issue":5,"checked":1.5,"changed":0,"open":0}]' '[{"issue":-5,"checked":1,"changed":0,"open":0}]'; do
  reports "$bad"
  [ "$_rc" -ne 0 ] && silent && ok "refused: $bad" || no "refused: $bad" "exit $_rc: $_err"
done

reports ''
[ "$_rc" -eq 0 ] && silent && ok "an export with no answers" || no "an export with no answers" "exit $_rc: $_err"

printf '{"tag_name":"v2026.10.13","body":"content_hash: other"}\n' >"$STUB/release.json"
reports '[{"issue":5,"checked":25,"changed":3,"open":0}]'
[ "$_rc" -eq 0 ] && silent && grep -q 'its answers wait' "$WORK/out" \
  && ok "answers wait for the release that carries them" || no "answers wait for the release that carries them" "exit $_rc: $_err"

report
