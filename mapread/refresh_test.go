package mapread

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	docURL     = "https://github.com" + assetPath
	sideURL    = docURL + ".sha256"
	tagPageURL = "https://github.com/cplieger/animap/releases/tag/" + tag
	// older and newer are dated tags either side of tag.
	older = "v2026.10.01"
	newer = "v2026.10.30"
)

// reasonSentinels is the item's list of Reason values and the error each
// matches.
var reasonSentinels = map[Reason]error{
	"provenance": ErrProvenance, "redirect": ErrRedirect, "release": ErrRelease, "checksum": ErrChecksum,
	"version": ErrVersion, "too_large": ErrTooLarge, "not_document": ErrNotDocument, "invalid": ErrInvalid,
	"build": ErrBuild,
}

// fastRetries shortens the wait between tries for one test.
func fastRetries(t *testing.T) {
	t.Helper()
	was := retryBaseDelay
	retryBaseDelay = time.Millisecond
	t.Cleanup(func() { retryBaseDelay = was })
}

// published is a network whose latest release is tag, publishing body.
func published(body string) *network {
	return &network{replies: map[string]reply{
		oldLatest: {status: http.StatusFound, location: tagPageURL},
		sideURL:   {status: http.StatusOK, body: sidecar(body)},
		docURL:    {status: http.StatusOK, body: body},
	}}
}

// indexer is a Refresher over n building an *Index; built receives each
// release Build is given.
func indexer(n *network, built *[]*Fetched) *Refresher[*Index] {
	return &Refresher[*Index]{
		Source: Source{Repo: "cplieger/animap"},
		Client: &http.Client{Transport: n},
		Build: func(f *Fetched) (*Index, error) {
			*built = append(*built, f)
			return NewIndex(f.Document), nil
		},
	}
}

func count(n *network, u string) int {
	c := 0
	for _, a := range n.asked {
		if a == u {
			c++
		}
	}
	return c
}

// edited is body with old replaced once by new, failing t when body has no old.
func edited(t *testing.T, body, old, new string) string {
	t.Helper()
	if !strings.Contains(body, old) {
		t.Fatalf("the sample has no %s", old)
	}
	return strings.Replace(body, old, new, 1)
}

// A Refresher with no Client, no Build or a Source that is not an https
// origin and owner/name fails before any request, keeping held and quoting
// nothing of the Source.
func TestRefreshNeedsAClientABuildAndASource(t *testing.T) {
	n := published(encodeSample(t))
	held := Held{Tag: older, Refused: &Refused{Tag: tag, Reason: "checksum"}}
	for _, tc := range []struct {
		edit func(r *Refresher[*Index])
		name string
	}{
		{name: "no Client", edit: func(r *Refresher[*Index]) { r.Client = nil }},
		{name: "no Build", edit: func(r *Refresher[*Index]) { r.Build = nil }},
		{name: "an http Base", edit: func(r *Refresher[*Index]) { r.Source.Base = "http://github.com" }},
		{name: "a Base with userinfo", edit: func(r *Refresher[*Index]) { r.Source.Base = "https://" + userinfo + "github.com" }},
		{name: "a Base with a query", edit: func(r *Refresher[*Index]) { r.Source.Base = "https://github.com" + queryAndTag }},
		{name: "a one-segment Repo", edit: func(r *Refresher[*Index]) { r.Source.Repo = "uSECRET" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var built []*Fetched
			r := indexer(n, &built)
			tc.edit(r)
			next, v, out, err := r.Refresh(t.Context(), held)
			if out != Failed || next != held || v != nil || err == nil {
				t.Errorf("Refresh = %+v, %v, %d, %v; want Failed, held kept and an error", next, v, out, err)
			}
			if Refusal(err) != nil || errors.Is(err, ErrBuild) {
				t.Errorf("Refresh error %v matches a refusal, want a plain error", err)
			}
			for _, m := range secretMarkers {
				if err != nil && strings.Contains(err.Error(), m) {
					t.Errorf("Refresh error %q carries %s", err, m)
				}
			}
		})
	}
	if len(n.asked) != 0 {
		t.Errorf("asked %v, want no request", n.asked)
	}
}

