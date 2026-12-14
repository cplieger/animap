package mapread

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"

	"github.com/cplieger/go/httpclient/v2"
)

// Reader names what judged a release: this package's format Version, the
// Limits Fetch decoded under with each zero filled from DefaultLimits, and
// Build, the caller's own name for its build's rules.
type Reader struct {
	// Build should name the app's version and nothing that changes per run:
	// an upgrade is when acceptance can change, so each upgrade retries each
	// refused tag once.
	Build   string `json:"build,omitempty"`
	Limits  Limits `json:"limits"`
	Version int    `json:"version"`
}

// Held is what a Refresher remembers between refreshes. Keep it beside the
// value it describes, in memory or persisted; the zero Held holds nothing.
type Held struct {
	Refused *Refused `json:"refused,omitempty"`
	// Tag is the release the caller's value was built from; "" holds none.
	// A caller that lost its value passes Tag "". Refresh never downloads an
	// older release, so while the latest is one this Reader refused the
	// caller holds no value until a release it accepts is published.
	Tag string `json:"tag,omitempty"`
}

// Refused is the latest release a Reader refused, and why.
type Refused struct {
	Tag    string `json:"tag"`
	Reason Reason `json:"reason"`
	Reader Reader `json:"reader"`
}

// Reason is a refusal's class: "provenance", "redirect", "release",
// "checksum", "version", "too_large", "not_document", "invalid" (each
// mapread sentinel), or "build" (the caller's Build).
type Reason string

// sentinels maps each Reason to the error it matches.
var sentinels = map[Reason]error{
	"provenance": ErrProvenance, "redirect": ErrRedirect, "release": ErrRelease, "checksum": ErrChecksum,
	"version": ErrVersion, "too_large": ErrTooLarge, "not_document": ErrNotDocument, "invalid": ErrInvalid,
	"build": ErrBuild,
}

func reasonOf(sentinel error) Reason {
	for r, s := range sentinels {
		if s == sentinel {
			return r
		}
	}
	return ""
}

// ErrBuild wraps an error the caller's Build returned.
var ErrBuild = errors.New("mapread: the caller's build refused the release")

// RefusedError is the answer for a latest release Held already records as
// refused by the current Reader; it matches that Reason's sentinel, or ErrBuild.
type RefusedError struct {
	Tag    string
	Reason Reason
}

func (e *RefusedError) Error() string {
	return "mapread: release " + e.Tag + " was refused before by this reader (" + string(e.Reason) + ")"
}

// Unwrap returns the Reason's sentinel, or nil for a Reason this package
// does not know (a Held a later version persisted).
func (e *RefusedError) Unwrap() error { return sentinels[e.Reason] }

// Outcome is what one Refresh did.
type Outcome int

// The outcomes of a Refresh.
const (
	Unchanged    Outcome = iota + 1 // the latest release is Held.Tag; nothing downloaded
	Loaded                          // a new release was fetched and built; the value is set
	StillRefused                    // the latest release is one this Reader refused; nothing downloaded
	Rejected                        // the latest release was fetched and refused now; Held records it
	Failed                          // the check or download failed without judging the release
)

// Refresher keeps a caller's value on the newest release its Build accepts.
type Refresher[T any] struct {
	Client *http.Client // required
	// Build turns a verified release into the caller's value. It must
	// answer the same release the same way: an error refuses the release
	// for this Reader. BuildID names its rules (Reader.Build says what to
	// name); changing it retries refusals.
	Build   func(*Fetched) (T, error) // required
	Source  Source
	BuildID string
	Limits  Limits
}

// tries bounds the tries of one request a transient answer fails.
const tries = 3

// retryBaseDelay is the first wait between tries; a variable so tests can
// shorten it.
var retryBaseDelay = time.Second

// quiet keeps httpclient's retry lines, which carry error text, out of the
// caller's log.
var quiet = slog.New(slog.DiscardHandler)

// Reader is the Reader r judges with.
func (r *Refresher[T]) Reader() Reader {
	return Reader{Version: Version, Limits: r.Limits.orDefault(), Build: r.BuildID}
}

// Refresh checks the latest release against held and returns the Held to
// keep, the new value when out is Loaded, and the cause for any outcome
// but Unchanged and Loaded. Failed and StillRefused return held itself.
// Each request is tried up to three times; a refusal and a rate limit
// are not retried. No error it returns carries any part of a request URL,
// and it returns once ctx ends, a wait between tries included. It keeps no
// state, logs nothing and is safe for concurrent use.
func (r *Refresher[T]) Refresh(ctx context.Context, held Held) (next Held, value T, out Outcome, err error) {
	if bad := r.check(); bad != nil {
		return held, value, Failed, bad
	}
	rel, err := retry(ctx, func(ctx context.Context) (Release, error) { return r.Source.Latest(ctx, r.Client) })
	if err != nil {
		return held, value, Failed, refreshErr(ctx, "latest release", err)
	}
	if held.Tag != "" && rel.Tag == held.Tag {
		return Held{Tag: held.Tag}, value, Unchanged, nil
	}
	reader := r.Reader()
	if p := held.Refused; p != nil && p.Tag == rel.Tag && p.Reader == reader {
		return held, value, StillRefused, &RefusedError{Tag: rel.Tag, Reason: p.Reason}
	}
	f, err := retry(ctx, func(ctx context.Context) (Fetched, error) { return rel.fetch(ctx, r.Client, r.Limits) })
	if err != nil {
		if s := Refusal(err); s != nil {
			next = Held{Tag: held.Tag, Refused: &Refused{Tag: rel.Tag, Reason: reasonOf(s), Reader: reader}}
			return next, value, Rejected, refreshErr(ctx, "release "+rel.Tag, err)
		}
		return held, value, Failed, refreshErr(ctx, "release "+rel.Tag, err)
	}
	v, err := r.Build(&f)
	if err != nil {
		next = Held{Tag: held.Tag, Refused: &Refused{Tag: rel.Tag, Reason: "build", Reader: reader}}
		return next, value, Rejected, fmt.Errorf("%w: %s: %w", ErrBuild, rel.Tag, err)
	}
	return Held{Tag: rel.Tag}, v, Loaded, nil
}

