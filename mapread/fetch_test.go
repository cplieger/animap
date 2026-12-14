package mapread

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// release is a fake GitHub: releases/latest answers with latest, each
// asset path with its body, and the REST API under /api/v3 with the
// publish workflow's record of any tag no asset path overrides, listing the
// animap.json it serves. A path in cut declares that many bytes more than it
// sends. It records every path asked.
type release struct {
	assets map[string]string
	cut    map[string]int
	latest func(w http.ResponseWriter)
	mu     sync.Mutex
	asked  []string
}

func (f *release) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.asked = append(f.asked, r.URL.Path)
	f.mu.Unlock()
	if r.URL.Path == "/cplieger/animap/releases/latest" {
		f.latest(w)
		return
	}
	body, ok := f.assets[r.URL.Path]
	if repo, tg, found := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/v3/repos/"), "/releases/tags/"); !ok && found && strings.HasPrefix(r.URL.Path, "/api/v3/repos/") {
		body, ok = recordOf(tg, "github-actions[bot]", f.assets["/"+repo+"/releases/download/"+tg+"/animap.json"]), true
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	if n, ok := f.cut[r.URL.Path]; ok {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)+n))
	}
	_, _ = w.Write([]byte(body))
}

const (
	tag        = "v2026.10.16"
	assetPath  = "/cplieger/animap/releases/download/" + tag + "/animap.json"
	recordPath = "/repos/cplieger/animap/releases/tags/" + tag
	recordURL  = "https://api.github.com" + recordPath
)

// recordOf is GitHub's REST API record of the release at tag, created by
// login, whose animap.json is body with its sidecar, both uploaded by the
// publish workflow
// (https://docs.github.com/en/rest/releases/releases#get-a-release-by-tag-name).
func recordOf(tag, login, body string) string {
	return recordWith(tag, login, assetOf("animap.json", "github-actions[bot]", body), assetOf("animap.json.sha256", "github-actions[bot]", sidecar(body)))
}

// recordWith is the record of the release at tag, created by login, listing
// assets.
func recordWith(tag, login string, assets ...string) string {
	return fmt.Sprintf(`{"url":"https://api.github.com/repos/cplieger/animap/releases/1","tag_name":%q,"author":{"login":%q,"type":"Bot"},"assets":[%s]}`, tag, login, strings.Join(assets, ","))
}

// assetOf is a record's entry for the asset name holding body, uploaded by
// uploader.
func assetOf(name, uploader, body string) string {
	return fmt.Sprintf(`{"name":%q,"state":"uploaded","uploader":{"login":%q,"type":"Bot"},"digest":"sha256:%x"}`, name, uploader, sha256.Sum256([]byte(body)))
}

func sidecar(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:]) + "  animap.json\n"
}

func serve(t *testing.T, f *release) (Source, *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	return Source{Repo: "cplieger/animap", Base: srv.URL}, srv.Client()
}

func latestAt(base, tag string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Location", base+"/cplieger/animap/releases/tag/"+tag)
		w.WriteHeader(http.StatusFound)
	}
}

func TestLatestAndFetch(t *testing.T) {
	body := encodeSample(t)
	f := &release{assets: map[string]string{assetPath: body, assetPath + ".sha256": sidecar(body)}}
	src, c := serve(t, f)
	f.latest = latestAt(src.Base, tag)
	rel, err := src.Latest(t.Context(), c)
	if err != nil || rel.Tag != tag || rel.Source != src {
		t.Fatalf("Latest = %+v, %v; want %s", rel, err, tag)
	}
	got, err := rel.Fetch(t.Context(), c, DefaultLimits())
	if err != nil {
		t.Fatalf("Fetch = %v", err)
	}
	if got.SHA256 != sha256.Sum256([]byte(body)) || len(got.Document.Entries) != len(sample().Entries) {
		t.Errorf("Fetch = %x with %d entries, want the sample and its digest", got.SHA256, len(got.Document.Entries))
	}
	if got.Bytes != int64(len(body)) {
		t.Errorf("Fetch Bytes = %d, want the served body's %d", got.Bytes, len(body))
	}
	want := []string{"/cplieger/animap/releases/latest", "/api/v3" + recordPath, assetPath + ".sha256", assetPath}
	if strings.Join(f.asked, " ") != strings.Join(want, " ") {
		t.Errorf("asked %v, want %v: the record, then both assets at the tag", f.asked, want)
	}
}

