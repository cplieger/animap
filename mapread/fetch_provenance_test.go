package mapread

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Fetch takes a release only when GitHub's API reports it created by
// github-actions[bot], the author of a release a workflow's GITHUB_TOKEN
// creates. Any other creator is ErrProvenance, a record that is not the
// release's is ErrRelease, a failed status is a plain *StatusError, and
// none of them asks for an asset.
func TestFetchChecksTheCreator(t *testing.T) {
	const (
		doc      = "https://github.com" + assetPath
		side     = doc + ".sha256"
		idRecord = "https://api.github.com/repositories/1/releases/tags/" + tag
	)
	body := encodeSample(t)
	with := func(more map[string]reply) map[string]reply {
		r := map[string]reply{side: {status: http.StatusOK, body: sidecar(body)}, doc: {status: http.StatusOK, body: body}}
		maps.Copy(r, more)
		return r
	}
	record := func(rec string) map[string]reply {
		return with(map[string]reply{recordURL: {status: http.StatusOK, body: rec}})
	}
	answer := func(rp reply) map[string]reply { return with(map[string]reply{recordURL: rp}) }
	limited := http.Header{}
	limited.Set("X-RateLimit-Remaining", "0")
	limited.Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(30*time.Second).Unix(), 10))
	only := []string{recordURL}
	for _, tc := range []struct {
		replies map[string]reply
		// want is Refusal's answer; nil with code 0 is the document.
		want  error
		name  string
		asked []string
		// code is the *StatusError at recordURL the error carries, none when 0.
		code    int
		limited bool
	}{
		{name: "created by the publish workflow", replies: record(recordOf(tag, "github-actions[bot]")), asked: []string{recordURL, side, doc}},
		{name: "created by a person", replies: record(recordOf(tag, "cplieger")), want: ErrProvenance, asked: only},
		{name: "created by another app", replies: record(recordOf(tag, "renovate[bot]")), want: ErrProvenance, asked: only},
		{name: "created by a user named like the workflow", replies: record(recordOf(tag, "github-actions")), want: ErrProvenance, asked: only},
		{name: "created by a long login", replies: record(recordOf(tag, strings.Repeat("a", 4096))), want: ErrProvenance, asked: only},
		{name: "an empty author", replies: record(recordOf(tag, "")), want: ErrProvenance, asked: only},
		{name: "no author", replies: record(`{"tag_name":"` + tag + `"}`), want: ErrProvenance, asked: only},
		{name: "a null author", replies: record(`{"tag_name":"` + tag + `","author":null}`), want: ErrProvenance, asked: only},
		{name: "a record of another tag", replies: record(recordOf("v2026.10.15", "github-actions[bot]")), want: ErrRelease, asked: only},
		{name: "a record with no tag", replies: record(`{"author":{"login":"github-actions[bot]"}}`), want: ErrRelease, asked: only},
		{name: "a null record", replies: record("null"), want: ErrRelease, asked: only},
		{name: "a body that is not JSON", replies: record("<html></html>"), want: ErrRelease, asked: only},
		{name: "a record over its cap", replies: record(recordOf(tag, "github-actions[bot]") + strings.Repeat(" ", 1<<20)), want: ErrRelease, asked: only},
		{name: "a 404", replies: answer(reply{status: http.StatusNotFound}), code: http.StatusNotFound, asked: only},
		{name: "a rate-limited 403", replies: answer(reply{status: http.StatusForbidden, header: limited}), code: http.StatusForbidden, limited: true, asked: only},
		{name: "a 503", replies: answer(reply{status: http.StatusServiceUnavailable}), code: http.StatusServiceUnavailable, asked: only},
		{name: "a move on the API host", replies: with(map[string]reply{
			recordURL: {status: http.StatusMovedPermanently, location: idRecord},
			idRecord:  {status: http.StatusOK, body: recordOf(tag, "github-actions[bot]")},
		}), asked: []string{recordURL, idRecord, side, doc}},
		{name: "a move to another host", replies: answer(reply{status: http.StatusMovedPermanently, location: "https://example.org/r"}), want: ErrRedirect, code: http.StatusMovedPermanently, asked: only},
		{name: "a move to the source's host", replies: answer(reply{status: http.StatusMovedPermanently, location: "https://github.com/cplieger/animap/releases/tag/" + tag}), want: ErrRedirect, code: http.StatusMovedPermanently, asked: only},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := &network{replies: tc.replies, withRequest: true}
			got, err := (Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}).Fetch(t.Context(), &http.Client{Transport: n}, DefaultLimits())
			success := tc.want == nil && tc.code == 0
			switch {
			case success && (err != nil || got.Document == nil):
				t.Errorf("Fetch = %+v, %v; want the document", got, err)
			case !success && (err == nil || got.Document != nil):
				t.Errorf("Fetch = %+v, %v; want an error", got, err)
			case Refusal(err) != tc.want:
				t.Errorf("Refusal(%v) = %v, want %v", err, Refusal(err), tc.want)
			case tc.want == ErrProvenance && len(err.Error()) > 160:
				t.Errorf("error %q is %d bytes long, want the login cut short", err, len(err.Error()))
			}
			se, has := errors.AsType[*StatusError](err)
			if has != (tc.code != 0) || has && (se.Code != tc.code || se.URL != recordURL) {
				t.Errorf("Fetch error %v: StatusError %+v, %t; want HTTP %d from %s", err, se, has, tc.code, recordURL)
			}
			if has && (se.RateLimited() != tc.limited || tc.limited && se.RetryAfterHint() <= 0) {
				t.Errorf("RateLimited = %t with hint %v, want %t with a hint", se.RateLimited(), se.RetryAfterHint(), tc.limited)
			}
			if !slices.Equal(n.asked, tc.asked) {
				t.Errorf("asked %v, want %v", n.asked, tc.asked)
			}
		})
	}
}

// roundTripFunc is a RoundTripper from a function.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The record is asked for as the REST API's JSON at the API version its
// fields were read from, with no credential
// (https://docs.github.com/en/rest/about-the-rest-api/api-versions), and
// the assets with no API header.
func TestFetchAsksForTheRecord(t *testing.T) {
	const doc = "https://github.com" + assetPath
	body := encodeSample(t)
	n := &network{replies: map[string]reply{doc + ".sha256": {status: http.StatusOK, body: sidecar(body)}, doc: {status: http.StatusOK, body: body}}}
	sent := map[string]http.Header{}
	c := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sent[r.URL.String()] = r.Header.Clone()
		return n.RoundTrip(r)
	})}
	if _, err := (Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}).Fetch(t.Context(), c, DefaultLimits()); err != nil {
		t.Fatalf("Fetch = %v", err)
	}
	h, ok := sent[recordURL]
	if !ok || h.Get("Accept") != "application/vnd.github+json" || h.Get("X-GitHub-Api-Version") != "2022-11-28" || h.Get("Authorization") != "" {
		t.Errorf("record asked with %v, %t; want the API's JSON at 2022-11-28 and no credential", h, ok)
	}
	for _, u := range []string{doc + ".sha256", doc} {
		if h := sent[u]; h.Get("Accept") != "" || h.Get("X-GitHub-Api-Version") != "" {
			t.Errorf("%s asked with %v, want no API header", u, h)
		}
	}
}
