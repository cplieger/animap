package mapread

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// urlParts are texts only a URL brings into an error: a scheme, the hosts
// and paths mapread asks, and a query. No node of a Refresh error may hold
// one.
var urlParts = []string{"://", "github.com", "githubusercontent", "/releases", "cplieger/animap", "/repos/", "?"}

// walkErr calls visit on err and on every error below it, through both
// Unwrap shapes.
func walkErr(err error, visit func(error)) {
	if err == nil {
		return
	}
	visit(err)
	switch u := err.(type) {
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			walkErr(e, visit)
		}
	case interface{ Unwrap() error }:
		walkErr(u.Unwrap(), visit)
	}
}

// urlFree fails t for each node of err's tree whose text holds a URL part
// or a secret marker, and for each *StatusError node with a URL.
func urlFree(t *testing.T, err error) {
	t.Helper()
	walkErr(err, func(e error) {
		text := e.Error()
		for _, parts := range [][]string{urlParts, secretMarkers} {
			for _, p := range parts {
				if strings.Contains(text, p) {
					t.Errorf("error node %q (%T) holds %q", text, e, p)
				}
			}
		}
		if se, ok := e.(*StatusError); ok && se.URL != "" {
			t.Errorf("error node %T holds URL %q", e, se.URL)
		}
	})
}

// Every Latest and Fetch failure whose URLs carry secrets, through Refresh,
// leaves no URL part anywhere in the error's tree, while the refusal, the
// status and the context error stay matchable.
func TestRefreshErrorsCarryNoURL(t *testing.T) {
	fastRetries(t)
	for _, tc := range secretCases(t) {
		for _, withRequest := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, Response.Request set %t", tc.name, withRequest), func(t *testing.T) {
				replies := tc.replies
				if !tc.latest {
					replies = map[string]reply{oldLatest: {status: http.StatusFound, location: tagPageURL}}
					maps.Copy(replies, tc.replies)
				}
				var built []*Fetched
				r := indexer(&network{replies: replies, withRequest: withRequest}, &built)
				r.Source.Base = tc.base
				held := Held{Tag: older}
				next, _, out, err := r.Refresh(t.Context(), held)
				if err == nil {
					t.Fatal("got no error")
				}
				urlFree(t, err)
				wantOut := Failed
				if tc.refusal != nil && !tc.latest {
					wantOut = Rejected
				}
				if out != wantOut {
					t.Errorf("outcome %d, want %d (%v)", out, wantOut, err)
				}
				if out == Failed && next != held {
					t.Errorf("next = %+v, want held kept", next)
				}
				if got := Refusal(err); got != tc.refusal {
					t.Errorf("Refusal(%v) = %v, want %v", err, got, tc.refusal)
				}
				if errors.Is(tc.want, context.Canceled) && !errors.Is(err, context.Canceled) {
					t.Errorf("error %v does not match context.Canceled", err)
				}
				se, has := errors.AsType[*StatusError](err)
				if has != (tc.code != 0) || has && se.Code != tc.code {
					t.Errorf("error %v: StatusError %+v, %t; want HTTP %d", err, se, has, tc.code)
				}
			})
		}
	}
}

// The failures a release download meets in the field, each with a URL in
// the transport's or server's answer, give Refresh errors with no URL part.
func TestRefreshFieldErrorsCarryNoURL(t *testing.T) {
	fastRetries(t)
	body := encodeSample(t)
	signed := "https://release-assets.githubusercontent.com/a?X-Amz-Signature=qSECRET&X-Amz-Credential=uSECRET"
	dial := errors.New("dial tcp release-assets.githubusercontent.com:443: lookup failed for " + signed)
	for _, tc := range []struct {
		edit    map[string]reply
		refusal error
		name    string
		code    int
		limits  Limits
	}{
		{name: "a transport error naming a signed asset URL", edit: map[string]reply{
			docURL: {status: http.StatusFound, location: signed},
			signed: {err: dial},
		}},
		{name: "a transport error on the latest pointer", edit: map[string]reply{oldLatest: {err: dial}}},
		{name: "a 404 on the release record", edit: map[string]reply{recordURL: {status: http.StatusNotFound}}, code: http.StatusNotFound},
		{name: "a 404 on the sidecar", edit: map[string]reply{sideURL: {status: http.StatusNotFound}}, code: http.StatusNotFound},
		{name: "a 404 on the asset", edit: map[string]reply{docURL: {status: http.StatusNotFound}}, code: http.StatusNotFound},
		{name: "a 503 after a redirect to a signed asset URL", edit: map[string]reply{
			docURL: {status: http.StatusFound, location: signed},
			signed: {status: http.StatusServiceUnavailable},
		}, code: http.StatusServiceUnavailable},
		{name: "a download over the cap", limits: Limits{MaxDocumentBytes: 64}, refusal: ErrTooLarge},
		{name: "a checksum mismatch", edit: map[string]reply{sideURL: {status: http.StatusOK, body: sidecar(body + " ")}}, refusal: ErrChecksum},
		{name: "a provenance refusal", edit: map[string]reply{recordURL: {status: http.StatusOK, body: recordOf(tag, "cplieger", body)}}, refusal: ErrProvenance},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := published(body)
			maps.Copy(n.replies, tc.edit)
			var built []*Fetched
			r := indexer(n, &built)
			r.Limits = tc.limits
			_, _, out, err := r.Refresh(t.Context(), Held{Tag: older})
			if err == nil {
				t.Fatal("got no error")
			}
			urlFree(t, err)
			if want := map[bool]Outcome{true: Rejected, false: Failed}[tc.refusal != nil]; out != want {
				t.Errorf("outcome %d, want %d (%v)", out, want, err)
			}
			if tc.refusal != nil && !errors.Is(err, tc.refusal) {
				t.Errorf("error %v does not match %v", err, tc.refusal)
			}
			se, has := errors.AsType[*StatusError](err)
			if has != (tc.code != 0) || has && se.Code != tc.code {
				t.Errorf("error %v: StatusError %+v, %t; want HTTP %d", err, se, has, tc.code)
			}
		})
	}
}

