package mapread

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/httpclient/v2"
)

// Source is a repository whose releases carry animap.json.
type Source struct {
	// Repo is owner/name, such as "cplieger/animap".
	Repo string
	// Base is an https origin, with no userinfo or path; "" is
	// https://github.com.
	Base string
}

// Release is one tagged release of a Source.
type Release struct {
	Source Source
	Tag    string
}

// Fetched is a verified, decoded release asset and the SHA-256 its sidecar
// names, as ParseSidecar reads it.
type Fetched struct {
	Document *Document
	// Bytes is the document body's length as read.
	Bytes  int64
	SHA256 [32]byte
}

// StatusError is an answer Latest or Fetch did not take for its status: any
// but 200, or a redirect they did not follow. Alone it refuses nothing (see
// Refusal); ErrRelease or ErrRedirect wraps one when the answer judges the
// release. A 200 refused for its body carries none, and nor does a failed
// transfer. URL is the answering URL with no userinfo, query or fragment,
// or empty in a copy that carries none.
type StatusError struct {
	URL         string
	Code        int
	hint        time.Duration
	rateLimited bool
}

var (
	_ httpclient.Transient      = (*StatusError)(nil)
	_ httpclient.RetryAfterHint = (*StatusError)(nil)
)

// newStatusError is resp's status as at's answer. Its rate-limit marks are
// read here, once, because X-RateLimit-Reset counts from the answer.
func newStatusError(at string, resp *http.Response) *StatusError {
	se := &StatusError{URL: redact(at), Code: resp.StatusCode}
	retry := httpclient.ParseRetryAfter(resp.Header.Get("Retry-After"))
	se.rateLimited = se.Code == http.StatusTooManyRequests || se.Code == http.StatusForbidden &&
		(retry > 0 || strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0")
	if se.rateLimited {
		se.hint = retry
		if se.hint == 0 {
			se.hint = untilReset(resp.Header.Get("X-RateLimit-Reset"))
		}
	}
	return se
}

// untilReset is the wait until v, a Unix second, within [0, RetryAfterCap];
// zero when v is not one.
func untilReset(v string) time.Duration {
	sec, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return 0
	}
	return min(max(time.Until(time.Unix(sec, 0)), 0), httpclient.RetryAfterCap)
}

// redact is raw with only its scheme, host and path: a caller's Base or a
// peer's Location may carry userinfo, and GitHub's asset redirects carry a
// signed query.
func redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[unparseable url]"
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath}).String()
}

// Error is "<URL> answered HTTP <code>", or "HTTP <code>" when URL is empty.
func (e *StatusError) Error() string {
	if e.URL == "" {
		return "HTTP " + strconv.Itoa(e.Code)
	}
	return e.URL + " answered HTTP " + strconv.Itoa(e.Code)
}

// IsTransient reports whether the same request may succeed soon: a 408, or
// a 5xx other than 501, 505, 506, 508, 510 and 511, which repeat their
// answer. A 429 is not: it is RateLimited.
func (e *StatusError) IsTransient() bool {
	return e.Code != http.StatusTooManyRequests && httpclient.IsRetryableStatus(e.Code)
}

// RateLimited reports a rate limit: a 429, or a 403 carrying Retry-After or
// X-RateLimit-Remaining 0, as GitHub marks one. It is neither transient nor
// a refusal.
func (e *StatusError) RateLimited() bool {
	return e.rateLimited || e.Code == http.StatusTooManyRequests
}

// RetryAfterHint is how long a rate limit asks to wait: Retry-After, else
// until X-RateLimit-Reset, at most 60 seconds (httpclient.RetryAfterCap).
// It is zero for an answer that is not RateLimited or names no usable time.
func (e *StatusError) RetryAfterHint() time.Duration { return e.hint }