// The Reader fills each zero limit from DefaultLimits and names BuildID.
func TestRefresherReader(t *testing.T) {
	r := &Refresher[int]{Limits: Limits{MaxRows: 5}, BuildID: "app 1.2.0"}
	want := DefaultLimits()
	want.MaxRows = 5
	if got := r.Reader(); got != (Reader{Version: Version, Limits: want, Build: "app 1.2.0"}) {
		t.Errorf("Reader() = %+v, want version %d, %+v and the BuildID", got, Version, want)
	}
	if got := (&Refresher[int]{}).Reader(); got != (Reader{Version: Version, Limits: DefaultLimits()}) {
		t.Errorf("Reader() of a zero Refresher = %+v, want version %d and DefaultLimits", got, Version)
	}
}

// The latest release being the held one downloads nothing and clears an
// old refusal.
func TestRefreshUnchanged(t *testing.T) {
	fastRetries(t)
	n := published(encodeSample(t))
	var built []*Fetched
	r := indexer(n, &built)
	next, v, out, err := r.Refresh(t.Context(), Held{Tag: tag, Refused: &Refused{Tag: newer, Reason: "checksum", Reader: r.Reader()}})
	if out != Unchanged || next != (Held{Tag: tag}) || v != nil || err != nil {
		t.Errorf("Refresh = %+v, %v, %d, %v; want Unchanged and Held{Tag: %s}", next, v, out, err, tag)
	}
	if !slices.Equal(n.asked, []string{oldLatest}) || len(built) != 0 {
		t.Errorf("asked %v and built %d, want only the latest release asked", n.asked, len(built))
	}
}