// Latest refuses the release only for its 302: one to anything but a dated
// release's tag of this repository, a 302 with no Location, or a move it
// cannot follow, each ErrRelease carrying the answer's *StatusError. Any
// other status is that plain *StatusError and refuses nothing.
func TestLatestStatuses(t *testing.T) {
	status := func(code int) func(string) func(w http.ResponseWriter) {
		return func(string) func(w http.ResponseWriter) {
			return func(w http.ResponseWriter) { w.WriteHeader(code) }
		}
	}
	for _, tc := range []struct {
		want   error
		latest func(base string) func(w http.ResponseWriter)
		name   string
		code   int
	}{
		{name: "a 200", latest: func(string) func(w http.ResponseWriter) {
			return func(w http.ResponseWriter) { _, _ = w.Write([]byte("page")) }
		}, code: http.StatusOK},
		{name: "a 307 to the tag", latest: func(base string) func(w http.ResponseWriter) {
			return func(w http.ResponseWriter) {
				w.Header().Set("Location", base+"/cplieger/animap/releases/tag/"+tag)
				w.WriteHeader(http.StatusTemporaryRedirect)
			}
		}, code: http.StatusTemporaryRedirect},
		{name: "a 403", latest: status(http.StatusForbidden), code: http.StatusForbidden},
		{name: "a 404", latest: status(http.StatusNotFound), code: http.StatusNotFound},
		{name: "a 501", latest: status(http.StatusNotImplemented), code: http.StatusNotImplemented},
		{name: "a 301 to the tag", want: ErrRelease, latest: func(base string) func(w http.ResponseWriter) {
			return func(w http.ResponseWriter) {
				w.Header().Set("Location", base+"/cplieger/animap/releases/tag/"+tag)
				w.WriteHeader(http.StatusMovedPermanently)
			}
		}, code: http.StatusMovedPermanently},
		{name: "a code tag", want: ErrRelease, latest: func(base string) func(w http.ResponseWriter) { return latestAt(base, "mapread/v0.1.0") }, code: http.StatusFound},
		{name: "a tag with a path", want: ErrRelease, latest: func(base string) func(w http.ResponseWriter) { return latestAt(base, tag+"/x") }, code: http.StatusFound},
		{name: "another repository", want: ErrRelease, latest: func(base string) func(w http.ResponseWriter) {
			return func(w http.ResponseWriter) {
				w.Header().Set("Location", base+"/other/animap/releases/tag/"+tag)
				w.WriteHeader(http.StatusFound)
			}
		}, code: http.StatusFound},
		{name: "another host", want: ErrRelease, latest: func(string) func(w http.ResponseWriter) { return latestAt("https://example.org", tag) }, code: http.StatusFound},
		{name: "no Location", want: ErrRelease, latest: status(http.StatusFound), code: http.StatusFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &release{}
			src, c := serve(t, f)
			f.latest = tc.latest(src.Base)
			rel, err := src.Latest(t.Context(), c)
			if err == nil || rel != (Release{}) {
				t.Errorf("Latest = %+v, %v; want an error", rel, err)
			}
			if got := Refusal(err); got != tc.want {
				t.Errorf("Refusal(%v) = %v, want %v", err, got, tc.want)
			}
			if se, ok := errors.AsType[*StatusError](err); !ok || se.Code != tc.code || se.URL != src.Base+"/cplieger/animap/releases/latest" {
				t.Errorf("Latest error %v: StatusError %+v, %t; want code %d on releases/latest", err, se, ok, tc.code)
			}
		})
	}
}

// Each refusal of a 200 is for its body: the sidecar or the document.
func TestFetchRefuses(t *testing.T) {
	body := encodeSample(t)
	other := strings.Replace(body, `"notice":"n"`, `"notice":"m"`, 1)
	earlierBody, err := os.ReadFile("testdata/earlier-shape.json")
	if err != nil {
		t.Fatal(err)
	}
	earlier := string(earlierBody)
	for _, tc := range []struct {
		edit func(f *release)
		want error
		name string
	}{
		{name: "a body that is not the sidecar's", want: ErrChecksum, edit: func(f *release) { f.assets[assetPath] = other }},
		{name: "a malformed sidecar", want: ErrChecksum, edit: func(f *release) { f.assets[assetPath+".sha256"] = "abc  animap.json\n" }},
		{name: "a sidecar for another file", want: ErrChecksum, edit: func(f *release) {
			f.assets[assetPath+".sha256"] = strings.Replace(sidecar(body), "animap.json", "other.json", 1)
		}},
		{name: "a binary-mode sidecar", want: ErrChecksum, edit: func(f *release) {
			f.assets[assetPath+".sha256"] = strings.Replace(sidecar(body), "  ", " *", 1)
		}},
		{name: "a sidecar over its cap", want: ErrChecksum, edit: func(f *release) { f.assets[assetPath+".sha256"] = strings.Repeat("0", 2000) }},
		{name: "a document of another version", want: ErrVersion, edit: func(f *release) {
			v1 := strings.Replace(body, `"version":2`, `"version":1`, 1)
			f.assets[assetPath], f.assets[assetPath+".sha256"] = v1, sidecar(v1)
		}},
		{name: "a document of the earlier version 2 shape", want: ErrVersion, edit: func(f *release) {
			f.assets[assetPath], f.assets[assetPath+".sha256"] = earlier, sidecar(earlier)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &release{assets: map[string]string{assetPath: body, assetPath + ".sha256": sidecar(body)}}
			src, c := serve(t, f)
			tc.edit(f)
			got, err := (Release{Source: src, Tag: tag}).Fetch(t.Context(), c, DefaultLimits())
			if !errors.Is(err, tc.want) || got.Document != nil {
				t.Errorf("Fetch = %+v, %v; want %v", got, err, tc.want)
			}
			if se, ok := errors.AsType[*StatusError](err); ok {
				t.Errorf("Fetch error %v carries %+v, want no StatusError for a 200", err, se)
			}
		})
	}
	f := &release{assets: map[string]string{assetPath: body, assetPath + ".sha256": sidecar(body)}}
	src, c := serve(t, f)
	if _, err := (Release{Source: src, Tag: "latest"}).Fetch(t.Context(), c, DefaultLimits()); !errors.Is(err, ErrRelease) || len(f.asked) != 0 {
		t.Errorf("Fetch(tag latest) = %v after asking %v, want ErrRelease and no request", err, f.asked)
	}
}

