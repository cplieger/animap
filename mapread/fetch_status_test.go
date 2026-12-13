package mapread

import (
	"errors"
	"maps"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/cplieger/go/httpclient/v2"
)

// request is one of the requests Latest and Fetch make, run against a
// network whose answer at url is the reply given, and a release's at every
// other URL.
type request struct {
	run  func(t *testing.T, rp reply) error
	name string
	url  string
}

func requests(t *testing.T) []request {
	t.Helper()
	const doc = "https://github.com" + assetPath
	body := encodeSample(t)
	ok := map[string]reply{doc + ".sha256": {status: http.StatusOK, body: sidecar(body)}, doc: {status: http.StatusOK, body: body}}
	fetch := func(at string) func(*testing.T, reply) error {
		return func(t *testing.T, rp reply) error {
			r := maps.Clone(ok)
			r[at] = rp
			_, err := (Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}).Fetch(t.Context(), &http.Client{Transport: &network{replies: r}}, DefaultLimits())
			return err
		}
	}
	return []request{
		{name: "latest", url: oldLatest, run: func(t *testing.T, rp reply) error {
			_, err := (Source{Repo: "cplieger/animap"}).Latest(t.Context(), &http.Client{Transport: &network{replies: map[string]reply{oldLatest: rp}}})
			return err
		}},
		{name: "release record", url: recordURL, run: fetch(recordURL)},
		{name: "sidecar", url: doc + ".sha256", run: fetch(doc + ".sha256")},
		{name: "asset", url: doc, run: fetch(doc)},
	}
}

// A failed status says nothing about the release: it refuses nothing and is
// a plain *StatusError of the URL that answered. 408 and 5xx are transient,
// less the 5xx whose answer repeats (RFC 9110 15.6.2 and 15.6.6, RFC 2295
// 8.1, RFC 5842 7.2, RFC 2774 7, RFC 6585 6). A 425 answers TLS early data,
// which net/http never sends (RFC 8470 5.2), and a 429 waits for its own
// hint (RFC 6585 4).
func TestStatusClasses(t *testing.T) {
	for _, tc := range []struct {
		code      int
		transient bool
	}{
		{code: 400},
		{code: 401},
		{code: 403},
		{code: 404},
		{code: 408, transient: true},
		{code: 410},
		{code: 425},
		{code: 429},
		{code: 500, transient: true},
		{code: 501},
		{code: 503, transient: true},
		{code: 505},
		{code: 506},
		{code: 508},
		{code: 510},
		{code: 511},
		{code: 599, transient: true},
	} {
		for _, rq := range requests(t) {
			t.Run(rq.name+" "+strconv.Itoa(tc.code), func(t *testing.T) {
				err := rq.run(t, reply{status: tc.code})
				if err == nil {
					t.Fatal("got no error")
				}
				if got := Refusal(err); got != nil {
					t.Errorf("Refusal(%v) = %v, want nil", err, got)
				}
				se, ok := errors.AsType[*StatusError](err)
				if !ok || se.Code != tc.code || se.URL != rq.url {
					t.Fatalf("error %v: StatusError %+v, %t; want HTTP %d from %s", err, se, ok, tc.code, rq.url)
				}
				if se.IsTransient() != tc.transient || httpclient.IsTransient(err) != tc.transient {
					t.Errorf("IsTransient = %t, httpclient.IsTransient = %t; want %t", se.IsTransient(), httpclient.IsTransient(err), tc.transient)
				}
				if se.RateLimited() != (tc.code == http.StatusTooManyRequests) || se.RetryAfterHint() != 0 {
					t.Errorf("RateLimited = %t, RetryAfterHint = %v; want %t and none", se.RateLimited(), se.RetryAfterHint(), tc.code == http.StatusTooManyRequests)
				}
			})
		}
	}
}