var (
	segmentRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	tagRE     = regexp.MustCompile(`^v\d{4}\.\d{2}\.\d{2}(\.\d{4})?$`)
	// digestRE is the form GitHub's record gives an asset's digest.
	digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// assetHosts serve release assets after github.com redirects a download.
var assetHosts = []string{"release-assets.githubusercontent.com", "objects.githubusercontent.com"}

const (
	maxSidecarBytes = 1 << 10
	maxRecordBytes  = 1 << 20
)

// publisher is the author and asset uploader GitHub's API reports for a
// release a workflow's GITHUB_TOKEN creates and uploads to. A login decides
// alone: an account login holds only letters, digits and hyphens, and the
// github-actions app is GitHub's.
const publisher = "github-actions[bot]"

// apiHeader asks for the REST API's JSON at the version the release record
// was read from (https://docs.github.com/en/rest/about-the-rest-api/api-versions).
var apiHeader = http.Header{"Accept": {"application/vnd.github+json"}, "X-Github-Api-Version": {"2022-11-28"}}

func (s Source) base() (*url.URL, error) {
	b := s.Base
	if b == "" {
		b = "https://github.com"
	}
	// The text quotes nothing of Base, which may carry a credential, and
	// wraps no url.Parse error, whose text holds the input.
	u, err := url.Parse(strings.TrimSuffix(b, "/"))
	switch {
	case err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
		return nil, errors.New("mapread: Source.Base is not an https origin")
	case !validRepo(s.Repo):
		return nil, fmt.Errorf("mapread: repository %q is not owner/name", s.Repo)
	}
	return u, nil
}

// GitHub's length limits: a login of at most 39 characters
// (https://docs.github.com/en/enterprise-server@3.22/admin/managing-iam/iam-configuration-reference/username-considerations-for-external-authentication,
// which states it for users; an organization's name is a login in the same
// namespace, so the cap binds either owner)
// and a repository name of at most 100
// (https://docs.github.com/en/repositories/creating-and-managing-repositories/creating-a-new-repository).
const (
	maxOwnerLen = 39
	maxNameLen  = 100
)

func validRepo(repo string) bool {
	owner, name, ok := strings.Cut(repo, "/")
	return ok && repoSegment(owner, maxOwnerLen) && repoSegment(name, maxNameLen)
}

func repoSegment(s string, maxLen int) bool {
	return len(s) <= maxLen && s != "." && s != ".." && segmentRE.MatchString(s)
}

// Latest asks which tag the latest release is, reading no body: GitHub
// answers releases/latest with a 302 to the tag's page. A transferred or
// renamed repository answers with a 301 or 308 to its new releases/latest
// on the same host; Latest follows one and returns a Release whose Source
// names the new repository. A 302 to anything but a dated data release's
// tag, a move it cannot follow and a second move are ErrRelease wrapping the
// answer's *StatusError; any other status is that plain *StatusError. c must
// not be nil; its CheckRedirect is not used.
func (s Source) Latest(ctx context.Context, c *http.Client) (Release, error) {
	if c == nil {
		return Release{}, errors.New("mapread: Latest needs an HTTP client")
	}
	base, err := s.base()
	if err != nil {
		return Release{}, err
	}
	nc := *c
	nc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	latest := base.String() + "/" + s.Repo + "/releases/latest"
	a, err := ask(ctx, &nc, latest)
	if err != nil {
		return Release{}, err
	}
	if isMove(a.se.Code) {
		if s.Repo, err = moved(base, a); err != nil {
			return Release{}, err
		}
		latest = base.String() + "/" + s.Repo + "/releases/latest"
		if a, err = ask(ctx, &nc, latest); err != nil {
			return Release{}, err
		}
		if isMove(a.se.Code) {
			return Release{}, fmt.Errorf("%w: latest release moved twice: %w", ErrRelease, a.se)
		}
	}
	if a.se.Code != http.StatusFound {
		return Release{}, a.se
	}
	loc, err := location(a)
	if err != nil {
		return Release{}, err
	}
	prefix := base.String() + "/" + s.Repo + "/releases/tag/"
	tag, ok := strings.CutPrefix(loc, prefix)
	if !ok || !tagRE.MatchString(tag) {
		return Release{}, fmt.Errorf("%w: latest release points at %q, not %s<vYYYY.MM.DD>: %w", ErrRelease, redact(loc), prefix, a.se)
	}
	return Release{Source: s, Tag: tag}, nil
}

func isMove(code int) bool {
	return code == http.StatusMovedPermanently || code == http.StatusPermanentRedirect
}

// answer is a response with its body closed: its status, and its Location
// resolved or the reason it has none.
type answer struct {
	se     *StatusError
	locErr error
	loc    string
}

// ask requests u through c, which follows no redirect.
func ask(ctx context.Context, c *http.Client, u string) (answer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return answer{}, err
	}
	resp, err := do(*c, req)
	if bl, ok := errors.AsType[*locationError](err); ok {
		return answer{se: newStatusError(u, bl.resp), locErr: bl}, nil
	}
	if err != nil {
		return answer{}, fmt.Errorf("mapread: latest release: %w", err)
	}
	_ = resp.Body.Close()
	// Location resolves against resp.Request, which a RoundTripper need not set.
	resp.Request = req
	a := answer{se: newStatusError(u, resp)}
	if loc, err := resp.Location(); err != nil {
		a.locErr = err
	} else {
		a.loc = loc.String()
	}
	return a, nil
}