// reply is one answer of the network fake; a reply with err fails the
// round trip with it and sends no response.
type reply struct {
	err      error
	header   http.Header
	location string
	body     string
	status   int
}

// network answers each URL with its reply, a release record on
// api.github.com with the publish workflow's record listing the animap.json
// its replies serve, and any other with a 404, recording every URL asked. A
// real transport sets Response.Request; withRequest says whether this one
// does.
type network struct {
	replies     map[string]reply
	asked       []string
	withRequest bool
}

func (n *network) RoundTrip(r *http.Request) (*http.Response, error) {
	n.asked = append(n.asked, r.URL.String())
	rp, ok := n.replies[r.URL.String()]
	if !ok {
		rp = reply{status: http.StatusNotFound}
		repo, tg, found := strings.Cut(strings.TrimPrefix(r.URL.Path, "/repos/"), "/releases/tags/")
		if found && r.URL.Host == "api.github.com" && strings.HasPrefix(r.URL.Path, "/repos/") {
			rp = reply{status: http.StatusOK, body: recordOf(tg, "github-actions[bot]", n.served("https://github.com/"+repo+"/releases/download/"+tg+"/animap.json"))}
		}
	}
	if rp.err != nil {
		return nil, rp.err
	}
	header := rp.header.Clone()
	if header == nil {
		header = http.Header{}
	}
	resp := &http.Response{StatusCode: rp.status, Header: header, Body: io.NopCloser(strings.NewReader(rp.body))}
	if rp.location != "" {
		resp.Header.Set("Location", rp.location)
	}
	if n.withRequest {
		resp.Request = r
	}
	return resp, nil
}

// served is the body the replies give for u after their redirects, "" when
// none gives one within ten hops.
func (n *network) served(u string) string {
	for range 10 {
		rp := n.replies[u]
		if rp.location == "" {
			return rp.body
		}
		u = rp.location
	}
	return ""
}

