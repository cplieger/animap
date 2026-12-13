package mapread

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"
)

// documentedRefusals is Refusal's godoc order.
var documentedRefusals = []error{ErrProvenance, ErrRedirect, ErrRelease, ErrChecksum, ErrVersion, ErrTooLarge, ErrNotDocument, ErrInvalid}

func TestRefusal(t *testing.T) {
	other := errors.New("unrelated")
	for _, s := range documentedRefusals {
		for name, err := range map[string]error{
			"itself":  s,
			"wrapped": fmt.Errorf("mapread: x: %w", s),
			"joined":  errors.Join(other, fmt.Errorf("%w: y", s)),
		} {
			if got := Refusal(err); got != s {
				t.Errorf("Refusal(%s %v) = %v, want %v", name, s, got, s)
			}
		}
	}
	for i, first := range documentedRefusals {
		for _, later := range documentedRefusals[i+1:] {
			if got := Refusal(errors.Join(later, first)); got != first {
				t.Errorf("Refusal(%v joined with %v) = %v, want the earlier %v", later, first, got, first)
			}
		}
	}
	if got := Refusal(&VersionError{Found: 9}); got != ErrVersion {
		t.Errorf("Refusal(*VersionError) = %v, want ErrVersion", got)
	}
	for name, err := range map[string]error{
		"nil":          nil,
		"a status":     &StatusError{URL: "https://github.com/x", Code: http.StatusNotFound},
		"cancellation": fmt.Errorf("mapread: %w", context.Canceled),
		"a cut body":   fmt.Errorf("mapread: %w", io.ErrUnexpectedEOF),
		"a transport":  &url.Error{Op: "Get", URL: "https://github.com/x", Err: other},
		"unrelated":    other,
	} {
		if got := Refusal(err); got != nil {
			t.Errorf("Refusal(%s) = %v, want nil", name, got)
		}
	}
}

// A canceled call says nothing about the release.
func TestCanceledRefusesNothing(t *testing.T) {
	body := encodeSample(t)
	f := &release{assets: map[string]string{assetPath: body, assetPath + ".sha256": sidecar(body)}}
	src, c := serve(t, f)
	f.latest = latestAt(src.Base, tag)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, latestErr := src.Latest(ctx, c)
	_, fetchErr := (Release{Source: src, Tag: tag}).Fetch(ctx, c, DefaultLimits())
	for name, err := range map[string]error{"Latest": latestErr, "Fetch": fetchErr} {
		if !errors.Is(err, context.Canceled) || Refusal(err) != nil {
			t.Errorf("%s = %v, want context.Canceled and no refusal", name, err)
		}
		if se, ok := errors.AsType[*StatusError](err); ok {
			t.Errorf("%s error %v carries %+v, want no StatusError", name, err, se)
		}
	}
}