// moved is the owner/name a 301 or 308 moves the repository to, on base's
// host
// (https://docs.github.com/en/repositories/creating-and-managing-repositories/transferring-a-repository).
func moved(base *url.URL, a answer) (string, error) {
	loc, err := location(a)
	if err != nil {
		return "", err
	}
	repo, ok := strings.CutPrefix(loc, base.String()+"/")
	if ok {
		repo, ok = strings.CutSuffix(repo, "/releases/latest")
	}
	if !ok || !validRepo(repo) {
		return "", fmt.Errorf("%w: latest release moved to %q, not %s/<owner>/<name>/releases/latest: %w", ErrRelease, redact(loc), base, a.se)
	}
	return repo, nil
}

// location is a's Location; an answer with none is ErrRelease.
func location(a answer) (string, error) {
	if a.locErr != nil {
		return "", fmt.Errorf("%w: latest release: %w: %w", ErrRelease, a.locErr, a.se)
	}
	return a.loc, nil
}

// Fetch reads r's GitHub release record, its animap.json and .sha256 sidecar,
// and decodes the verified body under lim; c must not be nil, and its
// CheckRedirect is unused. ErrProvenance refuses a record not showing
// github-actions[bot] made the release and both assets or giving animap.json
// no sha256 digest, and a body that digest does not name; ErrRelease an
// undated tag, another release's record or one over 1 MiB; ErrChecksum a
// sidecar over 1 KiB, one ParseSidecar refuses, or a body it does not name;
// ErrTooLarge a body over lim.MaxDocumentBytes; ErrRedirect a redirect
// off HTTPS or its hosts; Decode its refusals. Nothing else refuses a release.
func (r Release) Fetch(ctx context.Context, c *http.Client, lim Limits) (Fetched, error) {
	f, err := r.fetch(ctx, c, lim)
	if de, ok := errors.AsType[*decodeError](err); ok {
		return f, de.err
	}
	return f, err
}

// decodeError marks Decode's refusal of a fetched body, so a Refresher can
// tell Decode's ErrTooLarge, whose text holds no URL, from the download cap's.
type decodeError struct{ err error }

func (e *decodeError) Error() string { return e.err.Error() }
func (e *decodeError) Unwrap() error { return e.err }