// Every answer to either request: a 200, each status class, a redirect
// to each kind of target, and a redirect with no Location. Any answer but
// 200, an unfollowed redirect included, is a plain *StatusError that
// refuses nothing; a refused redirect is ErrRedirect wrapping the
// *StatusError of the redirect, and a refused target is never asked.
func TestFetchAnswers(t *testing.T) {
	const (
		doc    = "https://github.com" + assetPath
		side   = doc + ".sha256"
		assets = "https://release-assets.githubusercontent.com/a"
	)
	body := encodeSample(t)
	ok := map[string]reply{side: {status: http.StatusOK, body: sidecar(body)}, doc: {status: http.StatusOK, body: body}}
	to := func(at, target string, status int) map[string]reply {
		r := maps.Clone(ok)
		r[at] = reply{status: status, location: target}
		r[target] = reply{status: http.StatusOK, body: ok[at].body}
		return r
	}
	answer := func(at string, status int) map[string]reply {
		r := maps.Clone(ok)
		r[at] = reply{status: status}
		return r
	}
	hop := func(i int) string { return "https://github.com/hop/" + strconv.Itoa(i) }
	// hops is a chain of n same-host 302s from the document to hop(n), which answers it.
	hops := func(n int) map[string]reply {
		r := maps.Clone(ok)
		prev := doc
		for i := 1; i <= n; i++ {
			r[prev] = reply{status: http.StatusFound, location: hop(i)}
			prev = hop(i)
		}
		r[prev] = reply{status: http.StatusOK, body: body}
		return r
	}
	type row struct {
		name    string
		replies map[string]reply
		want    error
		// at and code are the *StatusError the error carries, none when code is 0.
		at       string
		code     int
		notAsked string
	}
	rows := []row{
		{name: "200 to both", replies: ok},
		{name: "the document from GitHub's asset host", replies: to(doc, assets, http.StatusFound)},
		{name: "the document from the other asset host", replies: to(doc, "https://objects.githubusercontent.com/a", http.StatusFound)},
		{name: "the document elsewhere on the source's host", replies: to(doc, "https://github.com/elsewhere", http.StatusFound)},
		{name: "the sidecar from GitHub's asset host", replies: to(side, assets+".sha256", http.StatusFound)},
		{name: "a 301 to an allowed host", replies: to(doc, assets, http.StatusMovedPermanently)},
		{name: "a 307 to an allowed host", replies: to(doc, assets, http.StatusTemporaryRedirect)},
		{name: "a 308 to an allowed host", replies: to(doc, assets, http.StatusPermanentRedirect)},
		{name: "a redirect to a foreign host", replies: to(doc, "https://example.org/a", http.StatusFound), want: ErrRedirect, at: doc, code: http.StatusFound, notAsked: "https://example.org/a"},
		{name: "a redirect to a host ending like an allowed one", replies: to(doc, "https://release-assets.githubusercontent.com.example.org/a", http.StatusFound), want: ErrRedirect, at: doc, code: http.StatusFound, notAsked: "https://release-assets.githubusercontent.com.example.org/a"},
		{name: "a sidecar redirect to a foreign host", replies: to(side, "https://example.org/a", http.StatusFound), want: ErrRedirect, at: side, code: http.StatusFound, notAsked: "https://example.org/a"},
		{name: "a 307 to a foreign host", replies: to(doc, "https://example.org/a", http.StatusTemporaryRedirect), want: ErrRedirect, at: doc, code: http.StatusTemporaryRedirect, notAsked: "https://example.org/a"},
		{name: "a redirect to http", replies: to(doc, "http://release-assets.githubusercontent.com/a", http.StatusFound), want: ErrRedirect, at: doc, code: http.StatusFound, notAsked: "http://release-assets.githubusercontent.com/a"},
		{name: "a redirect to ftp", replies: to(doc, "ftp://release-assets.githubusercontent.com/a", http.StatusFound), want: ErrRedirect, at: doc, code: http.StatusFound, notAsked: "ftp://release-assets.githubusercontent.com/a"},
		{name: "a redirect to gopher", replies: to(doc, "gopher://github.com/a", http.StatusFound), want: ErrRedirect, at: doc, code: http.StatusFound, notAsked: "gopher://github.com/a"},
		{name: "a redirect with no Location", replies: answer(doc, http.StatusFound), at: doc, code: http.StatusFound},
		// httpclient's default hop cap is part of Fetch's contract: five hops are followed, and the sixth, a fault of an allowed host, is not asked and refuses nothing.
		{name: "a sixth hop on the source's host", replies: hops(6), at: hop(5), code: http.StatusFound, notAsked: hop(6)},
		{name: "five hops on the source's host", replies: hops(5)},
		{name: "a redirect to a 404", replies: func() map[string]reply {
			r := to(doc, assets, http.StatusFound)
			r[assets] = reply{status: http.StatusNotFound}
			return r
		}(), at: assets, code: http.StatusNotFound},
		{name: "a redirect to a 503", replies: func() map[string]reply {
			r := to(doc, assets, http.StatusFound)
			r[assets] = reply{status: http.StatusServiceUnavailable}
			return r
		}(), at: assets, code: http.StatusServiceUnavailable},
	}
	for name, at := range map[string]string{"sidecar": side, "document": doc} {
		for _, code := range []int{
			http.StatusNoContent, http.StatusNotModified, http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusRequestTimeout, http.StatusConflict, http.StatusGone, http.StatusTooEarly,
			http.StatusTooManyRequests, http.StatusUnavailableForLegalReasons, http.StatusInternalServerError,
			http.StatusServiceUnavailable, 599,
		} {
			rows = append(rows, row{name: name + " " + strconv.Itoa(code), replies: answer(at, code), at: at, code: code})
		}
	}
	for _, tc := range rows {
		for _, withRequest := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, Response.Request set %t", tc.name, withRequest), func(t *testing.T) {
				n := &network{replies: tc.replies, withRequest: withRequest}
				got, err := (Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}).Fetch(t.Context(), &http.Client{Transport: n}, DefaultLimits())
				success := tc.want == nil && tc.code == 0
				switch {
				case success && (err != nil || got.Document == nil):
					t.Errorf("Fetch = %+v, %v; want the document", got, err)
				case !success && (err == nil || got.Document != nil):
					t.Errorf("Fetch = %+v, %v; want an error", got, err)
				case Refusal(err) != tc.want:
					t.Errorf("Refusal(%v) = %v, want %v", err, Refusal(err), tc.want)
				}
				se, has := errors.AsType[*StatusError](err)
				if has != (tc.code != 0) || has && (se.Code != tc.code || se.URL != tc.at) {
					t.Errorf("Fetch error %v: StatusError %+v, %t; want HTTP %d from %s", err, se, has, tc.code, tc.at)
				}
				if tc.notAsked != "" && slices.Contains(n.asked, tc.notAsked) {
					t.Errorf("asked %v, want no request to %s", n.asked, tc.notAsked)
				}
			})
		}
	}
}

