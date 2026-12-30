// Command animap verifies a mapping export before it is published as a
// release of animap.json.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/cplieger/go/core/slogx"
)

const usage = `usage: animap verify -in file -sidecar file [-previous file] [-write-sidecar file]
                      [-accept-shrink] [-accept-stale] [-approved-sha256 hex]

commands:
  verify  check a mapping export against its sidecar, decode it, check that
          it holds nothing else, check its census against the latest release
          and its freshness, write the release's sidecar, and print what the
          release notes carry
`

// maxSidecarBytes bounds the sidecar read; a sidecar is one 78-byte line.
const maxSidecarBytes = 1 << 10

var (
	// errUsage marks a bad invocation (exit 2) rather than a failed run (exit 1).
	errUsage = errors.New("usage")
	errStale = errors.New("verify: the export is stale")
	// errVersion keeps every reader on the version it knows until a person
	// has approved exactly this file.
	errVersion = errors.New("the export is in another version of the format than the latest release: -approved-sha256 with its checksum lets it through")
	// errApproval stops a run that would publish another file than the approved one.
	errApproval = errors.New("the export is not the file -approved-sha256 names")
	// errForeign keeps a member mapread would skip, such as a private one,
	// out of a release.
	errForeign = errors.New("the export is not the bytes mapread writes for it, so it may hold something the format does not define")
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
	Version        int             `json:"version"`
	Changed        bool            `json:"changed"`
	// VersionChanged: only -approved-sha256 let the version pass.
	VersionChanged bool `json:"version_changed,omitempty"`
	// Shrunk: only -accept-shrink let the census pass.
	Shrunk bool `json:"shrunk,omitempty"`
}

func runVerify(args []string, stdout io.Writer, log *slog.Logger, now time.Time) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	in := fs.String("in", "", "the export's animap.json")
	sidecar := fs.String("sidecar", "", "the export's animap.json.sha256")
	writeSidecar := fs.String("write-sidecar", "", "write the release's animap.json.sha256 here once the export passes")
	prevPath := fs.String("previous", "", "the latest release's animap.json, its animap.json.sha256 beside it (none: hold the census to the floors)")
	acceptShrink := fs.Bool("accept-shrink", false, "accept a population under "+strconv.Itoa(mapread.KeepPercent)+" % of the latest release, never one at 0")
	acceptStale := fs.Bool("accept-stale", false, "accept an export older than the freshness bounds")
	approved := fs.String("approved-sha256", "", "the sha256 of an export approved to change the format's version")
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
	v.Version = doc.Version
	if err := compare(*prevPath, *acceptShrink, approval{*approved, hex.EncodeToString(sum[:])}, &v); err != nil {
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
// version, unless the export is approved, and its census against it: against
// the floors when there is none to compare, and for the count only version 3
// states, when the latest release is of version 2.
func compare(prevPath string, acceptShrink bool, ok approval, v *verdict) error {
	prev, err := readPrevious(prevPath, v)
	if err != nil {
		return fmt.Errorf("verify: the latest release: %w", err)
	}
	if verr := checkVersion(prev, ok, v); verr != nil {
		return verr
	}
	if prev != nil {
		pp := statable(mapread.CensusOf(prev), v.Version)
		v.PreviousCensus = &pp
		if v.PreviousHash, err = mapread.ContentHash(prev); err != nil {
			return err
		}
	}
	v.Changed = v.ContentHash != v.PreviousHash
	if v.PreviousCensus != nil {
		v.Shrunk = acceptShrink && v.Census.CheckShrink(*v.PreviousCensus, false) != nil
		if err = v.Census.CheckShrink(*v.PreviousCensus, acceptShrink); err != nil {
			// err names the first count alone, and counts fall together.
			err = fmt.Errorf("%w; from %+v to %+v", err, *v.PreviousCensus, v.Census)
		} else if prev.Version < 3 && v.Version >= 3 {
			// The previous release says nothing of TMDB TV to compare with.
			err = v.Census.CheckFloors(mapread.Census{EpisodesOnTMDBTV: release.Floors.EpisodesOnTMDBTV})
		}
	} else {
		if err = v.Census.CheckFloors(statable(release.Floors, v.Version)); err != nil {
			err = fmt.Errorf("%w; the export holds %+v", err, v.Census)
		}
	}
	if err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	return nil
}

// statable is c, what an export of version is compared with, without the count that version cannot state.
func statable(c mapread.Census, version int) mapread.Census {
	if version < 3 {
		c.EpisodesOnTMDBTV = 0
	}
	return c
}

// approval is the sha256 a person approved, "" for none, and the export's own.
type approval struct{ given, export string }

// checkVersion refuses an export in another version than prev, the latest
// release, unless it is approved, and an approval of another file always.
func checkVersion(prev *mapread.Document, ok approval, v *verdict) error {
	if ok.given != "" && ok.given != ok.export {
		return fmt.Errorf("verify: %w", errApproval)
	}
	v.VersionChanged = v.Previous == previousOther || v.Previous == previousEarlier && v.Version != 2 || prev != nil && prev.Version != v.Version
	if v.VersionChanged && ok.given == "" {
		return fmt.Errorf("verify: %w", errVersion)
	}
	return nil
}

// readExport reads the export with readChecked and refuses it unless its
// bytes are the ones mapread writes for the document it read.
func readExport(in, sidecar string) (*mapread.Document, [32]byte, error) {
	doc, b, err := readChecked(in, sidecar)
	if err != nil {
		return nil, [32]byte{}, fmt.Errorf("verify: %w", err)
	}
	canonical, err := mapread.Encode(doc)
	if err != nil {
		return nil, [32]byte{}, fmt.Errorf("verify: %s: %w", in, err)
	}
	if !bytes.Equal(canonical, b) {
		return nil, [32]byte{}, fmt.Errorf("verify: %s: %w: they differ from byte %d", in, errForeign, differ(canonical, b))
	}
	return doc, sha256.Sum256(b), nil
}

// differ is the index of the first byte in which a and b differ.
func differ(a, b []byte) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// readChecked reads the file at in once, refusing it over the default
// document cap before hashing, checks it against its sidecar, then decodes
// the same bytes, which it returns.
func readChecked(in, sidecar string) (*mapread.Document, []byte, error) {
	lim := mapread.DefaultLimits()
	b, err := readAtMost(in, lim.MaxDocumentBytes)
	switch {
	case err != nil:
		return nil, nil, err
	case int64(len(b)) > lim.MaxDocumentBytes:
		return nil, nil, fmt.Errorf("%s: %w: over %d bytes", in, mapread.ErrTooLarge, lim.MaxDocumentBytes)
	}
	side, err := readAtMost(sidecar, maxSidecarBytes)
	if err != nil {
		return nil, nil, err
	}
	want, err := mapread.ParseSidecar(side)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", sidecar, err)
	}
	if sha256.Sum256(b) != want {
		return nil, nil, fmt.Errorf("%s: %w: %s does not match it", sidecar, mapread.ErrChecksum, in)
	}
	doc, err := mapread.Decode(bytes.NewReader(b), lim)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", in, err)
	}
	return doc, b, nil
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

// readPrevious reads the latest release into a document mapread can
// compare, recording in v.Previous what it held. No path is no release, and
// a release of another version or of the earlier shape is none to compare,
// so verify checks the census against the floors.
func readPrevious(path string, v *verdict) (*mapread.Document, error) {
	v.Previous = previousNone
	if path == "" {
		return nil, nil
	}
	doc, _, err := readChecked(path, path+".sha256")
	_, other := errors.AsType[*mapread.VersionError](err)
	switch {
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