// A new latest release is fetched, built and held, whatever was held
// before, an older tag than the held one included.
func TestRefreshLoaded(t *testing.T) {
	fastRetries(t)
	body := encodeSample(t)
	for _, tc := range []struct {
		name string
		held Held
	}{
		{name: "nothing held"},
		{name: "an older release held", held: Held{Tag: older}},
		{name: "a newer release held", held: Held{Tag: newer}},
		{name: "another release refused", held: Held{Tag: older, Refused: &Refused{Tag: newer, Reason: "checksum", Reader: Reader{Version: Version, Limits: DefaultLimits()}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := published(body)
			var built []*Fetched
			next, v, out, err := indexer(n, &built).Refresh(t.Context(), tc.held)
			if out != Loaded || next != (Held{Tag: tag}) || err != nil {
				t.Fatalf("Refresh = %+v, %d, %v; want Loaded and Held{Tag: %s}", next, out, err, tag)
			}
			if len(built) != 1 || built[0].SHA256 != sha256.Sum256([]byte(body)) || built[0].Bytes != int64(len(body)) {
				t.Fatalf("Build received %+v, want the one fetched release", built)
			}
			if _, ok := v.Anime(1); v == nil || !ok {
				t.Errorf("value = %v, want Build's index of the sample", v)
			}
		})
	}
}

// A latest release Held records as refused by the same Reader downloads
// nothing and answers a *RefusedError matching that Reason's sentinel; a
// refusal by another Reader, or of another tag, is downloaded again.
func TestRefreshStillRefused(t *testing.T) {
	fastRetries(t)
	body := encodeSample(t)
	for reason, sentinel := range reasonSentinels {
		t.Run(string(reason), func(t *testing.T) {
			n := published(body)
			var built []*Fetched
			r := indexer(n, &built)
			held := Held{Tag: older, Refused: &Refused{Tag: tag, Reason: reason, Reader: Reader{Version: Version, Limits: DefaultLimits()}}}
			next, v, out, err := r.Refresh(t.Context(), held)
			if out != StillRefused || next != held || v != nil {
				t.Errorf("Refresh = %+v, %v, %d; want StillRefused and held kept", next, v, out)
			}
			re, ok := errors.AsType[*RefusedError](err)
			if !ok || *re != (RefusedError{Tag: tag, Reason: reason}) {
				t.Errorf("Refresh error %v, want a *RefusedError for %s (%s)", err, tag, reason)
			}
			if !errors.Is(err, sentinel) {
				t.Errorf("Refresh error %v does not match %v", err, sentinel)
			}
			if want := map[bool]error{true: nil, false: sentinel}[reason == "build"]; Refusal(err) != want {
				t.Errorf("Refusal(%v) = %v, want %v", err, Refusal(err), want)
			}
			if !slices.Equal(n.asked, []string{oldLatest}) || len(built) != 0 {
				t.Errorf("asked %v and built %d, want only the latest release asked", n.asked, len(built))
			}
		})
	}
	reader := Reader{Version: Version, Limits: DefaultLimits()}
	for _, tc := range []struct {
		refused Refused
		name    string
	}{
		{name: "another Version", refused: Refused{Tag: tag, Reason: "version", Reader: Reader{Version: Version - 1, Limits: reader.Limits}}},
		{name: "other Limits", refused: Refused{Tag: tag, Reason: "too_large", Reader: Reader{Version: Version, Limits: Limits{MaxDocumentBytes: 1, MaxRows: 1, MaxRowBytes: 1, MaxEpisodes: 1}}}},
		{name: "another Build", refused: Refused{Tag: tag, Reason: "build", Reader: Reader{Version: Version, Limits: reader.Limits, Build: "app 1.1.0"}}},
		{name: "another tag", refused: Refused{Tag: newer, Reason: "checksum", Reader: reader}},
	} {
		t.Run("refused with "+tc.name, func(t *testing.T) {
			n := published(body)
			var built []*Fetched
			next, _, out, err := indexer(n, &built).Refresh(t.Context(), Held{Tag: older, Refused: &tc.refused})
			if out != Loaded || next != (Held{Tag: tag}) || err != nil || len(built) != 1 {
				t.Errorf("Refresh = %+v, %d, %v after building %d; want the release loaded", next, out, err, len(built))
			}
		})
	}
}

// A release Fetch refuses is recorded against the Reader, keeps the held
// tag, matches its sentinel, and is tried once.
func TestRefreshRejected(t *testing.T) {
	fastRetries(t)
	body := encodeSample(t)
	other := edited(t, body, `"notice":"n"`, `"notice":"m"`)
	v1 := edited(t, body, `"version":2`, `"version":1`)
	notDoc := edited(t, body, `{"version":2,`, `{"x":3,"version":2,`)
	invalid := edited(t, body, `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"not-a-time"`)
	serving := func(b string) map[string]reply {
		return map[string]reply{sideURL: {status: http.StatusOK, body: sidecar(b)}, docURL: {status: http.StatusOK, body: b}}
	}
	for _, tc := range []struct {
		replies map[string]reply
		want    error
		name    string
		reason  Reason
		limits  Limits
	}{
		{name: "another creator", reason: "provenance", want: ErrProvenance, replies: map[string]reply{recordURL: {status: http.StatusOK, body: recordOf(tag, "someone", body)}}},
		{name: "a redirect off the asset hosts", reason: "redirect", want: ErrRedirect, replies: map[string]reply{docURL: {status: http.StatusFound, location: "https://example.org/a"}}},
		{name: "another release's record", reason: "release", want: ErrRelease, replies: map[string]reply{recordURL: {status: http.StatusOK, body: recordOf(newer, "github-actions[bot]", body)}}},
		{name: "a body the sidecar does not name", reason: "checksum", want: ErrChecksum, replies: map[string]reply{docURL: {status: http.StatusOK, body: other}}},
		{name: "a body over the download cap", reason: "too_large", want: ErrTooLarge, limits: Limits{MaxDocumentBytes: int64(len(body) - 1)}},
		{name: "a document over a decode cap", reason: "too_large", want: ErrTooLarge, limits: Limits{MaxRows: 1}},
		{name: "a document of another version", reason: "version", want: ErrVersion, replies: serving(v1)},
		{name: "not a document", reason: "not_document", want: ErrNotDocument, replies: serving(notDoc)},
		{name: "an invalid document", reason: "invalid", want: ErrInvalid, replies: serving(invalid)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := published(body)
			maps.Copy(n.replies, tc.replies)
			var built []*Fetched
			r := indexer(n, &built)
			r.Limits = tc.limits
			r.BuildID = "app 1.2.0"
			held := Held{Tag: older, Refused: &Refused{Tag: newer, Reason: "checksum"}}
			next, v, out, err := r.Refresh(t.Context(), held)
			if out != Rejected || v != nil || len(built) != 0 {
				t.Errorf("Refresh = %v, %d after building %d; want Rejected and nothing built", v, out, len(built))
			}
			if next.Tag != older || next.Refused == nil || *next.Refused != (Refused{Tag: tag, Reason: tc.reason, Reader: r.Reader()}) {
				t.Errorf("next = %+v (refused %+v), want %s held and %s refused for %s", next, next.Refused, older, tag, tc.reason)
			}
			if !errors.Is(err, tc.want) || Refusal(err) != tc.want {
				t.Errorf("Refresh error %v, Refusal %v; want %v", err, Refusal(err), tc.want)
			}
			if c := count(n, recordURL); c != 1 {
				t.Errorf("asked the release record %d times, want a refusal tried once", c)
			}
		})
	}
}

