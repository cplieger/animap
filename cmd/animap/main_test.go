package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/animap/internal/release"
	"github.com/cplieger/animap/mapread"
)

const (
	miniFixture    = "../../mapread/testdata/mini.json"
	earlierFixture = "../../mapread/testdata/earlier-shape.json"
)

var now = time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)

func fresh(t *testing.T) *mapread.Document {
	t.Helper()
	return freshOf(t, miniFixture)
}

// freshOf is the fixture at path, built a day before now.
func freshOf(t *testing.T, path string) *mapread.Document {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := mapread.Decode(f, mapread.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	doc.GeneratedAt = now.Add(-24 * time.Hour).Format(time.RFC3339)
	doc.Sources.AniDB.TitlesDump = now.Add(-48 * time.Hour).Format(time.DateOnly)
	return doc
}

// write writes doc as an export: animap.json and its sidecar beside it.
func write(t *testing.T, doc *mapread.Document) string {
	t.Helper()
	b, err := mapread.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	return writeExport(t, b)
}

func writeExport(t *testing.T, b []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "animap.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".sha256", mapread.Sidecar(sha256.Sum256(b)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// noFloors lets the mini fixture pass the guard with no comparable release.
func noFloors(t *testing.T) {
	t.Helper()
	saved := release.Floors
	release.Floors = mapread.Census{}
	t.Cleanup(func() { release.Floors = saved })
}

// verify runs verify, passing -sidecar <in>.sha256 when args name -in and
// no -sidecar.
func verify(t *testing.T, args ...string) (verdict, error) {
	t.Helper()
	if i := slices.Index(args, "-in"); i >= 0 && i+1 < len(args) && !slices.Contains(args, "-sidecar") {
		args = append(args, "-sidecar", args[i+1]+".sha256")
	}
	return verifyExactly(t, args...)
}

// verifyExactly runs verify with args as given, failing the test when a
// failed verify printed anything.
func verifyExactly(t *testing.T, args ...string) (verdict, error) {
	t.Helper()
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	err := run(append([]string{"verify"}, args...), &out, log, now)
	var v verdict
	if err == nil {
		if derr := json.Unmarshal(out.Bytes(), &v); derr != nil {
			t.Fatalf("verify printed %q: %v", out.String(), derr)
		}
	} else if out.Len() > 0 {
		t.Errorf("a failed verify printed %q", out.String())
	}
	return v, err
}

func TestVerifyPrintsTheVerdict(t *testing.T) {
	doc := fresh(t)
	in := write(t, doc)
	prevDoc := fresh(t)
	prevDoc.Anime[0].TVDBID = 4999
	prev := write(t, prevDoc)
	v, err := verify(t, "-in", in, "-previous", prev)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := mapread.ContentHash(doc)
	prevHash, _ := mapread.ContentHash(prevDoc)
	census := mapread.CensusOf(doc)
	if v.ContentHash != hash || v.PreviousHash != prevHash || !v.Changed || v.Previous != previousComparable {
		t.Errorf("hashes = %s, %s, changed %t, previous %s; want %s, %s, true, comparable", v.ContentHash, v.PreviousHash, v.Changed, v.Previous, hash, prevHash)
	}
	if v.Census != census || v.PreviousCensus == nil || *v.PreviousCensus != mapread.CensusOf(prevDoc) {
		t.Errorf("census = %+v, previous %+v; want %+v", v.Census, v.PreviousCensus, census)
	}
	if v.Revision != "mini" || v.TitlesDump != "2026-10-19" || v.GeneratedAt != "2026-10-20T12:00:00Z" || v.Notice != doc.Attribution.Notice || v.Stale != nil {
		t.Errorf("verdict = %+v, want the export's revision, dump date, build time and notice, and no stale reason", v)
	}
}

// A release whose rows equal the export's is unchanged, whatever its build
// time and sources.
func TestVerifyUnchanged(t *testing.T) {
	doc := fresh(t)
	prevDoc := fresh(t)
	prevDoc.GeneratedAt = "2026-10-01T00:00:00Z"
	prevDoc.Sources.Mapping.Revision = "older"
	v, err := verify(t, "-in", write(t, doc), "-previous", write(t, prevDoc))
	if err != nil {
		t.Fatal(err)
	}
	if v.Changed || v.ContentHash != v.PreviousHash || v.Previous != previousComparable {
		t.Errorf("verdict = %+v, want unchanged against a comparable release", v)
	}
}

func TestVerifyFreshness(t *testing.T) {
	noFloors(t)
	for name, tc := range map[string]struct {
		built, dump string
		stale       string
	}{
		"built at the bound":           {built: "2026-10-13T12:00:00Z", dump: "2026-10-19"},
		"built past the bound":         {built: "2026-10-13T11:59:59Z", dump: "2026-10-19", stale: "generated_at 2026-10-13T11:59:59Z"},
		"built at the bound lowercase": {built: "2026-10-13t12:00:00z", dump: "2026-10-19"},
		"dump at the bound":            {built: "2026-10-20T12:00:00Z", dump: "2026-09-29"},
		"dump past the bound":          {built: "2026-10-20T12:00:00Z", dump: "2026-09-28", stale: "sources.anidb.titles_dump 2026-09-28"},
	} {
		t.Run(name, func(t *testing.T) {
			doc := fresh(t)
			doc.GeneratedAt, doc.Sources.AniDB.TitlesDump = tc.built, tc.dump
			in := write(t, doc)
			_, err := verify(t, "-in", in)
			if tc.stale == "" {
				if err != nil {
					t.Errorf("verify = %v, want fresh", err)
				}
				return
			}
			if !errors.Is(err, errStale) || !strings.Contains(err.Error(), tc.stale) {
				t.Errorf("verify = %v, want errStale naming %s", err, tc.stale)
			}
			v, err := verify(t, "-in", in, "-accept-stale")
			if err != nil || len(v.Stale) != 1 || !strings.HasPrefix(v.Stale[0], tc.stale) {
				t.Errorf("with -accept-stale: %v, stale %q; want accepted, naming %s", err, v.Stale, tc.stale)
			}
		})
	}
}

// An export from the future is refused even with -accept-stale, since it
// would stay fresh past its age.
func TestVerifyRefusesAnExportFromTheFuture(t *testing.T) {
	prev := write(t, fresh(t))
	doc := fresh(t)
	for _, tc := range []struct {
		built time.Time
		says  string
	}{{now, ""}, {now.Add(time.Second), "is in the future"}} {
		doc.GeneratedAt = tc.built.Format(time.RFC3339)
		_, err := verify(t, "-in", write(t, doc), "-previous", prev, "-accept-stale")
		if (err == nil) != (tc.says == "") || err != nil && !strings.Contains(err.Error(), tc.says) {
			t.Errorf("verify of an export built at %s = %v, want an error saying %q", doc.GeneratedAt, err, tc.says)
		}
	}
}

func TestVerifyBothStaleReasons(t *testing.T) {
	noFloors(t)
	doc := fresh(t)
	doc.GeneratedAt, doc.Sources.AniDB.TitlesDump = "2026-10-01T00:00:00Z", "2026-09-01"
	v, err := verify(t, "-in", write(t, doc), "-accept-stale")
	if err != nil || len(v.Stale) != 2 {
		t.Errorf("verify = %v, stale %q; want both reasons", err, v.Stale)
	}
}

// With no release to compare, the census must meet the floors, which
// -accept-shrink does not lift.
func TestVerifyWithNoComparableRelease(t *testing.T) {
	earlier, err := os.ReadFile(earlierFixture)
	if err != nil {
		t.Fatal(err)
	}
	in := write(t, fresh(t))
	for name, tc := range map[string]struct {
		previous, want string
	}{
		"no path":       {"", previousNone},
		"earlier shape": {writeExport(t, earlier), previousEarlier},
		"other version": {writeExport(t, []byte(`{"version":4}`)), previousOther},
	} {
		t.Run(name, func(t *testing.T) {
			sum := sha256.Sum256(must(os.ReadFile(in)))
			args := []string{"-in", in, "-accept-shrink", "-approved-sha256", hex.EncodeToString(sum[:])}
			if tc.previous != "" {
				args = append(args, "-previous", tc.previous)
			}
			_, err := verify(t, args...)
			if se, ok := errors.AsType[*mapread.ShrinkError](err); !ok || !errors.Is(err, mapread.ErrShrunk) || !se.Floor {
				t.Errorf("verify on the floors = %v, want ErrShrunk under a floor", err)
			}
			noFloors(t)
			v, err := verify(t, args...)
			if err != nil || v.Previous != tc.want || v.PreviousHash != "" || v.PreviousCensus != nil || !v.Changed {
				t.Errorf("verify = %v, %+v; want previous %s, changed, with no previous hash or census", err, v, tc.want)
			}
		})
	}
}

// A change of the format's version, up or back, passes only with the checksum of exactly that file.
func TestVerifyChangesTheVersionOnlyWhenApproved(t *testing.T) {
	doc := fresh(t)
	var rows []mapread.SeriesOrders
	for i := range doc.Anime {
		for j := range doc.Anime[i].Episodes {
			if r := &doc.Anime[i].Episodes[j]; r.TVDB != nil {
				for k := range *r.TVDB {
					(*r.TVDB)[k].EpisodeIDs = nil // version 3 wants each record in its series' official order
				}
			}
		}
		for _, id := range doc.Anime[i].TVDBSeries() {
			rows = append(rows, mapread.SeriesOrders{Series: id, Dead: true})
		}
	}
	two := write(t, doc)
	slices.SortFunc(rows, func(a, b mapread.SeriesOrders) int { return a.Series - b.Series })
	doc.Version, doc.TVDB = 3, slices.CompactFunc(rows, func(a, b mapread.SeriesOrders) bool { return a.Series == b.Series })
	// Version 2 cannot state a place on TMDB TV, so the way back drops them all.
	placed := &doc.Anime[slices.IndexFunc(doc.Anime, func(a mapread.Anime) bool { return len(a.Episodes) > 0 })]
	ids := make([]int, placed.Episodes[0].End-placed.Episodes[0].Start+1)
	for i := range ids {
		ids[i] = 50001 + i
	}
	placed.TMDBTVID, placed.Episodes[0].TMDBTV = 800, &[]mapread.TMDBTarget{{Season: 1, Episode: 1, EpisodeIDs: ids}}
	three := write(t, doc)
	unknown := writeExport(t, []byte(`{"version":4}`))
	earlier := writeExport(t, must(os.ReadFile(earlierFixture)))
	noFloors(t)
	for name, tc := range map[string]struct{ in, previous string }{
		"up": {three, two}, "back": {two, three}, "from one it cannot read": {three, unknown}, "from the earlier shape": {three, earlier},
	} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(b)
			args := []string{"-in", tc.in, "-previous", tc.previous}
			if _, err := verify(t, args...); !errors.Is(err, errVersion) {
				t.Errorf("verify not approved = %v, want errVersion", err)
			}
			v, err := verify(t, append(slices.Clone(args), "-approved-sha256", hex.EncodeToString(sum[:]))...)
			if err != nil || !v.VersionChanged {
				t.Errorf("verify approved = %+v, %v; want the change let through", v, err)
			}
		})
	}
	t.Run("the same version needs none", func(t *testing.T) {
		if v, err := verify(t, "-in", three, "-previous", three); err != nil || v.VersionChanged || v.Version != 3 {
			t.Errorf("verify = %+v, %v; want version 3 unchanged", v, err)
		}
	})
	t.Run("version 3 alone has a floor for TMDB TV", func(t *testing.T) {
		noFloors(t)
		release.Floors.EpisodesOnTMDBTV = 1 << 20
		if _, err := verify(t, "-in", two); err != nil {
			t.Errorf("verify of version 2 = %v, want no floor for what it cannot state", err)
		}
		sum := sha256.Sum256(must(os.ReadFile(three)))
		up := []string{"-in", three, "-previous", two, "-approved-sha256", hex.EncodeToString(sum[:])}
		for name, args := range map[string][]string{"with no release": up[:2], "after version 2": up} {
			if _, err := verify(t, args...); !errors.Is(err, mapread.ErrShrunk) {
				t.Errorf("verify of version 3 %s = %v, want ErrShrunk", name, err)
			}
		}
		release.Floors.EpisodesOnTMDBTV = len(ids)
		if _, err := verify(t, up...); err != nil {
			t.Errorf("verify of version 3 on its floor = %v", err)
		}
	})
	for _, wrong := range []string{strings.Repeat("a", 64), "x"} {
		for name, previous := range map[string]string{"another version": two, "the same version": three} {
			if _, err := verify(t, "-in", three, "-previous", previous, "-approved-sha256", wrong); !errors.Is(err, errApproval) {
				t.Errorf("verify after %s, approved with %q = %v, want errApproval", name, wrong, err)
			}
		}
	}
}