// fetch is Fetch with Decode's error marked as a *decodeError.
func (r Release) fetch(ctx context.Context, c *http.Client, lim Limits) (Fetched, error) {
	if c == nil {
		return Fetched{}, errors.New("mapread: Fetch needs an HTTP client")
	}
	base, err := r.Source.base()
	if err != nil {
		return Fetched{}, err
	}
	if !tagRE.MatchString(r.Tag) {
		return Fetched{}, fmt.Errorf("%w: tag %q is not a dated data release", ErrRelease, r.Tag)
	}
	digest, err := r.provenance(ctx, *c, base)
	if err != nil {
		return Fetched{}, err
	}
	lim = lim.orDefault()
	policy := redirects(append([]string{base.Hostname()}, assetHosts...))
	dir := base.String() + "/" + r.Source.Repo + "/releases/download/" + r.Tag + "/"
	side, err := get(ctx, *c, policy, dir+SidecarName, nil, maxSidecarBytes, ErrChecksum)
	if err != nil {
		return Fetched{}, err
	}
	want, err := ParseSidecar(side)
	if err != nil {
		return Fetched{}, fmt.Errorf("%w: %s animap.json.sha256 is not one sha256sum line for animap.json", ErrChecksum, r.Tag)
	}
	body, err := get(ctx, *c, policy, dir+AssetName, nil, lim.MaxDocumentBytes, ErrTooLarge)
	if err != nil {
		return Fetched{}, err
	}
	sum := sha256.Sum256(body)
	if sum != want {
		return Fetched{}, fmt.Errorf("%w: %s animap.json does not match its sidecar", ErrChecksum, r.Tag)
	}
	if digest != "sha256:"+hex.EncodeToString(want[:]) {
		return Fetched{}, fmt.Errorf("%w: %s animap.json is not the body its release record's digest names", ErrProvenance, r.Tag)
	}
	doc, err := Decode(bytes.NewReader(body), lim)
	if err != nil {
		return Fetched{}, &decodeError{err}
	}
	return Fetched{Document: doc, Bytes: int64(len(body)), SHA256: sum}, nil
}