// check refuses a Refresher that cannot run; the texts quote nothing of
// Source, which may carry a credential.
func (r *Refresher[T]) check() error {
	switch {
	case r.Client == nil:
		return errors.New("mapread: Refresher needs a Client")
	case r.Build == nil:
		return errors.New("mapread: Refresher needs a Build")
	}
	if _, err := r.Source.base(); err != nil {
		return errors.New("mapread: Refresher.Source is not an https origin with an owner/name repository")
	}
	return nil
}

// retry runs fn through httpclient.Do; a refusal answers the same way every
// time, so it is never retried even when it wraps a transient status.
func retry[V any](ctx context.Context, fn func(context.Context) (V, error)) (V, error) {
	return httpclient.Do(ctx, func(ctx context.Context) (V, error) {
		v, err := fn(ctx)
		if Refusal(err) != nil {
			err = httpclient.Permanent(err)
		}
		return v, err
	}, httpclient.WithMaxAttempts(tries), httpclient.WithBaseDelay(retryBaseDelay), httpclient.WithLogger(quiet))
}

// refreshError is a Refresh failure built only from values mapread owns,
// so no URL a request used or a server named reaches its text or its tree.
type refreshError struct {
	msg  string
	errs []error
}

func (e *refreshError) Error() string   { return e.msg }
func (e *refreshError) Unwrap() []error { return e.errs }

// refreshErr is err, from Latest or fetch at where, rebuilt as a
// refreshError: its refusal sentinel, Decode's own error, a copy of its
// *StatusError with no URL, the context error and a transport failure's
// *causeError, never err's own text.
func refreshErr(ctx context.Context, where string, err error) error {
	e := &refreshError{msg: "mapread: " + where + ": "}
	var status string
	if se, ok := errors.AsType[*StatusError](err); ok {
		c := *se
		c.URL = ""
		e.errs = append(e.errs, &c)
		status = c.Error()
		if c.RateLimited() {
			status += ", rate limited"
		}
	}
	ctxErr := ctx.Err()
	for _, s := range []error{context.Canceled, context.DeadlineExceeded} {
		if ctxErr == nil && errors.Is(err, s) {
			ctxErr = s
		}
	}
	switch s := Refusal(err); {
	case s != nil:
		e.msg += "refused (" + string(reasonOf(s)) + ")"
		e.errs = append(e.errs, s)
		if status != "" {
			e.msg += ": " + status
		}
		if de, ok := errors.AsType[*decodeError](err); ok {
			e.msg += ": " + de.err.Error()
			e.errs = append(e.errs, de.err)
		}
	case ctxErr != nil:
		e.msg += ctxErr.Error()
		e.errs = append(e.errs, ctxErr)
	case status != "":
		e.msg += status
	default:
		e.msg += "request failed"
		if c := httpclient.CauseOf(err); c != httpclient.CauseUnknown {
			e.msg += " (" + c.String() + ")"
			e.errs = append(e.errs, newCauseError(c, err))
		}
	}
	return e
}

// causeError is a transport failure's Cause, kept in a refreshError's tree in
// place of the failure, which names the URL. Its text is the cause's name;
// below it is a representative of the class, holding no URL, host or address,
// from which httpclient.CauseOf reads the same Cause back.
type causeError struct {
	rep error
	c   httpclient.Cause
}

func (e *causeError) Error() string { return e.c.String() }
func (e *causeError) Unwrap() error { return e.rep }

// newCauseError returns c, which httpclient.CauseOf read from err. A body over
// its cap keeps the cap; the other classes stand for any failure of the class:
// ECONNREFUSED, ECONNRESET, os.ErrDeadlineExceeded, a *net.DNSError naming no
// host or server, and a tls.RecordHeaderError with no connection.
func newCauseError(c httpclient.Cause, err error) *causeError {
	e := &causeError{c: c}
	switch c {
	case httpclient.CauseDNS:
		e.rep = &net.DNSError{Err: "the host name did not resolve"}
	case httpclient.CauseRefused:
		e.rep = syscall.ECONNREFUSED
	case httpclient.CauseReset:
		e.rep = syscall.ECONNRESET
	case httpclient.CauseTimeout:
		e.rep = os.ErrDeadlineExceeded
	case httpclient.CauseTLS:
		e.rep = tls.RecordHeaderError{Msg: "tls: handshake failed"}
	case httpclient.CauseTooLarge:
		var limit int64
		if tl, ok := errors.AsType[*httpclient.ResponseTooLargeError](err); ok {
			limit = tl.Limit()
		} else if mb, ok := errors.AsType[*http.MaxBytesError](err); ok {
			limit = mb.Limit
		}
		e.rep = httpclient.NewResponseTooLargeError(limit)
	}
	return e
}