func TestVerifyShrinkGuard(t *testing.T) {
	prevDoc := fresh(t)
	prev := write(t, prevDoc)
	doc := fresh(t)
	doc.Entries = slices.Delete(doc.Entries, 0, 2)
	in := write(t, doc)
	_, err := verify(t, "-in", in, "-previous", prev)
	if se, ok := errors.AsType[*mapread.ShrinkError](err); !ok || !errors.Is(err, mapread.ErrShrunk) || se.Population != "entries" || se.Floor || se.Extinct {
		t.Fatalf("verify on a shrink = %v, want ErrShrunk naming entries", err)
	}
	was, now := mapread.CensusOf(prevDoc), mapread.CensusOf(doc)
	if all := fmt.Sprintf("from %+v to %+v", was, now); now.EntriesWithParts >= was.EntriesWithParts || !strings.Contains(err.Error(), all) {
		t.Errorf("verify on a shrink of several counts = %v, want every count: %s", err, all)
	}
	if v, err := verify(t, "-in", in, "-previous", prev, "-accept-shrink"); err != nil || !v.Shrunk {
		t.Errorf("verify on a shrink with -accept-shrink = %v, shrunk %t; want accepted as shrunk", err, v.Shrunk)
	}
	if v, err := verify(t, "-in", prev, "-previous", prev, "-accept-shrink"); err != nil || v.Shrunk {
		t.Errorf("verify with nothing shrunk and -accept-shrink = %v, shrunk %t; want accepted as not shrunk", err, v.Shrunk)
	}
}

