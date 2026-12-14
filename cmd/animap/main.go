// Command animap verifies a mapping export before it is published as a
// release of animap.json.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/animap/internal/release"
	"github.com/cplieger/animap/mapread"
	"github.com/cplieger/go/slogx"
)

const usage = `usage: animap verify -in file -sidecar file [-previous file] [-write-sidecar file]
                      [-accept-shrink] [-accept-stale]

commands:
  verify  check a mapping export against its sidecar, decode it, check its
          census against the latest release and its freshness, write the
          release's sidecar, and print what the release notes carry
`

// maxSidecarBytes bounds the sidecar read; a sidecar is one 78-byte line.
const maxSidecarBytes = 1 << 10

var (
	// errUsage marks a bad invocation (exit 2) rather than a failed run (exit 1).
	errUsage = errors.New("usage")
	errStale = errors.New("verify: the export is stale")
)

// What -previous held, as verdict.Previous names it.
const (
	previousNone       = "none"
	previousComparable = "comparable"
	// previousEarlier is a release in the earlier shape of version 2,
	// which mapread refuses: the export is the first of its shape.
	previousEarlier = "earlier-shape"
	previousOther   = "other-version"
)

func main() {
	slogx.Setup(slogx.Options{Output: os.Stderr, Format: slogx.Text, Level: slog.LevelInfo})
	err := run(os.Args[1:], os.Stdout, slog.Default(), time.Now())
	switch {
	case err == nil:
	case errors.Is(err, errUsage):
		fmt.Fprint(os.Stderr, usage)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	default:
		slog.Error("animap: failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer, log *slog.Logger, now time.Time) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: no command", errUsage)
	}
	if args[0] != "verify" {
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
	return runVerify(args[1:], stdout, log, now)
}

// verdict is what verify prints: one JSON object, which the publish script
// reads for the release notes.
type verdict struct {
	PreviousCensus *mapread.Census `json:"previous_census,omitempty"`
	ContentHash    string          `json:"content_hash"`
	Previous       string          `json:"previous"`
	PreviousHash   string          `json:"previous_hash,omitempty"`
	GeneratedAt    string          `json:"generated_at"`
	Revision       string          `json:"revision"`
	TitlesDump     string          `json:"titles_dump"`
	Notice         string          `json:"notice"`
	Stale          []string        `json:"stale,omitempty"`
	Census         mapread.Census  `json:"census"`
	Changed        bool            `json:"changed"`
}

func runVerify(args []string, stdout io.Writer, log *slog.Logger, now time.Time) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	in := fs.String("in", "", "the export's animap.json")
	sidecar := fs.String("sidecar", "", "the export's animap.json.sha256")
	writeSidecar := fs.String("write-sidecar", "", "write the release's animap.json.sha256 here once the export passes")
	prevPath := fs.String("previous", "", "the latest release's animap.json (a missing file: no release)")
	acceptShrink := fs.Bool("accept-shrink", false, "accept a population under "+strconv.Itoa(mapread.KeepPercent)+" % of the latest release, never one at 0")
	acceptStale := fs.Bool("accept-stale", false, "accept an export older than the freshness bounds")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: verify: %w", errUsage, err)
	}
	switch {
	case fs.NArg() > 0:
		return fmt.Errorf("%w: verify: unexpected argument %q", errUsage, fs.Arg(0))
	case *in == "":
		return fmt.Errorf("%w: verify needs -in", errUsage)
	case *sidecar == "":
		return fmt.Errorf("%w: verify needs -sidecar", errUsage)
	}
	doc, sum, err := readExport(*in, *sidecar)
	if err != nil {
		return err
	}
	v := verdict{
		GeneratedAt: doc.GeneratedAt, Revision: doc.Sources.Mapping.Revision, TitlesDump: doc.Sources.AniDB.TitlesDump,
		Notice: doc.Attribution.Notice, Census: mapread.CensusOf(doc),
	}
	if v.ContentHash, err = mapread.ContentHash(doc); err != nil {
		return err
	}
	stale, err := release.Stale(doc, now)
	switch {
	case err != nil:
		return err
	case len(stale) > 0 && !*acceptStale:
		return fmt.Errorf("%w: %s", errStale, strings.Join(stale, "; "))
	case len(stale) > 0:
		log.Warn("verify: the export is stale, accepted with -accept-stale", "reasons", stale)
		v.Stale = stale
	}
	if err := compare(*prevPath, *acceptShrink, &v); err != nil {
		return err
	}
	if *writeSidecar != "" {
		if err := os.WriteFile(*writeSidecar, mapread.Sidecar(sum), 0o600); err != nil {
			return fmt.Errorf("verify: %w", err)
		}
	}
	log.Info("verify: the export passes", "content_hash", v.ContentHash, "previous", v.Previous, "changed", v.Changed,
		"revision", v.Revision, "titles_dump", v.TitlesDump)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(&v)
}

