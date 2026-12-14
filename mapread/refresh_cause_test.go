package mapread

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/cplieger/go/httpclient/v2"
)

// leakURL is a request URL whose host, path and query no Refresh error may
// quote, and leakAddr the address it dialled.
const leakURL = "https://leak.example/releases/download/v2026.10.15/animap.json?token=s3cret"

var leakAddr = &net.TCPAddr{IP: net.IPv4(203, 0, 113, 7), Port: 443}

// leaks are the parts of leakURL and leakAddr a Refresh error must not hold.
var leaks = []string{"leak.example", "/releases/download", "token", "s3cret", "203.0.113.7", "https://"}

// transportFailures holds, for each cause httpclient.CauseOf names, a
// transport failure of that class as net/http returns it, URL and address
// included.
var transportFailures = map[httpclient.Cause]error{
	httpclient.CauseDNS: &url.Error{Op: "Get", URL: leakURL, Err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{
		Err: "no such host", Name: "leak.example", Server: "203.0.113.7:53", IsNotFound: true,
	}}},
	httpclient.CauseRefused: &url.Error{Op: "Get", URL: leakURL, Err: &net.OpError{Op: "dial", Net: "tcp", Addr: leakAddr, Err: &os.SyscallError{
		Syscall: "connect", Err: syscall.ECONNREFUSED,
	}}},
	httpclient.CauseReset: &url.Error{Op: "Get", URL: leakURL, Err: &net.OpError{Op: "read", Net: "tcp", Addr: leakAddr, Err: &os.SyscallError{
		Syscall: "read", Err: syscall.ECONNRESET,
	}}},
	httpclient.CauseTimeout: &url.Error{Op: "Get", URL: leakURL, Err: &net.OpError{Op: "dial", Net: "tcp", Addr: leakAddr, Err: os.ErrDeadlineExceeded}},
	httpclient.CauseTLS: &url.Error{Op: "Get", URL: leakURL, Err: &tls.CertificateVerificationError{Err: x509.HostnameError{
		Certificate: &x509.Certificate{DNSNames: []string{"other.example"}}, Host: "leak.example",
	}}},
	httpclient.CauseTooLarge: fmt.Errorf("mapread: %s: %w", leakURL, &http.MaxBytesError{Limit: 1024}),
}

// treeText is err's %+v and that of every error below it.
func treeText(err error) string {
	if err == nil {
		return ""
	}
	s := fmt.Sprintf("%+v\n", err)
	switch u := err.(type) {
	case interface{ Unwrap() error }:
		s += treeText(u.Unwrap())
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			s += treeText(e)
		}
	}
	return s
}

// A transport failure's cause stays readable through the error tree:
// httpclient.CauseOf reads the same Cause back from what refreshErr returns,
// whose text and tree hold no part of the URL or the address.
func TestRefreshErrKeepsTheCause(t *testing.T) {
	for c := httpclient.Cause(1); !strings.HasPrefix(c.String(), "Cause("); c++ {
		t.Run(c.String(), func(t *testing.T) {
			orig, ok := transportFailures[c]
			if !ok {
				t.Fatalf("no transport failure of cause %s to test", c)
			}
			if got := httpclient.CauseOf(orig); got != c {
				t.Fatalf("CauseOf(the transport failure) = %s, want %s", got, c)
			}
			err := refreshErr(t.Context(), "release "+tag, orig)
			if got := httpclient.CauseOf(err); got != c {
				t.Errorf("CauseOf(refreshErr) = %s, want %s", got, c)
			}
			if want := "mapread: release " + tag + ": request failed (" + c.String() + ")"; err.Error() != want {
				t.Errorf("refreshErr = %q, want %q", err.Error(), want)
			}
			text := treeText(err)
			for _, l := range leaks {
				if strings.Contains(text, l) {
					t.Errorf("the error tree quotes %q:\n%s", l, text)
				}
			}
		})
	}
}

// Each class's representative answers errors.Is and errors.As as the
// failure it replaces would.
func TestRefreshErrCauseMatches(t *testing.T) {
	errOf := func(c httpclient.Cause) error { return refreshErr(t.Context(), "latest release", transportFailures[c]) }
	for c, target := range map[httpclient.Cause]error{
		httpclient.CauseRefused: syscall.ECONNREFUSED,
		httpclient.CauseReset:   syscall.ECONNRESET,
		httpclient.CauseTimeout: os.ErrDeadlineExceeded,
	} {
		if !errors.Is(errOf(c), target) {
			t.Errorf("errors.Is(%s failure, %v) = false, want true", c, target)
		}
	}
	if ne, ok := errors.AsType[net.Error](errOf(httpclient.CauseTimeout)); !ok || !ne.Timeout() {
		t.Errorf("timeout failure: net.Error %v, %t; want one whose Timeout is true", ne, ok)
	}
	if _, ok := errors.AsType[*net.DNSError](errOf(httpclient.CauseDNS)); !ok {
		t.Error("dns failure holds no *net.DNSError")
	}
	if tl, ok := errors.AsType[*httpclient.ResponseTooLargeError](errOf(httpclient.CauseTooLarge)); !ok || tl.Limit() != 1024 {
		t.Errorf("too_large failure: ResponseTooLargeError %v, %t; want the 1024-byte limit kept", tl, ok)
	}
	if err := refreshErr(t.Context(), "latest release", errors.New("dial tcp leak.example:443: boom")); httpclient.CauseOf(err) != httpclient.CauseUnknown {
		t.Errorf("an unclassified failure reads cause %s, want unknown", httpclient.CauseOf(err))
	}
}

// Refresh returns a reset as a reset, through net/http's own wrapping.
func TestRefreshResetCause(t *testing.T) {
	fastRetries(t)
	n := published(encodeSample(t))
	maps.Copy(n.replies, map[string]reply{docURL: {err: &net.OpError{Op: "read", Net: "tcp", Addr: leakAddr, Err: &os.SyscallError{Syscall: "read", Err: syscall.ECONNRESET}}}})
	var built []*Fetched
	_, _, out, err := indexer(n, &built).Refresh(t.Context(), Held{})
	if out != Failed || httpclient.CauseOf(err) != httpclient.CauseReset || !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("Refresh = %d, %v (cause %s); want Failed on a reset", out, err, httpclient.CauseOf(err))
	}
	if text := treeText(err); strings.Contains(text, "github.com") || strings.Contains(text, "203.0.113.7") {
		t.Errorf("the error tree quotes the URL or the address:\n%s", text)
	}
}
