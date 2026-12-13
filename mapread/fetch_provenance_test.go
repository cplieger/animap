package mapread

import (
	"crypto/sha256"
	"encoding/hex"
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
// creates, and its animap.json and sidecar uploaded by that account, the
// animap.json being the bytes the record's digest names. Any other creator
// or uploader is ErrProvenance, asking for no asset, and so is a digest
// not in sha256 hex or a body the digest does not name. A record that is not the release's is ErrRelease, a
// record that does not arrive whole refuses nothing, a failed status is a
// plain *StatusError, and none of them asks for an asset.
func TestFetchChecksTheCreator(t *testing.T) {
	const (
		doc      = "https://github.com" + assetPath
		side     = doc + ".sha256"
		idRecord = "https://api.github.com/repositories/1/releases/tags/" + tag
		bot      = "github-actions[bot]"
	)
	body := encodeSample(t)
	docAsset, sideAsset := assetOf("animap.json", bot, body), assetOf("animap.json.sha256", bot, sidecar(body))
	assets := docAsset + "," + sideAsset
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
	only, all := []string{recordURL}, []string{recordURL, side, doc}
	for _, tc := range []struct {
		replies map[string]reply
		// want is Refusal's answer; nil with code 0 and plain false is the document.
		want  error
		name  string
		asked []string
		// code is the *StatusError at recordURL the error carries, none when 0.
		code    int
		limited bool
		// plain is an error with no sentinel and no *StatusError.
		plain bool
	}{
		{name: "created by the publish workflow", replies: record(recordOf(tag, bot, body)), asked: all},
		{name: "created by a person", replies: record(recordOf(tag, "cplieger", body)), want: ErrProvenance, asked: only},
		{name: "created by another app", replies: record(recordOf(tag, "renovate[bot]", body)), want: ErrProvenance, asked: only},
		{name: "created by a user named like the workflow", replies: record(recordOf(tag, "github-actions", body)), want: ErrProvenance, asked: only},
		{name: "created by a long login", replies: record(recordOf(tag, strings.Repeat("a", 4096), body)), want: ErrProvenance, asked: only},
		{name: "an empty author", replies: record(recordOf(tag, "", body)), want: ErrProvenance, asked: only},
		{name: "no author", replies: record(`{"tag_name":"` + tag + `","assets":[` + assets + `]}`), want: ErrProvenance, asked: only},
		{name: "a null author", replies: record(`{"tag_name":"` + tag + `","author":null,"assets":[` + assets + `]}`), want: ErrProvenance, asked: only},
		{name: "the document uploaded by a person", replies: record(recordWith(tag, bot, assetOf("animap.json", "cplieger", body), sideAsset)), want: ErrProvenance, asked: only},
		{name: "the sidecar uploaded by a person", replies: record(recordWith(tag, bot, docAsset, assetOf("animap.json.sha256", "cplieger", sidecar(body)))), want: ErrProvenance, asked: only},
		{name: "the document uploaded by a long login", replies: record(recordWith(tag, bot, assetOf("animap.json", strings.Repeat("a", 4096), body), sideAsset)), want: ErrProvenance, asked: only},
		{name: "an asset with a null uploader", replies: record(recordWith(tag, bot, `{"name":"animap.json","uploader":null,"digest":"sha256:`+sum(body)+`"}`, sideAsset)), want: ErrProvenance, asked: only},
		{name: "no assets", replies: record(recordWith(tag, bot)), want: ErrProvenance, asked: only},
		{name: "no sidecar listed", replies: record(recordWith(tag, bot, docAsset)), want: ErrProvenance, asked: only},
		{name: "the document listed twice", replies: record(recordWith(tag, bot, docAsset, docAsset, sideAsset)), want: ErrProvenance, asked: only},
		{name: "another asset uploaded by a person", replies: record(recordWith(tag, bot, docAsset, sideAsset, assetOf("notes.txt", "cplieger", "notes"))), asked: all},
		{name: "a digest naming other bytes", replies: record(recordWith(tag, bot, assetOf("animap.json", bot, body+" "), sideAsset)), want: ErrProvenance, asked: all},
		{name: "a null digest", replies: record(recordWith(tag, bot, `{"name":"animap.json","uploader":{"login":"`+bot+`"},"digest":null}`, sideAsset)), want: ErrProvenance, asked: only},
		{name: "a digest not in sha256 hex", replies: record(recordWith(tag, bot, `{"name":"animap.json","uploader":{"login":"`+bot+`"},"digest":"sha256:`+strings.ToUpper(sum(body))+`"}`, sideAsset)), want: ErrProvenance, asked: only},
		{name: "a record of another tag", replies: record(recordOf("v2026.10.15", bot, body)), want: ErrRelease, asked: only},
		{name: "a record with no tag", replies: record(`{"author":{"login":"` + bot + `"},"assets":[` + assets + `]}`), want: ErrRelease, asked: only},
		{name: "a null record", replies: record("null"), want: ErrRelease, asked: only},
		{name: "a record over its cap", replies: record(recordOf(tag, bot, body) + strings.Repeat(" ", 1<<20)), want: ErrRelease, asked: only},
		{name: "a body that is not JSON", replies: record("<html></html>"), plain: true, asked: only},
		{name: "a record cut short", replies: record(recordOf(tag, bot, body)[:60]), plain: true, asked: only},
		{name: "an empty body", replies: record(""), plain: true, asked: only},
		{name: "a 404", replies: answer(reply{status: http.StatusNotFound}), code: http.StatusNotFound, asked: only},
		{name: "a rate-limited 403", replies: answer(reply{status: http.StatusForbidden, header: limited}), code: http.StatusForbidden, limited: true, asked: only},
		{name: "a 503", replies: answer(reply{status: http.StatusServiceUnavailable}), code: http.StatusServiceUnavailable, asked: only},
		{name: "a move on the API host", replies: with(map[string]reply{
			recordURL: {status: http.StatusMovedPermanently, location: idRecord},
			idRecord:  {status: http.StatusOK, body: recordOf(tag, bot, body)},
		}), asked: []string{recordURL, idRecord, side, doc}},
		{name: "a move to another host", replies: answer(reply{status: http.StatusMovedPermanently, location: "https://example.org/r"}), want: ErrRedirect, code: http.StatusMovedPermanently, asked: only},
		{name: "a move to the source's host", replies: answer(reply{status: http.StatusMovedPermanently, location: "https://github.com/cplieger/animap/releases/tag/" + tag}), want: ErrRedirect, code: http.StatusMovedPermanently, asked: only},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := &network{replies: tc.replies, withRequest: true}
			got, err := (Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}).Fetch(t.Context(), &http.Client{Transport: n}, DefaultLimits())
			success := tc.want == nil && tc.code == 0 && !tc.plain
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

// sum is body's SHA-256 in lowercase hex.
func sum(body string) string {
	s := sha256.Sum256([]byte(body))
	return hex.EncodeToString(s[:])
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