// compare records in v the latest release at prevPath and checks v's
// census against it, or against the floors when there is none to compare.
func compare(prevPath string, acceptShrink bool, v *verdict) error {
	prev, err := readPrevious(prevPath, v)
	if err != nil {
		return fmt.Errorf("verify: %s: %w", prevPath, err)
	}
	if prev != nil {
		pp := mapread.CensusOf(prev)
		v.PreviousCensus = &pp
		if v.PreviousHash, err = mapread.ContentHash(prev); err != nil {
			return err
		}
	}
	v.Changed = v.ContentHash != v.PreviousHash
	if v.PreviousCensus != nil {
		err = mapread.CheckShrink(*v.PreviousCensus, v.Census, acceptShrink)
	} else {
		err = mapread.CheckFloors(release.Floors, v.Census)
	}
	if err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	return nil
}

// readExport reads the export once, refusing it over the default document
// cap before hashing, checks it against its sidecar, then decodes the same
// bytes.
func readExport(in, sidecar string) (*mapread.Document, [32]byte, error) {
	lim := mapread.DefaultLimits()
	b, err := readAtMost(in, lim.MaxDocumentBytes)
	switch {
	case err != nil:
		return nil, [32]byte{}, fmt.Errorf("verify: %w", err)
	case int64(len(b)) > lim.MaxDocumentBytes:
		return nil, [32]byte{}, fmt.Errorf("verify: %s: %w: over %d bytes", in, mapread.ErrTooLarge, lim.MaxDocumentBytes)
	}
	side, err := readAtMost(sidecar, maxSidecarBytes)
	if err != nil {
		return nil, [32]byte{}, fmt.Errorf("verify: %w", err)
	}
	want, err := mapread.ParseSidecar(side)
	if err != nil {
		return nil, [32]byte{}, fmt.Errorf("verify: %s: %w", sidecar, err)
	}
	sum := sha256.Sum256(b)
	if sum != want {
		return nil, [32]byte{}, fmt.Errorf("verify: %s: %w: the export does not match its sidecar", sidecar, mapread.ErrChecksum)
	}
	doc, err := mapread.Decode(bytes.NewReader(b), lim)
	if err != nil {
		return nil, [32]byte{}, fmt.Errorf("verify: %s: %w", in, err)
	}
	return doc, sum, nil
}

// readAtMost reads path's first max+1 bytes, so a caller can tell a file
// over max from one at it.
func readAtMost(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, maxBytes+1))
}

func readDocument(path string) (*mapread.Document, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return mapread.Decode(f, mapread.DefaultLimits())
}

// readPrevious reads the latest release into a document mapread can
// compare, recording in v.Previous what it held. A missing path or file is
// no release; a release of another version or of the earlier shape is
// none to compare, so verify checks the census against the floors.
func readPrevious(path string, v *verdict) (*mapread.Document, error) {
	v.Previous = previousNone
	if path == "" {
		return nil, nil
	}
	doc, err := readDocument(path)
	_, other := errors.AsType[*mapread.VersionError](err)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case other:
		v.Previous = previousOther
		return nil, nil
	case errors.Is(err, mapread.ErrVersion):
		v.Previous = previousEarlier
		return nil, nil
	case err != nil:
		return nil, err
	}
	v.Previous = previousComparable
	return doc, nil
}