// GitHub marks a rate limit with a 429, or a 403 carrying Retry-After or
// x-ratelimit-remaining 0; the wait is Retry-After's seconds, else until
// x-ratelimit-reset's UTC epoch second
// (https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api#handle-rate-limit-errors-appropriately).
// A hint is at most httpclient.RetryAfterCap and zero when no time is usable.
func TestRateLimitHints(t *testing.T) {
	reset := func(d time.Duration) string { return strconv.FormatInt(time.Now().Add(d).Unix(), 10) }
	h := func(kv ...string) http.Header {
		hd := http.Header{}
		for i := 0; i < len(kv); i += 2 {
			hd.Set(kv[i], kv[i+1])
		}
		return hd
	}
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	for _, tc := range []struct {
		header  http.Header
		name    string
		code    int
		lo, hi  time.Duration
		limited bool
	}{
		{name: "a 403 with Retry-After", code: 403, header: h("Retry-After", "30"), limited: true, lo: 30 * time.Second, hi: 30 * time.Second},
		{name: "a 403 with no requests remaining", code: 403, header: h("X-RateLimit-Remaining", "0"), limited: true},
		{name: "a 403 with no requests remaining and a reset", code: 403, header: h("X-RateLimit-Remaining", "0", "X-RateLimit-Reset", reset(30*time.Second)), limited: true, lo: 28 * time.Second, hi: 30 * time.Second},
		{name: "a 403 with a reset an hour ahead", code: 403, header: h("X-RateLimit-Remaining", "0", "X-RateLimit-Reset", reset(time.Hour)), limited: true, lo: httpclient.RetryAfterCap, hi: httpclient.RetryAfterCap},
		{name: "a 403 with a past reset", code: 403, header: h("X-RateLimit-Remaining", "0", "X-RateLimit-Reset", reset(-time.Minute)), limited: true},
		{name: "a 403 with a malformed reset", code: 403, header: h("X-RateLimit-Remaining", "0", "X-RateLimit-Reset", "soon"), limited: true},
		{name: "a 403 with a reset alone", code: 403, header: h("X-RateLimit-Reset", reset(30*time.Second))},
		{name: "a 403 with requests remaining", code: 403, header: h("X-RateLimit-Remaining", "1", "X-RateLimit-Reset", reset(30*time.Second))},
		{name: "a plain 403", code: 403},
		{name: "a 404 with Retry-After", code: 404, header: h("Retry-After", "30")},
		{name: "a 503 with Retry-After", code: 503, header: h("Retry-After", "30")},
		{name: "a 429 with a reset alone", code: 429, header: h("X-RateLimit-Reset", reset(30*time.Second)), limited: true, lo: 28 * time.Second, hi: 30 * time.Second},
		{name: "a 429 with an hour's Retry-After", code: 429, header: h("Retry-After", "3600"), limited: true, lo: httpclient.RetryAfterCap, hi: httpclient.RetryAfterCap},
		{name: "a 429 with a past Retry-After date", code: 429, header: h("Retry-After", past), limited: true},
		{name: "a 429 with a malformed Retry-After", code: 429, header: h("Retry-After", "soon"), limited: true},
		{name: "a 429 with Retry-After and a reset", code: 429, header: h("Retry-After", "10", "X-RateLimit-Reset", reset(45*time.Second)), limited: true, lo: 10 * time.Second, hi: 10 * time.Second},
	} {
		for _, rq := range requests(t) {
			t.Run(rq.name+" "+tc.name, func(t *testing.T) {
				err := rq.run(t, reply{status: tc.code, header: tc.header})
				se, ok := errors.AsType[*StatusError](err)
				if !ok || se.Code != tc.code {
					t.Fatalf("error %v: StatusError %+v, %t; want HTTP %d", err, se, ok, tc.code)
				}
				if got := Refusal(err); got != nil {
					t.Errorf("Refusal(%v) = %v, want nil", err, got)
				}
				if se.RateLimited() != tc.limited {
					t.Errorf("RateLimited = %t, want %t", se.RateLimited(), tc.limited)
				}
				if d := se.RetryAfterHint(); d < tc.lo || d > tc.hi {
					t.Errorf("RetryAfterHint = %v, want %v to %v", d, tc.lo, tc.hi)
				}
				if tc.limited && (se.IsTransient() || httpclient.IsTransient(err)) {
					t.Errorf("a rate limit is transient: IsTransient %t, httpclient.IsTransient %t", se.IsTransient(), httpclient.IsTransient(err))
				}
			})
		}
	}
}