const (
	oldLatest   = "https://github.com/cplieger/animap/releases/latest"
	movedLatest = "https://github.com/neworg/animap/releases/latest"
	movedTag    = "https://github.com/neworg/animap/releases/tag/" + tag
)

// GitHub answers a transferred or renamed repository's old URLs with a 301
// to the same path under its new owner/name on the same host. Latest follows
// one to the new releases/latest and returns the release found there.
func TestLatestFollowsAMovedRepository(t *testing.T) {
	for _, tc := range []struct {
		name, location, repo string
		status               int
	}{
		{name: "a 301", status: http.StatusMovedPermanently, location: movedLatest, repo: "neworg/animap"},
		{name: "a 308", status: http.StatusPermanentRedirect, location: movedLatest, repo: "neworg/animap"},
		{name: "a relative 301", status: http.StatusMovedPermanently, location: "/neworg/animap/releases/latest", repo: "neworg/animap"},
		{name: "a rename", status: http.StatusMovedPermanently, location: "https://github.com/cplieger/animap-data/releases/latest", repo: "cplieger/animap-data"},
	} {
		for _, withRequest := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, Response.Request set %t", tc.name, withRequest), func(t *testing.T) {
				newLatest := "https://github.com/" + tc.repo + "/releases/latest"
				n := &network{withRequest: withRequest, replies: map[string]reply{
					oldLatest: {status: tc.status, location: tc.location},
					newLatest: {status: http.StatusFound, location: "https://github.com/" + tc.repo + "/releases/tag/" + tag},
				}}
				rel, err := (Source{Repo: "cplieger/animap"}).Latest(t.Context(), &http.Client{Transport: n})
				if err != nil || rel != (Release{Source: Source{Repo: tc.repo}, Tag: tag}) {
					t.Errorf("Latest = %+v, %v; want %s of %s", rel, err, tag, tc.repo)
				}
				if want := []string{oldLatest, newLatest}; !slices.Equal(n.asked, want) {
					t.Errorf("asked %v, want %v", n.asked, want)
				}
			})
		}
	}
}

