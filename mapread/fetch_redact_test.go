package mapread

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
)

// The markers stand in for a credential, a token and a fragment a URL may
// carry; none may reach an error's text or a StatusError's URL.
var secretMarkers = []string{"uSECRET", "pSECRET", "qSECRET", "fSECRET"}

const (
	userinfo    = "uSECRET:pSECRET@"
	queryAndTag = "?qSECRET#fSECRET"
	markedAsset = "https://" + userinfo + "release-assets.githubusercontent.com/a" + queryAndTag
	cleanAsset  = "https://release-assets.githubusercontent.com/a"
)

// secretCase is a Latest or Fetch failure whose answers carry the secret
// markers.
type secretCase struct {
	replies map[string]reply
	// want must match with errors.Is, refusal is Refusal's answer.
	want    error
	refusal error
	base    string
	// at and code are the *StatusError the error carries, none when code is 0.
	at     string
	name   string
	code   int
	latest bool
}

// secretCases are the failures whose URLs carry the secret markers: a Base
// refused for its shape, malformed and refused redirects, statuses after a
// marked redirect, and transport failures.
func secretCases(t *testing.T) []secretCase {
	t.Helper()
	const (
		doc       = "https://github.com" + assetPath
		side      = doc + ".sha256"
		malformed = "https://" + userinfo + "github.com/%zz" + queryAndTag
	)
	body := encodeSample(t)
	ok := map[string]reply{side: {status: http.StatusOK, body: sidecar(body)}, doc: {status: http.StatusOK, body: body}}
	with := func(more map[string]reply) map[string]reply {
		r := maps.Clone(ok)
		maps.Copy(r, more)
		return r
	}
	errDown := errors.New("connection reset")
	return []secretCase{
		{name: "a malformed Base on Latest", base: "https://" + userinfo + "ho st/" + queryAndTag, latest: true},
		{name: "a malformed Base on Fetch", base: "https://" + userinfo + "ho st/" + queryAndTag},
		{name: "a Base that is not an origin on Latest", base: "https://" + userinfo + "github.com/" + queryAndTag, latest: true},
		{name: "a Base that is not an origin on Fetch", base: "https://" + userinfo + "github.com/" + queryAndTag},
		{
			name: "a malformed Location on Latest", latest: true,
			replies: map[string]reply{oldLatest: {status: http.StatusFound, location: malformed}},
			want:    ErrRelease, refusal: ErrRelease, at: oldLatest, code: http.StatusFound,
		},
		{
			name: "a malformed move on Latest", latest: true,
			replies: map[string]reply{oldLatest: {status: http.StatusMovedPermanently, location: malformed}},
			want:    ErrRelease, refusal: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently,
		},
		{
			name: "a marked tag on Latest", latest: true,
			replies: map[string]reply{oldLatest: {status: http.StatusFound, location: "https://" + userinfo + "github.com/cplieger/animap/releases/tag/" + tag + queryAndTag}},
			want:    ErrRelease, refusal: ErrRelease, at: oldLatest, code: http.StatusFound,
		},
		{
			name: "a marked move on Latest", latest: true,
			replies: map[string]reply{oldLatest: {status: http.StatusMovedPermanently, location: "https://" + userinfo + "github.com/neworg/animap/releases/latest" + queryAndTag}},
			want:    ErrRelease, refusal: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently,
		},
		{
			name:    "a malformed Location on the document",
			replies: with(map[string]reply{doc: {status: http.StatusFound, location: malformed}}),
			at:      doc, code: http.StatusFound,
		},
		{
			name:    "a malformed Location on the sidecar",
			replies: with(map[string]reply{side: {status: http.StatusFound, location: malformed}}),
			at:      side, code: http.StatusFound,
		},
		{
			name:    "a redirect refused for its host",
			replies: with(map[string]reply{doc: {status: http.StatusFound, location: "https://" + userinfo + "example.org/a" + queryAndTag}}),
			want:    ErrRedirect, refusal: ErrRedirect, at: doc, code: http.StatusFound,
		},
		{
			name:    "a redirect to an opaque URL",
			replies: with(map[string]reply{doc: {status: http.StatusFound, location: "https:" + userinfo + "example.org/a" + queryAndTag}}),
			want:    ErrRedirect, refusal: ErrRedirect, at: doc, code: http.StatusFound,
		},
		{
			name:    "a status after a marked redirect",
			replies: with(map[string]reply{doc: {status: http.StatusFound, location: markedAsset}}),
			at:      cleanAsset, code: http.StatusNotFound,
		},
		{
			name: "a redirect refused after a marked redirect",
			replies: with(map[string]reply{
				doc:         {status: http.StatusFound, location: markedAsset},
				markedAsset: {status: http.StatusFound, location: "https://example.org/b"},
			}),
			want: ErrRedirect, refusal: ErrRedirect, at: cleanAsset, code: http.StatusFound,
		},
		{
			name:    "a redirect refused on the release record",
			replies: with(map[string]reply{recordURL: {status: http.StatusMovedPermanently, location: "https://" + userinfo + "example.org/r" + queryAndTag}}),
			want:    ErrRedirect, refusal: ErrRedirect, at: recordURL, code: http.StatusMovedPermanently,
		},
		{
			name:    "a status after a marked move of the release record",
			replies: with(map[string]reply{recordURL: {status: http.StatusMovedPermanently, location: "https://" + userinfo + "api.github.com/repositories/1" + queryAndTag}}),
			at:      "https://api.github.com/repositories/1", code: http.StatusNotFound,
		},
		{
			name: "a transport failure after a marked redirect",
			replies: with(map[string]reply{
				doc:         {status: http.StatusFound, location: markedAsset},
				markedAsset: {err: errDown},
			}),
			want: errDown,
		},
		{
			name: "a cancellation after a marked redirect",
			replies: with(map[string]reply{
				doc:         {status: http.StatusFound, location: markedAsset},
				markedAsset: {err: context.Canceled},
			}),
			want: context.Canceled,
		},
	}
}

// Every error naming a URL drops its userinfo, query and fragment, a Base
// refused for its shape is not quoted, and the status, the sentinel and the
// transport's cause stay matchable.
func TestErrorsCarryNoSecrets(t *testing.T) {
	for _, tc := range secretCases(t) {
		for _, withRequest := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, Response.Request set %t", tc.name, withRequest), func(t *testing.T) {
				src := Source{Repo: "cplieger/animap", Base: tc.base}
				n := &network{replies: tc.replies, withRequest: withRequest}
				c := &http.Client{Transport: n}
				var err error
				if tc.latest {
					_, err = src.Latest(t.Context(), c)
				} else {
					_, err = (Release{Source: src, Tag: tag}).Fetch(t.Context(), c, DefaultLimits())
				}
				if err == nil {
					t.Fatal("got no error")
				}
				for _, m := range secretMarkers {
					if strings.Contains(err.Error(), m) {
						t.Errorf("error %q carries %s", err, m)
					}
				}
				if tc.want != nil && !errors.Is(err, tc.want) {
					t.Errorf("error %v does not match %v", err, tc.want)
				}
				if got := Refusal(err); got != tc.refusal {
					t.Errorf("Refusal(%v) = %v, want %v", err, got, tc.refusal)
				}
				se, has := errors.AsType[*StatusError](err)
				if has != (tc.code != 0) || has && (se.Code != tc.code || se.URL != tc.at) {
					t.Errorf("error %v: StatusError %+v, %t; want HTTP %d from %s", err, se, has, tc.code, tc.at)
				}
				if tc.base != "" && len(n.asked) != 0 {
					t.Errorf("asked %v, want no request", n.asked)
				}
			})
		}
	}
}