// signalling is a network that closes first when at is first asked.
type signalling struct {
	n     *network
	first chan struct{}
	at    string
	once  sync.Once
}

func (s *signalling) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() == s.at {
		s.once.Do(func() { close(s.first) })
	}
	return s.n.RoundTrip(r)
}

// A context that ends while Refresh waits an hour before retrying a 503,
// on the latest pointer or on the asset, or that ended before the call,
// makes Refresh return at once: Failed, held kept, the context's error.
func TestRefreshReturnsWhenTheContextEnds(t *testing.T) {
	was := retryBaseDelay
	retryBaseDelay = time.Hour
	t.Cleanup(func() { retryBaseDelay = was })
	for _, site := range []struct{ label, at string }{{"latest pointer", oldLatest}, {"asset", docURL}} {
		at := site.at
		for _, end := range []string{"canceled during the wait", "past its deadline during the wait", "canceled before the call"} {
			t.Run(site.label+", "+end, func(t *testing.T) {
				n := published(encodeSample(t))
				n.replies[at] = reply{status: http.StatusServiceUnavailable}
				s := &signalling{n: n, at: at, first: make(chan struct{})}
				var built []*Fetched
				r := indexer(n, &built)
				r.Client = &http.Client{Transport: s}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				want := context.Canceled
				switch end {
				case "canceled during the wait":
					go func() { <-s.first; cancel() }()
				case "past its deadline during the wait":
					ctx, cancel = context.WithTimeout(ctx, 200*time.Millisecond)
					defer cancel()
					want = context.DeadlineExceeded
				default:
					cancel()
				}
				held := Held{Tag: older, Refused: &Refused{Tag: newer, Reason: "checksum"}}
				start := time.Now()
				next, v, out, err := r.Refresh(ctx, held)
				if took := time.Since(start); took > 2*time.Second {
					t.Errorf("Refresh took %v, want under 2s", took)
				}
				if out != Failed || next != held || v != nil {
					t.Errorf("Refresh = %+v, %v, %d; want Failed and held kept", next, v, out)
				}
				if !errors.Is(err, want) {
					t.Errorf("error %v does not match %v", err, want)
				}
				urlFree(t, err)
			})
		}
	}
}

// lockedNetwork serialises a network's bookkeeping for concurrent callers.
type lockedNetwork struct {
	n  *network
	mu sync.Mutex
}

func (l *lockedNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n.RoundTrip(r)
}

// One Refresher serves several goroutines at once; run under -race.
func TestRefreshConcurrently(t *testing.T) {
	fastRetries(t)
	n := published(encodeSample(t))
	r := &Refresher[*Index]{
		Source: Source{Repo: "cplieger/animap"},
		Client: &http.Client{Transport: &lockedNetwork{n: n}},
		Build:  func(f *Fetched) (*Index, error) { return NewIndex(f.Document), nil },
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			held := Held{}
			if i%2 == 1 {
				held.Tag = tag
			}
			next, _, out, err := r.Refresh(t.Context(), held)
			if err != nil || next.Tag != tag || out != Loaded && out != Unchanged {
				t.Errorf("Refresh = %+v, %d, %v; want %s held", next, out, err, tag)
			}
		})
	}
	wg.Wait()
}