// Latest follows one move and no other redirect: every other answer is
// judged as it is without a move, a second move or one whose Location does
// not parse is ErrRelease, each error carries the *StatusError of the
// answer, and a refused target is never asked.
func TestLatestRefusesAMove(t *testing.T) {
	moveTo := func(status int, location string) map[string]reply {
		return map[string]reply{oldLatest: {status: status, location: location}}
	}
	thenAnswer := func(status int, location string) map[string]reply {
		return map[string]reply{
			oldLatest:   {status: http.StatusMovedPermanently, location: movedLatest},
			movedLatest: {status: status, location: location},
		}
	}
	const thirdLatest = "https://github.com/third/animap/releases/latest"
	for _, tc := range []struct {
		replies map[string]reply
		want    error
		name    string
		// at and code are the *StatusError the error carries, none when code is 0.
		at       string
		notAsked string
		code     int
	}{
		{name: "a second 301", replies: thenAnswer(http.StatusMovedPermanently, thirdLatest), want: ErrRelease, at: movedLatest, code: http.StatusMovedPermanently, notAsked: thirdLatest},
		{name: "a 308 after the move", replies: thenAnswer(http.StatusPermanentRedirect, thirdLatest), want: ErrRelease, at: movedLatest, code: http.StatusPermanentRedirect, notAsked: thirdLatest},
		{name: "a tag of the old repository after the move", replies: thenAnswer(http.StatusFound, "https://github.com/cplieger/animap/releases/tag/"+tag), want: ErrRelease, at: movedLatest, code: http.StatusFound},
		{name: "a code tag after the move", replies: thenAnswer(http.StatusFound, "https://github.com/neworg/animap/releases/tag/mapread/v0.1.0"), want: ErrRelease, at: movedLatest, code: http.StatusFound},
		{name: "a 404 after the move", replies: thenAnswer(http.StatusNotFound, ""), at: movedLatest, code: http.StatusNotFound},
		{name: "a 503 after the move", replies: thenAnswer(http.StatusServiceUnavailable, ""), at: movedLatest, code: http.StatusServiceUnavailable},
		{name: "a 301 to another host", replies: moveTo(http.StatusMovedPermanently, "https://example.org/neworg/animap/releases/latest"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: "https://example.org/neworg/animap/releases/latest"},
		{name: "a 301 to http", replies: moveTo(http.StatusMovedPermanently, "http://github.com/neworg/animap/releases/latest"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: "http://github.com/neworg/animap/releases/latest"},
		{name: "a 301 to userinfo", replies: moveTo(http.StatusMovedPermanently, "https://u@github.com/neworg/animap/releases/latest"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: "https://u@github.com/neworg/animap/releases/latest"},
		{name: "a 301 to the repository page", replies: moveTo(http.StatusMovedPermanently, "https://github.com/neworg/animap"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: "https://github.com/neworg/animap"},
		{name: "a 301 straight to a tag", replies: moveTo(http.StatusMovedPermanently, movedTag), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: movedTag},
		{name: "a 301 with a query", replies: moveTo(http.StatusMovedPermanently, movedLatest+"?x=1"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: movedLatest + "?x=1"},
		{name: "a 301 to three segments", replies: moveTo(http.StatusMovedPermanently, "https://github.com/a/b/c/releases/latest"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: "https://github.com/a/b/c/releases/latest"},
		{name: "a 301 to an escaped owner", replies: moveTo(http.StatusMovedPermanently, "https://github.com/new%20org/animap/releases/latest"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: "https://github.com/new%20org/animap/releases/latest"},
		{name: "a 301 with a malformed Location", replies: moveTo(http.StatusMovedPermanently, "https://github.com/%zz"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently},
		{name: "a malformed Location after the move", replies: thenAnswer(http.StatusFound, "https://github.com/%zz"), want: ErrRelease, at: movedLatest, code: http.StatusFound},
		{name: "a 301 with no Location", replies: moveTo(http.StatusMovedPermanently, ""), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently},
		{name: "a 301 to a 40-character owner", replies: moveTo(http.StatusMovedPermanently, "https://github.com/"+strings.Repeat("o", 40)+"/animap/releases/latest"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: "https://github.com/" + strings.Repeat("o", 40) + "/animap/releases/latest"},
		{name: "a 301 to a 101-character name", replies: moveTo(http.StatusMovedPermanently, "https://github.com/neworg/"+strings.Repeat("n", 101)+"/releases/latest"), want: ErrRelease, at: oldLatest, code: http.StatusMovedPermanently, notAsked: "https://github.com/neworg/" + strings.Repeat("n", 101) + "/releases/latest"},
		{name: "a 307", replies: moveTo(http.StatusTemporaryRedirect, movedLatest), at: oldLatest, code: http.StatusTemporaryRedirect, notAsked: movedLatest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := &network{replies: tc.replies, withRequest: true}
			rel, err := (Source{Repo: "cplieger/animap"}).Latest(t.Context(), &http.Client{Transport: n})
			switch {
			case err == nil || rel != (Release{}):
				t.Errorf("Latest = %+v, %v; want an error", rel, err)
			case tc.want != nil && !errors.Is(err, tc.want):
				t.Errorf("Latest = %v, want %v", err, tc.want)
			case tc.want == nil && Refusal(err) != nil:
				t.Errorf("Latest = %v, want an error that refuses nothing", err)
			}
			if se, ok := errors.AsType[*StatusError](err); ok != (tc.code != 0) || ok && (se.Code != tc.code || se.URL != tc.at) {
				t.Errorf("Latest error %v: StatusError %+v, %t; want HTTP %d from %s", err, se, ok, tc.code, tc.at)
			}
			if tc.notAsked != "" && slices.Contains(n.asked, tc.notAsked) {
				t.Errorf("asked %v, want no request to %s", n.asked, tc.notAsked)
			}
		})
	}
}

// The release Latest returns across a move downloads from the new name,
// and a release still naming the old one follows GitHub's 301s there: the
// API's to the repository's id, the assets' to the new name.
func TestFetchFromAMovedRepository(t *testing.T) {
	const (
		oldDoc    = "https://github.com" + assetPath
		newDoc    = "https://github.com/neworg/animap/releases/download/" + tag + "/animap.json"
		newRecord = "https://api.github.com/repos/neworg/animap/releases/tags/" + tag
		idRecord  = "https://api.github.com/repositories/1/releases/tags/" + tag
	)
	body := encodeSample(t)
	replies := map[string]reply{
		recordURL:          {status: http.StatusMovedPermanently, location: idRecord},
		idRecord:           {status: http.StatusOK, body: recordOf(tag, "github-actions[bot]", body)},
		oldLatest:          {status: http.StatusMovedPermanently, location: movedLatest},
		movedLatest:        {status: http.StatusFound, location: movedTag},
		oldDoc + ".sha256": {status: http.StatusMovedPermanently, location: newDoc + ".sha256"},
		oldDoc:             {status: http.StatusMovedPermanently, location: newDoc},
		newDoc + ".sha256": {status: http.StatusOK, body: sidecar(body)},
		newDoc:             {status: http.StatusOK, body: body},
	}
	t.Run("the release Latest returns", func(t *testing.T) {
		n := &network{replies: replies, withRequest: true}
		c := &http.Client{Transport: n}
		rel, err := (Source{Repo: "cplieger/animap"}).Latest(t.Context(), c)
		if err != nil {
			t.Fatalf("Latest = %v", err)
		}
		if got, err := rel.Fetch(t.Context(), c, DefaultLimits()); err != nil || got.Document == nil {
			t.Errorf("Fetch = %+v, %v; want the document", got, err)
		}
		if want := []string{oldLatest, movedLatest, newRecord, newDoc + ".sha256", newDoc}; !slices.Equal(n.asked, want) {
			t.Errorf("asked %v, want %v", n.asked, want)
		}
	})
	t.Run("a release naming the old repository", func(t *testing.T) {
		n := &network{replies: replies, withRequest: true}
		rel := Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}
		if got, err := rel.Fetch(t.Context(), &http.Client{Transport: n}, DefaultLimits()); err != nil || got.Document == nil {
			t.Errorf("Fetch = %+v, %v; want the document", got, err)
		}
		if want := []string{recordURL, idRecord, oldDoc + ".sha256", newDoc + ".sha256", oldDoc, newDoc}; !slices.Equal(n.asked, want) {
			t.Errorf("asked %v, want %v", n.asked, want)
		}
	})
}

func TestFetchNeedsAClientAndAnOrigin(t *testing.T) {
	if _, err := (Source{Repo: "cplieger/animap"}).Latest(t.Context(), nil); err == nil {
		t.Error("Latest(nil client) = nil error")
	}
	if _, err := (Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}).Fetch(t.Context(), nil, DefaultLimits()); err == nil {
		t.Error("Fetch(nil client) = nil error")
	}
}

// A Source that is not an https origin and an owner/name is refused before
// any request.
func TestSourceRefusedBeforeARequest(t *testing.T) {
	body := encodeSample(t)
	f := &release{assets: map[string]string{assetPath: body, assetPath + ".sha256": sidecar(body)}}
	good, c := serve(t, f)
	f.latest = latestAt(good.Base, tag)
	host := strings.TrimPrefix(good.Base, "https://")
	for _, tc := range []struct {
		name string
		src  Source
	}{
		{"http", Source{Repo: good.Repo, Base: "http://" + host}},
		{"userinfo", Source{Repo: good.Repo, Base: "https://user:pass@" + host}},
		{"a path", Source{Repo: good.Repo, Base: good.Base + "/prefix"}},
		{"two trailing slashes", Source{Repo: good.Repo, Base: good.Base + "//"}},
		{"a query", Source{Repo: good.Repo, Base: good.Base + "?x=1"}},
		{"an empty query", Source{Repo: good.Repo, Base: good.Base + "?"}},
		{"a fragment", Source{Repo: good.Repo, Base: good.Base + "#x"}},
		{"opaque", Source{Repo: good.Repo, Base: "https:" + host}},
		{"one segment", Source{Repo: "animap", Base: good.Base}},
		{"three segments", Source{Repo: "a/b/c", Base: good.Base}},
		{"an empty owner", Source{Repo: "/animap", Base: good.Base}},
		{"an empty name", Source{Repo: "cplieger/", Base: good.Base}},
		{"a dot-dot owner", Source{Repo: "../animap", Base: good.Base}},
		{"a dot-dot name", Source{Repo: "cplieger/..", Base: good.Base}},
		{"a dot owner", Source{Repo: "./animap", Base: good.Base}},
		{"a dot name", Source{Repo: "cplieger/.", Base: good.Base}},
		{"a 40-character owner", Source{Repo: strings.Repeat("o", 40) + "/animap", Base: good.Base}},
		{"a 101-character name", Source{Repo: "cplieger/" + strings.Repeat("n", 101), Base: good.Base}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.mu.Lock()
			f.asked = nil
			f.mu.Unlock()
			if _, err := tc.src.Latest(t.Context(), c); err == nil {
				t.Errorf("Latest(%+v) = nil error, want the source refused", tc.src)
			}
			if _, err := (Release{Source: tc.src, Tag: tag}).Fetch(t.Context(), c, DefaultLimits()); err == nil {
				t.Errorf("Fetch(%+v) = nil error, want the source refused", tc.src)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.asked) != 0 {
				t.Errorf("asked %v, want no request", f.asked)
			}
		})
	}
	for _, src := range []Source{good, {Repo: good.Repo, Base: good.Base + "/"}, {Repo: "c.p-l_1/a.n", Base: good.Base}, {Repo: strings.Repeat("o", 39) + "/" + strings.Repeat("n", 100), Base: good.Base}} {
		if _, err := src.base(); err != nil {
			t.Errorf("base(%+v) = %v, want it accepted", src, err)
		}
	}
}

// The document cap holds at every size: a body exactly at it is read, one
// byte over is ErrTooLarge, and the largest cap reads a body whole. A body
// cut off right at the cap is a failed read, not an answer.
func TestFetchDocumentCap(t *testing.T) {
	body := encodeSample(t)
	n := int64(len(body))
	for _, tc := range []struct {
		name string
		cap  int64
		want error
	}{
		{name: "exactly at the cap", cap: n},
		{name: "one byte over", cap: n - 1, want: ErrTooLarge},
		{name: "the largest cap", cap: math.MaxInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &release{assets: map[string]string{assetPath: body, assetPath + ".sha256": sidecar(body)}}
			src, c := serve(t, f)
			got, err := (Release{Source: src, Tag: tag}).Fetch(t.Context(), c, Limits{MaxDocumentBytes: tc.cap})
			if !errors.Is(err, tc.want) || (tc.want == nil) != (got.Document != nil) {
				t.Errorf("Fetch(cap %d) of %d bytes = %+v, %v; want %v", tc.cap, n, got, err, tc.want)
			}
		})
	}
	t.Run("cut off at the cap", func(t *testing.T) {
		f := &release{assets: map[string]string{assetPath: body, assetPath + ".sha256": sidecar(body)}, cut: map[string]int{assetPath: 10}}
		src, c := serve(t, f)
		_, err := (Release{Source: src, Tag: tag}).Fetch(t.Context(), c, Limits{MaxDocumentBytes: n})
		if !errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, ErrTooLarge) || errors.Is(err, ErrChecksum) {
			t.Errorf("Fetch of a body cut at the cap = %v, want the failed read (io.ErrUnexpectedEOF)", err)
		}
	})
}

// A transfer that fails, with no response or with a body cut after its
// headers, keeps its cause, carries no *StatusError and refuses nothing.
func TestFetchFailedTransfer(t *testing.T) {
	const doc = "https://github.com" + assetPath
	body := encodeSample(t)
	errDown := errors.New("connection reset")
	for _, at := range []string{recordURL, doc + ".sha256", doc} {
		t.Run("no response for "+at, func(t *testing.T) {
			n := &network{replies: map[string]reply{doc + ".sha256": {status: http.StatusOK, body: sidecar(body)}, doc: {status: http.StatusOK, body: body}}}
			n.replies[at] = reply{err: errDown}
			_, err := (Release{Source: Source{Repo: "cplieger/animap"}, Tag: tag}).Fetch(t.Context(), &http.Client{Transport: n}, DefaultLimits())
			if !errors.Is(err, errDown) || Refusal(err) != nil {
				t.Errorf("Fetch = %v, want the transport's error and no refusal", err)
			}
			if se, ok := errors.AsType[*StatusError](err); ok {
				t.Errorf("Fetch error %v carries %+v, want no StatusError", err, se)
			}
		})
	}
	for _, path := range []string{"/api/v3" + recordPath, assetPath + ".sha256", assetPath} {
		t.Run("a body cut at "+path, func(t *testing.T) {
			f := &release{assets: map[string]string{assetPath: body, assetPath + ".sha256": sidecar(body)}, cut: map[string]int{path: 10}}
			src, c := serve(t, f)
			_, err := (Release{Source: src, Tag: tag}).Fetch(t.Context(), c, DefaultLimits())
			if !errors.Is(err, io.ErrUnexpectedEOF) || Refusal(err) != nil {
				t.Errorf("Fetch = %v, want io.ErrUnexpectedEOF and no refusal", err)
			}
			if se, ok := errors.AsType[*StatusError](err); ok {
				t.Errorf("Fetch error %v carries %+v, want no StatusError", err, se)
			}
		})
	}
}

// An asset published cut short, with a sidecar of the cut bytes, passes
// the checksum and fails to decode as a plain error.
func TestFetchTruncatedAssetWithItsSidecar(t *testing.T) {
	body := encodeSample(t)
	for name, cut := range map[string]string{
		"after version": body[:strings.Index(body, `"version":2`)+len(`"version":2`)],
		"halfway":       body[:len(body)/2],
	} {
		t.Run(name, func(t *testing.T) {
			f := &release{assets: map[string]string{assetPath: cut, assetPath + ".sha256": sidecar(cut)}}
			src, c := serve(t, f)
			got, err := (Release{Source: src, Tag: tag}).Fetch(t.Context(), c, DefaultLimits())
			if err == nil || got.Document != nil || Refusal(err) != nil {
				t.Errorf("Fetch = %+v, %v; want a plain decode error", got, err)
			}
			if se, ok := errors.AsType[*StatusError](err); ok {
				t.Errorf("Fetch error %v carries %+v, want no StatusError", err, se)
			}
		})
	}
}