// A refused document keeps Decode's own error in Refresh's, and Fetch
// returns that error itself.
func TestRefreshKeepsDecodeDetail(t *testing.T) {
	fastRetries(t)
	v1 := edited(t, encodeSample(t), `"version":2`, `"version":1`)
	n := published(v1)
	var built []*Fetched
	_, _, out, err := indexer(n, &built).Refresh(t.Context(), Held{})
	if ve, ok := errors.AsType[*VersionError](err); out != Rejected || !ok || ve.Found != 1 {
		t.Errorf("Refresh = %d, %v; want Rejected carrying the *VersionError of version 1", out, err)
	}
	_, err = (Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}).Fetch(t.Context(), &http.Client{Transport: published(v1)}, DefaultLimits())
	if _, ok := errors.AsType[*decodeError](err); ok {
		t.Errorf("Fetch error %v carries a *decodeError, want Decode's own error", err)
	}
	if ve, ok := errors.AsType[*VersionError](err); !ok || ve.Found != 1 || err.Error() != ve.Error() {
		t.Errorf("Fetch error %v, want Decode's *VersionError as it is", err)
	}
}

// A Build error refuses the release with reason build, and the caller's
// error stays matchable.
func TestRefreshBuildRefuses(t *testing.T) {
	fastRetries(t)
	errProjection := errors.New("projection over its budget")
	n := published(encodeSample(t))
	r := &Refresher[int]{
		Source: Source{Repo: "cplieger/animap"}, Client: &http.Client{Transport: n}, BuildID: "app 1.2.0",
		Build: func(*Fetched) (int, error) { return 7, errProjection },
	}
	next, v, out, err := r.Refresh(t.Context(), Held{Tag: older})
	if out != Rejected || v != 0 || next.Tag != older || next.Refused == nil || *next.Refused != (Refused{Tag: tag, Reason: "build", Reader: r.Reader()}) {
		t.Errorf("Refresh = %+v (refused %+v), %d, %d; want Rejected, %s held and %s refused for build", next, next.Refused, v, out, older, tag)
	}
	if !errors.Is(err, ErrBuild) || !errors.Is(err, errProjection) || Refusal(err) != nil {
		t.Errorf("Refresh error %v, want ErrBuild wrapping the Build's error and no mapread refusal", err)
	}
}