// A population the latest release held never falls to 0, even with
// -accept-shrink.
func TestVerifyExtinctionRefusedEvenWithTheOverride(t *testing.T) {
	prev := write(t, fresh(t))
	doc := fresh(t)
	for i := range doc.Anime {
		a := &doc.Anime[i]
		// A run that states only movies would state nothing without them.
		a.Episodes = slices.DeleteFunc(a.Episodes, func(r mapread.Run) bool {
			return len(r.TMDBMovies) > 0 && r.TVDB == nil && len(r.AniDBEpisodeIDs) == 0
		})
		for j := range a.Episodes {
			a.Episodes[j].TMDBMovies = nil
		}
	}
	in := write(t, doc)
	for _, args := range [][]string{{"-in", in, "-previous", prev}, {"-in", in, "-previous", prev, "-accept-shrink"}} {
		_, err := verify(t, args...)
		if se, ok := errors.AsType[*mapread.ShrinkError](err); !ok || !errors.Is(err, mapread.ErrShrunk) || se.Population != "episodes_with_movies" || !se.Extinct || se.Now != 0 {
			t.Errorf("verify %q = %v, want ErrShrunk: episodes_with_movies extinct", args, err)
		}
	}
}

func TestVerifyRefuses(t *testing.T) {
	broken := writeExport(t, []byte(`{"version":2,"generated_at":`))
	earlier, err := os.ReadFile(earlierFixture)
	if err != nil {
		t.Fatal(err)
	}
	in := write(t, fresh(t))
	plain, err := mapread.Encode(fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	with := func(old, new string) []string {
		if !bytes.Contains(plain, []byte(old)) {
			t.Fatalf("Setup: the export lacks %s", old)
		}
		return []string{"-in", writeExport(t, bytes.Replace(plain, []byte(old), []byte(new), 1))}
	}
	unmatched := writeExport(t, plain)
	if err := os.WriteFile(unmatched+".sha256", mapread.Sidecar(sha256.Sum256([]byte("other"))), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		want error
		args []string
	}{
		"a top-level member the format lacks":     {errForeign, with(`{"version":2,`, `{"version":2,"private":1,`)},
		"a row's member the format lacks":         {errForeign, with(`{"anidb_id":`, `{"private":"x","anidb_id":`)},
		"a space":                                 {errForeign, with(`{"version":2,`, `{"version":2, `)},
		"a missing previous release":              {os.ErrNotExist, []string{"-in", in, "-previous", filepath.Join(t.TempDir(), "absent.json")}},
		"a previous release with another sidecar": {mapread.ErrChecksum, []string{"-in", in, "-previous", unmatched}},
		"an export in the earlier shape":          {mapread.ErrVersion, []string{"-in", writeExport(t, earlier)}},
		"a missing export":                        {os.ErrNotExist, []string{"-in", filepath.Join(t.TempDir(), "absent.json")}},
		"an export that does not decode":          {nil, []string{"-in", broken}},
		"an unreadable previous release":          {nil, []string{"-in", in, "-previous", broken}},
		"no command":                              {errUsage, nil},
		"no -in":                                  {errUsage, []string{}},
		"an argument":                             {errUsage, []string{"-in", in, "extra"}},
		"an unknown flag":                         {errUsage, []string{"-in", in, "-build"}},
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			if tc.args == nil {
				err = run(nil, io.Discard, slog.Default(), now)
			} else {
				_, err = verify(t, tc.args...)
			}
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("verify = %v, want %v", err, tc.want)
			}
		})
	}
	if err := run([]string{"build"}, io.Discard, slog.Default(), now); !errors.Is(err, errUsage) {
		t.Errorf("an unknown command = %v, want errUsage", err)
	}
}