// releaseAsset is one asset a release record lists.
type releaseAsset struct {
	Uploader struct {
		Login string `json:"login"`
	} `json:"uploader"`
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

// provenance is the digest r's record gives its animap.json, once the record
// names r.Tag, and publisher as the release's author and as the uploader of
// animap.json and its sidecar, each listed once. It reads the record from
// api.github.com for github.com, else from GitHub Enterprise Server's /api/v3
// on base, following redirects on that host only
// (https://docs.github.com/en/rest/releases/releases#get-a-release-by-tag-name).
func (r Release) provenance(ctx context.Context, c http.Client, base *url.URL) (string, error) {
	api := base.JoinPath("api", "v3")
	if base.Host == "github.com" {
		api = &url.URL{Scheme: "https", Host: "api.github.com"}
	}
	u := api.String() + "/repos/" + r.Source.Repo + "/releases/tags/" + r.Tag
	body, err := get(ctx, c, redirects([]string{api.Hostname()}), u, apiHeader, maxRecordBytes, ErrRelease)
	if err != nil {
		return "", err
	}
	var rec struct {
		TagName string `json:"tag_name"`
		Author  struct {
			Login string `json:"login"`
		} `json:"author"`
		Assets []releaseAsset `json:"assets"`
	}
	// A body that does not decode may be one cut at a clean EOF, so it judges
	// nothing.
	if err := json.Unmarshal(body, &rec); err != nil {
		return "", fmt.Errorf("mapread: %s's release record: %w", r.Tag, err)
	}
	if rec.TagName != r.Tag {
		return "", fmt.Errorf("%w: %s's release record names tag %.64q", ErrRelease, r.Tag, rec.TagName)
	}
	if rec.Author.Login != publisher {
		return "", fmt.Errorf("%w: %s was created by %.64q", ErrProvenance, r.Tag, rec.Author.Login)
	}
	return uploaded(r.Tag, rec.Assets)
}

// uploaded is the sha256 digest of the one animap.json in assets, once it and
// the one sidecar there were uploaded by publisher.
func uploaded(tag string, assets []releaseAsset) (string, error) {
	var digest string
	listed := map[string]int{}
	for _, a := range assets {
		if a.Name != AssetName && a.Name != SidecarName {
			continue
		}
		listed[a.Name]++
		if a.Uploader.Login != publisher {
			return "", fmt.Errorf("%w: %s's %s was uploaded by %.64q", ErrProvenance, tag, a.Name, a.Uploader.Login)
		}
		if a.Name == AssetName {
			digest = a.Digest
		}
	}
	if listed[AssetName] != 1 || listed[SidecarName] != 1 {
		return "", fmt.Errorf("%w: %s's release record does not list animap.json and its sidecar once each", ErrProvenance, tag)
	}
	if !digestRE.MatchString(digest) {
		return "", fmt.Errorf("%w: %s's release record gives animap.json no sha256 digest", ErrProvenance, tag)
	}
	return digest, nil
}

func redirects(hosts []string) func(*http.Request, []*http.Request) error {
	policy := httpclient.RedirectPolicy(httpclient.WithAllowedHosts(hosts...))
	return func(req *http.Request, via []*http.Request) error {
		// httpclient refuses only the https-to-http downgrade, and a caller's
		// transport may serve another scheme.
		err := fmt.Errorf("redirect to scheme %q", req.URL.Scheme)
		if strings.EqualFold(req.URL.Scheme, "https") {
			err = policy(req, via)
		}
		if err == nil {
			return nil
		}
		// req.Response is the redirect that asked for req; via's last request
		// received it. A RoundTripper need not set Response.Request.
		se := newStatusError(via[len(via)-1].URL.String(), req.Response)
		// A chain past the hop cap is a server's loop, not a verdict on the
		// release.
		if rr, ok := errors.AsType[*httpclient.RedirectRefusedError](err); ok && rr.Reason == httpclient.RedirectTooMany {
			return fmt.Errorf("%w: %w", err, se)
		}
		return fmt.Errorf("%w: %w: %w", ErrRedirect, err, se)
	}
}

// get reads one body of at most limit bytes through c under policy, asked
// with header, refusing a longer one with over. Any answer but 200, a 3xx
// the client did not follow included, is the *StatusError of the URL that
// gave it.
func get(ctx context.Context, c http.Client, policy func(*http.Request, []*http.Request) error, u string, header http.Header, limit int64, over error) ([]byte, error) {
	// at is the last URL the policy let the client follow, which is the one
	// that answered: Response.Request may be unset.
	at := u
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := policy(req, via); err != nil {
			return err
		}
		at = req.URL.String()
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, err
	}
	if header != nil {
		req.Header = header.Clone()
	}
	resp, err := do(c, req)
	if bl, ok := errors.AsType[*locationError](err); ok {
		return nil, newStatusError(at, bl.resp)
	}
	if err != nil {
		return nil, fmt.Errorf("mapread: %s: %w", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, newStatusError(at, resp)
	}
	lr := &io.LimitedReader{R: resp.Body, N: limit}
	body, err := io.ReadAll(lr)
	if err != nil {
		return nil, fmt.Errorf("mapread: %s: %w", u, err)
	}
	if lr.N > 0 {
		return body, nil
	}
	var probe [1]byte
	switch _, perr := io.ReadAtLeast(resp.Body, probe[:], 1); {
	case perr == nil:
		return nil, fmt.Errorf("%w: %s is over %d bytes", over, u, limit)
	case !errors.Is(perr, io.EOF):
		return nil, fmt.Errorf("mapread: %s: %w", u, perr)
	}
	return body, nil
}

// do sends req through c with its transport behind locationGuard, and
// redacts the URL net/http's *url.Error names (net/http quotes a refused
// redirect's Location there).
func do(c http.Client, req *http.Request) (*http.Response, error) {
	c.Transport = locationGuard{rt: c.Transport}
	resp, err := c.Do(req)
	if ue, ok := errors.AsType[*url.Error](err); ok {
		ue.URL = redact(ue.URL)
	}
	return resp, err
}

// locationGuard answers a 3xx whose Location does not parse with
// *locationError, before net/http parses it and quotes it raw in its error
// (net/http client.go, Client.do). A nil rt is http.DefaultTransport.
type locationGuard struct{ rt http.RoundTripper }

func (g locationGuard) RoundTrip(req *http.Request) (*http.Response, error) {
	rt := g.rt
	if rt == nil {
		rt = http.DefaultTransport
	}
	resp, err := rt.RoundTrip(req)
	if err != nil || resp.StatusCode < 300 || resp.StatusCode > 399 {
		return resp, err
	}
	if loc := resp.Header.Get("Location"); loc != "" {
		if _, perr := req.URL.Parse(loc); perr != nil {
			_ = resp.Body.Close()
			return nil, &locationError{resp: resp}
		}
	}
	return resp, nil
}

// locationError is a 3xx whose Location does not parse; resp is that answer,
// its body closed.
type locationError struct{ resp *http.Response }

func (*locationError) Error() string { return "redirect Location does not parse" }