// A refused latest pointer is Failed, matches its sentinel and records
// nothing; a download that fails without a refusal is Failed and keeps the
// old refusal.
func TestRefreshFailed(t *testing.T) {
	fastRetries(t)
	body := encodeSample(t)
	held := Held{Tag: older, Refused: &Refused{Tag: newer, Reason: "checksum", Reader: Reader{Version: Version, Limits: DefaultLimits()}}}
	for _, tc := range []struct {
		replies map[string]reply
		refusal error
		name    string
		code    int
	}{
		{name: "latest points at a code tag", refusal: ErrRelease, code: http.StatusFound, replies: map[string]reply{oldLatest: {status: http.StatusFound, location: "https://github.com/cplieger/animap/releases/tag/mapread/v0.1.0"}}},
		{name: "latest answers 404", code: http.StatusNotFound, replies: map[string]reply{oldLatest: {status: http.StatusNotFound}}},
		{name: "the asset answers 404", code: http.StatusNotFound, replies: map[string]reply{docURL: {status: http.StatusNotFound}}},
		{name: "the sidecar's transfer fails", replies: map[string]reply{sideURL: {err: errors.New("connection reset")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := published(body)
			maps.Copy(n.replies, tc.replies)
			var built []*Fetched
			next, v, out, err := indexer(n, &built).Refresh(t.Context(), held)
			if out != Failed || next != held || v != nil || err == nil || len(built) != 0 {
				t.Errorf("Refresh = %+v, %v, %d, %v; want Failed with held kept", next, v, out, err)
			}
			if Refusal(err) != tc.refusal || (tc.refusal != nil && !errors.Is(err, tc.refusal)) {
				t.Errorf("Refusal(%v) = %v, want %v", err, Refusal(err), tc.refusal)
			}
			se, ok := errors.AsType[*StatusError](err)
			if ok != (tc.code != 0) || ok && (se.Code != tc.code || se.URL != "") {
				t.Errorf("Refresh error %v: StatusError %+v, %t; want HTTP %d with no URL", err, se, ok, tc.code)
			}
		})
	}
}

// Attempts bounds the tries of a transient answer: 0 is 3, a negative value
// is 1.
func TestRefreshAttempts(t *testing.T) {
	fastRetries(t)
	body := encodeSample(t)
	for name, at := range map[string]string{"latest": oldLatest, "asset": docURL} {
		for _, tc := range []struct {
			attempts, tries int
		}{{0, 3}, {1, 1}, {-2, 1}, {2, 2}, {4, 4}} {
			t.Run(fmt.Sprintf("%s with Attempts %d", name, tc.attempts), func(t *testing.T) {
				n := published(body)
				n.replies[at] = reply{status: http.StatusServiceUnavailable}
				var built []*Fetched
				r := indexer(n, &built)
				r.Attempts = tc.attempts
				_, _, out, err := r.Refresh(t.Context(), Held{})
				if se, ok := errors.AsType[*StatusError](err); out != Failed || !ok || se.Code != http.StatusServiceUnavailable {
					t.Errorf("Refresh = %d, %v; want Failed on the 503", out, err)
				}
				if c := count(n, at); c != tc.tries {
					t.Errorf("asked %s %d times with Attempts %d, want %d", at, c, tc.attempts, tc.tries)
				}
			})
		}
	}
}

// A rate limit is not retried: Failed, its hint readable on the error's
// *StatusError.
func TestRefreshRateLimited(t *testing.T) {
	fastRetries(t)
	body := encodeSample(t)
	for _, tc := range []struct {
		name string
		at   string
		rp   reply
		code int
		hint time.Duration
	}{
		{name: "a 429 on the asset", at: docURL, code: http.StatusTooManyRequests, hint: 7 * time.Second, rp: reply{status: http.StatusTooManyRequests, header: http.Header{"Retry-After": {"7"}}}},
		{name: "a rate-limited 403 on latest", at: oldLatest, code: http.StatusForbidden, hint: 30 * time.Second, rp: reply{status: http.StatusForbidden, header: http.Header{"Retry-After": {"30"}, "X-Ratelimit-Remaining": {"0"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := published(body)
			n.replies[tc.at] = tc.rp
			var built []*Fetched
			_, _, out, err := indexer(n, &built).Refresh(t.Context(), Held{})
			se, ok := errors.AsType[*StatusError](err)
			if out != Failed || !ok || se.Code != tc.code || !se.RateLimited() || se.RetryAfterHint() != tc.hint || se.URL != "" {
				t.Errorf("Refresh = %d, %v (StatusError %+v); want Failed, HTTP %d rate limited for %s with no URL", out, err, se, tc.code, tc.hint)
			}
			if c := count(n, tc.at); c != 1 {
				t.Errorf("asked %s %d times, want a rate limit tried once", tc.at, c)
			}
		})
	}
}

// Refresh's error texts name where it failed and what answered, from what
// mapread read.
func TestRefreshErrorTexts(t *testing.T) {
	fastRetries(t)
	body := encodeSample(t)
	for _, tc := range []struct {
		replies map[string]reply
		name    string
		want    string
	}{
		{name: "a refused latest pointer", want: "mapread: latest release: refused (release): HTTP 302", replies: map[string]reply{oldLatest: {status: http.StatusFound, location: "https://github.com/cplieger/animap/releases/tag/latest"}}},
		{name: "a rate limit", want: "mapread: latest release: HTTP 429, rate limited", replies: map[string]reply{oldLatest: {status: http.StatusTooManyRequests}}},
		{name: "a status on the asset", want: "mapread: release " + tag + ": HTTP 404", replies: map[string]reply{docURL: {status: http.StatusNotFound}}},
		{name: "a checksum refusal", want: "mapread: release " + tag + ": refused (checksum)", replies: map[string]reply{sideURL: {status: http.StatusOK, body: "abc  animap.json\n"}}},
		{name: "a refused document", want: "mapread: release " + tag + ": refused (version): mapread: document is version 1, this reader reads version 2", replies: func() map[string]reply {
			v1 := strings.Replace(body, `"version":2`, `"version":1`, 1)
			return map[string]reply{sideURL: {status: http.StatusOK, body: sidecar(v1)}, docURL: {status: http.StatusOK, body: v1}}
		}()},
		{name: "a failed transfer", want: "mapread: release " + tag + ": request failed", replies: map[string]reply{docURL: {err: errors.New("dial tcp github.com:443: boom")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := published(body)
			maps.Copy(n.replies, tc.replies)
			var built []*Fetched
			if _, _, _, err := indexer(n, &built).Refresh(t.Context(), Held{}); err == nil || err.Error() != tc.want {
				t.Errorf("Refresh error = %v, want %q", err, tc.want)
			}
		})
	}
	if got := (&StatusError{Code: http.StatusBadGateway}).Error(); got != "HTTP 502" {
		t.Errorf("StatusError with no URL = %q, want %q", got, "HTTP 502")
	}
	if got := (&RefusedError{Tag: tag, Reason: "checksum"}).Error(); got != "mapread: release "+tag+" was refused before by this reader (checksum)" {
		t.Errorf("RefusedError = %q, want the tag and the reason", got)
	}
}

// Every sentinel Refusal reports has its Reason, and a Reason this mapread
// does not know matches nothing.
func TestRefusedErrorReasons(t *testing.T) {
	for _, s := range refusals {
		var found bool
		for reason, sentinel := range reasonSentinels {
			if sentinel == s {
				found = true
				if got := (&RefusedError{Tag: tag, Reason: reason}).Unwrap(); got != s {
					t.Errorf("RefusedError reason %s unwraps to %v, want %v", reason, got, s)
				}
			}
		}
		if !found {
			t.Errorf("refusal %v has no Reason in the item's list", s)
		}
	}
	if got := (&RefusedError{Tag: tag, Reason: "build"}).Unwrap(); got != ErrBuild {
		t.Errorf("RefusedError reason build unwraps to %v, want ErrBuild", got)
	}
	if got := (&RefusedError{Tag: tag, Reason: "shrunk"}).Unwrap(); got != nil {
		t.Errorf("RefusedError of an unknown reason unwraps to %v, want nil", got)
	}
}

// Held persists with the item's member names, Limits with snake_case ones;
// the member order follows the fields', which lint sets.
func TestHeldJSON(t *testing.T) {
	held := Held{Tag: older, Refused: &Refused{Tag: tag, Reason: "checksum", Reader: Reader{
		Version: 2, Limits: Limits{MaxDocumentBytes: 1, MaxRows: 2, MaxRowBytes: 3, MaxEpisodes: 4}, Build: "app 1.2.0",
	}}}
	const want = `{"refused":{"tag":"v2026.10.16","reason":"checksum","reader":{"build":"app 1.2.0",` +
		`"limits":{"max_document_bytes":1,"max_rows":2,"max_row_bytes":3,"max_episodes":4},"version":2}},"tag":"v2026.10.01"}`
	b, err := json.Marshal(held)
	if err != nil || string(b) != want {
		t.Errorf("json.Marshal(Held) = %s, %v; want %s", b, err, want)
	}
	var back Held
	if err := json.Unmarshal([]byte(want), &back); err != nil || back.Tag != held.Tag || back.Refused == nil || *back.Refused != *held.Refused {
		t.Errorf("json.Unmarshal = %+v, %v; want %+v", back, err, held)
	}
	for _, tc := range []struct {
		v    any
		want string
	}{
		{v: Held{}, want: `{}`},
		{v: Reader{Version: 2}, want: `{"limits":{"max_document_bytes":0,"max_rows":0,"max_row_bytes":0,"max_episodes":0},"version":2}`},
	} {
		if b, err := json.Marshal(tc.v); err != nil || string(b) != tc.want {
			t.Errorf("json.Marshal(%+v) = %s, %v; want %s", tc.v, b, err, tc.want)
		}
	}
}