func TestVerifyChecksTheSidecar(t *testing.T) {
	noFloors(t)
	b, err := mapread.Encode(fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	in := writeExport(t, b)
	line := fmt.Sprintf("%x  animap.json", sha256.Sum256(b))
	for name, tc := range map[string]struct {
		want    error
		sidecar string
	}{
		"the export's line":   {nil, line + "\n"},
		"no final newline":    {nil, line},
		"another file's line": {mapread.ErrChecksum, string(mapread.Sidecar(sha256.Sum256([]byte("other"))))},
		"binary mode":         {mapread.ErrChecksum, strings.Replace(line, "  ", " *", 1) + "\n"},
		"two lines":           {mapread.ErrChecksum, line + "\n" + line + "\n"},
		"CRLF":                {mapread.ErrChecksum, line + "\r\n"},
		"upper case":          {mapread.ErrChecksum, strings.ToUpper(line[:64]) + line[64:] + "\n"},
		"no file name":        {mapread.ErrChecksum, line[:64] + "\n"},
		"empty":               {mapread.ErrChecksum, ""},
		"over 1 KiB":          {mapread.ErrChecksum, line + "\n" + strings.Repeat(" ", 1<<10)},
	} {
		t.Run(name, func(t *testing.T) {
			sidecar := filepath.Join(t.TempDir(), "animap.json.sha256")
			if err := os.WriteFile(sidecar, []byte(tc.sidecar), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := verify(t, "-in", in, "-sidecar", sidecar)
			if tc.want == nil {
				if err != nil {
					t.Errorf("verify = %v, want accepted", err)
				}
				return
			}
			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), sidecar) {
				t.Errorf("verify = %v, want %v naming %s", err, tc.want, sidecar)
			}
		})
	}
	if _, err := verify(t, "-in", in, "-sidecar", filepath.Join(t.TempDir(), "absent.sha256")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("verify with a missing sidecar = %v, want os.ErrNotExist", err)
	}
	if _, err := verifyExactly(t, "-in", in); !errors.Is(err, errUsage) {
		t.Errorf("verify with no -sidecar = %v, want errUsage", err)
	}
}

// An export over mapread's document cap is refused before its sidecar is
// read or its bytes hashed.
func TestVerifyRefusesAnExportOverTheCap(t *testing.T) {
	in := filepath.Join(t.TempDir(), "animap.json")
	if err := os.WriteFile(in, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(in, mapread.DefaultLimits().MaxDocumentBytes+1); err != nil {
		t.Fatal(err)
	}
	_, err := verify(t, "-in", in, "-sidecar", filepath.Join(t.TempDir(), "absent.sha256"))
	if !errors.Is(err, mapread.ErrTooLarge) || !strings.Contains(err.Error(), in) {
		t.Errorf("verify = %v, want ErrTooLarge naming %s", err, in)
	}
}

func TestVerifyWritesTheReleaseSidecar(t *testing.T) {
	noFloors(t)
	b, err := mapread.Encode(fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	in := writeExport(t, b)
	sum := sha256.Sum256(b)
	// The export's sidecar without its final newline: the release's is
	// still the canonical line.
	if err := os.WriteFile(in+".sha256", mapread.Sidecar(sum)[:len(mapread.Sidecar(sum))-1], 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "release.sha256")
	if _, err := verify(t, "-in", in, "-write-sidecar", out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%x  animap.json\n", sum); string(got) != want || !bytes.Equal(got, mapread.Sidecar(sum)) {
		t.Errorf("the written sidecar = %q, want %q", got, want)
	}

	if _, err := verify(t, "-in", in, "-write-sidecar", filepath.Join(t.TempDir(), "absent", "release.sha256")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("verify writing into a missing directory = %v, want os.ErrNotExist", err)
	}
}

// A refused verify writes no sidecar.
func TestVerifyRefusedWritesNoSidecar(t *testing.T) {
	stale := fresh(t)
	stale.GeneratedAt = "2026-10-01T00:00:00Z"
	shrunk := fresh(t)
	shrunk.Entries = slices.Delete(shrunk.Entries, 0, 2)
	prev := write(t, fresh(t))
	in := write(t, fresh(t))
	badSidecar := filepath.Join(t.TempDir(), "bad.sha256")
	if err := os.WriteFile(badSidecar, mapread.Sidecar(sha256.Sum256([]byte("other"))), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"stale":           {"-in", write(t, stale), "-previous", prev},
		"shrunk":          {"-in", write(t, shrunk), "-previous", prev},
		"a wrong sidecar": {"-in", in, "-sidecar", badSidecar, "-previous", prev},
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "release.sha256")
			if _, err := verify(t, append(args, "-write-sidecar", out)...); err == nil {
				t.Fatal("verify passed, want refused")
			}
			if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a refused verify left %s: %v", out, err)
			}
		})
	}
}
