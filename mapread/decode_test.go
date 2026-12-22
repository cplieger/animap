package mapread

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
)

func TestDecodeRoundTrip(t *testing.T) {
	body := encodeSample(t)
	doc, err := Decode(strings.NewReader(body), DefaultLimits())
	if err != nil {
		t.Fatalf("Decode(sample) = %v", err)
	}
	if !reflect.DeepEqual(doc, sample()) {
		t.Errorf("Decode(Encode(sample)) = %+v, want %+v", doc, sample())
	}
	for _, path := range goldens {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := Decode(bytes.NewReader(b), DefaultLimits())
		if err != nil {
			t.Errorf("Decode(%s) = %v", path, err)
			continue
		}
		if again, err := Encode(doc); err != nil || !bytes.Equal(again, b) {
			t.Errorf("%s does not re-encode as written (%v)", path, err)
		}
	}
}

func TestEncodeIsCanonical(t *testing.T) {
	b, err := Encode(sample())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte(`{"version":2,"generated_at":`)) || bytes.HasSuffix(b, []byte("\n")) {
		t.Errorf("encoding = %.40s…, want version first and no trailing newline", b)
	}
	doc := sample()
	doc.Sources.Mapping.Revision = "a<b>&c"
	if b, _ := Encode(doc); !bytes.Contains(b, []byte(`"a<b>&c"`)) {
		t.Errorf("Encode escaped HTML characters: %s", b)
	}
}

// special4 is the sample's run of AniDB 1 special 4, on another series.
const special4 = `{"kind":"special","start":4,"end":4,"anidb_episode_ids":[204],"tvdb":[{"series":11,"season":0,"episode":1,"episode_ids":[7101]}]}`

// Each refusal is one rule of the format; the sentinel says which class.
func TestDecodeRefuses(t *testing.T) {
	good := encodeSample(t)
	const (
		tail = `"end":4}]}]}`
		film = `"anidb_episode_ids":[900],"tmdb_movies":[30,31]}`
	)
	for _, tc := range []struct {
		name, old, new string
		want           error
	}{
		{"version 1", `"version":2`, `"version":1`, ErrVersion},
		{"version 4", `"version":2`, `"version":4`, ErrVersion},
		{"version not first", `{"version":2,"generated_at":"2026-10-05T00:00:00Z",`, `{"generated_at":"2026-10-05T00:00:00Z","version":2,`, ErrNotDocument},
		{"a member before version", `{"version":2,`, `{"x":3,"version":2,`, ErrNotDocument},
		{"an integer member in version's place", `{"version":2,`, `{"x":3,`, ErrNotDocument},
		{"version a string", `"version":2`, `"version":"2"`, ErrNotDocument},
		{"version null", `"version":2`, `"version":null`, ErrNotDocument},
		{"version the smallest int", `"version":2`, `"version":` + strconv.Itoa(math.MinInt), ErrVersion},
		{"version past the int range", `"version":2`, `"version":99999999999999999999`, ErrNotDocument},
		{"version written with a fraction", `"version":2`, `"version":2.0`, ErrNotDocument},
		{"a repeated version", tail, tail[:len(tail)-1] + `,"version":2}`, ErrNotDocument},
		{"a case-folded repeated version", tail, tail[:len(tail)-1] + `,"Version":3}`, ErrNotDocument},
		{"a case-folded repeated table", tail, tail[:len(tail)-1] + `,"ANIME":[]}`, ErrNotDocument},
		{"a case-folded repeated generated_at", tail, tail[:len(tail)-1] + `,"Generated_At":"x"}`, ErrNotDocument},
		{"an unknown member repeated case-folded", `{"version":2,`, `{"version":2,"future":1,"FUTURE":2,`, ErrNotDocument},
		{"generated_at not a time", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"not-a-time"`, ErrInvalid},
		{"generated_at not in UTC", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05T02:00:00+02:00"`, ErrInvalid},
		{"generated_at a date only", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05"`, ErrInvalid},
		{"generated_at at an unknown offset", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05T00:00:00-00:00"`, ErrInvalid},
		{"generated_at a leap second before 23:59", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-12-31T22:59:60Z"`, ErrInvalid},
		{"generated_at on a day the month lacks", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-02-29T00:00:00Z"`, ErrInvalid},
		{"generated_at with a signed hour", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05T+1:00:00Z"`, ErrInvalid},
		{"generated_at hour 24", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05T24:00:00Z"`, ErrInvalid},
		{"a table missing", `,"entries":[`, `,"rows":[`, ErrNotDocument},
		{"tables out of order", `"anime":[`, `"animex":[`, ErrNotDocument},
		{"a repeated member", `"attribution":{`, `"anime":[],"attribution":{`, ErrNotDocument},
		{"a table null", `"entries":[{"anilist_id":1`, `"entries":null,"x":[{"anilist_id":1`, ErrNotDocument},
		{"trailing data", tail, tail + ` {}`, ErrNotDocument},
		{"sources.mapping.revision empty", `"revision":"r"`, `"revision":""`, ErrInvalid},
		{"sources.mapping.revision of 101 bytes", `"revision":"r"`, `"revision":"` + strings.Repeat("r", 101) + `"`, ErrInvalid},
		{"sources.mapping.revision null", `"revision":"r"`, `"revision":null`, ErrInvalid},
		{"sources.mapping without revision", `"mapping":{"revision":"r"}`, `"mapping":{}`, ErrInvalid},
		{"sources.anidb.titles_dump malformed", `"titles_dump":"2026-10-04"`, `"titles_dump":"2026-10-4"`, ErrInvalid},
		{"sources.anidb.titles_dump a time", `"titles_dump":"2026-10-04"`, `"titles_dump":"2026-10-04T00:00:00Z"`, ErrInvalid},
		{"sources.anidb.titles_dump impossible", `"titles_dump":"2026-10-04"`, `"titles_dump":"2026-02-30"`, ErrInvalid},
		{"a missing source", `"mapping":{"revision":"r"},`, ``, ErrInvalid},
		{"anime out of order", `{"anidb_id":2,`, `{"anidb_id":1,`, ErrInvalid},
		{"a run past last", `"last":{"regular":2}`, `"last":{"regular":1}`, ErrInvalid},
		{"a run with no last", `"last":{"regular":2},`, ``, ErrInvalid},
		{"runs out of order", `{"kind":"special","start":1,"end":1,`, `{"kind":"special","start":3,"end":3,`, ErrInvalid},
		{"kinds out of order", `{"kind":"other","start":1`, `{"kind":"regular","start":1`, ErrInvalid},
		{"overlapping runs", `{"kind":"regular","start":3,"end":3`, `{"kind":"regular","start":2,"end":3`, ErrInvalid},
		{"start after end", `"start":3,"end":3`, `"start":3,"end":2`, ErrInvalid},
		{"an unknown kind", `"kind":"other"`, `"kind":"trailer"`, ErrInvalid},
		{"an unlisted run landing nowhere", `{"kind":"other","start":1,"end":1,"tvdb":[{"season":0,"episode":5}]}`, `{"kind":"other","start":1,"end":1,"tvdb":[]}`, ErrInvalid},
		{"an unlisted run with no landing on a row with no tvdb_id", `{"kind":"regular","start":1,"end":1,` + film, `{"kind":"regular","start":1,"end":1}`, ErrInvalid},
		{"fewer ids than episodes", `"anidb_episode_ids":[101,102]`, `"anidb_episode_ids":[101]`, ErrInvalid},
		{"more ids than episodes", `"anidb_episode_ids":[101,102]`, `"anidb_episode_ids":[101,102,103]`, ErrInvalid},
		{"an id of 0", `"anidb_episode_ids":[101,102]`, `"anidb_episode_ids":[101,0]`, ErrInvalid},
		{"an empty id list", `"anidb_episode_ids":[105]`, `"anidb_episode_ids":[]`, ErrInvalid},
		{"ids as strings", `"anidb_episode_ids":[105]`, `"anidb_episode_ids":["105"]`, ErrInvalid},
		{"ids on a row without AniDB's list", `,"episodes_listed":true`, ``, ErrInvalid},
		{"episodes_listed false", `"episodes_listed":true`, `"episodes_listed":false`, ErrInvalid},
		{"a run past last that states tvdb", `"anidb_episode_ids":[105]}`, `"anidb_episode_ids":[105],"tvdb":[]}`, ErrInvalid},
		{"a run past last that states tmdb_movies", `"anidb_episode_ids":[105]}`, `"anidb_episode_ids":[105],"tmdb_movies":[1]}`, ErrInvalid},
		{"a listed special past last", `{"kind":"regular","start":1,"end":1,"anidb_episode_ids":[900]`, `{"kind":"special","start":1,"end":1,"anidb_episode_ids":[900]`, ErrInvalid},
		{"targets out of order", `{"season":1,"episode":3},{"season":1,"episode":4}`, `{"season":1,"episode":4},{"season":1,"episode":3}`, ErrInvalid},
		{"a repeated target", `{"season":1,"episode":3},{"season":1,"episode":4}`, `{"season":1,"episode":3},{"season":1,"episode":3,"default":true}`, ErrInvalid},
		{"targets out of order across series", `"episode_ids":[7101]}]}`, `"episode_ids":[7101]},{"season":0,"episode":2}]}`, ErrInvalid},
		{"the same series, season and episode twice", `"tvdb":[{"series":11,"season":0,"episode":1,`, `"tvdb":[{"series":11,"season":0,"episode":1,"default":true},{"series":11,"season":0,"episode":1,`, ErrInvalid},
		{"a target's series 0", `{"series":11,`, `{"series":0,`, ErrInvalid},
		{"a target's series the row's tvdb_id", `{"series":11,`, `{"series":10,`, ErrInvalid},
		{"a target's series a string", `{"series":11,`, `{"series":"11",`, ErrInvalid},
		{"tvdb [] on a row with no tvdb_id", film, `"anidb_episode_ids":[900],"tvdb":[],"tmdb_movies":[30,31]}`, ErrInvalid},
		{"a target without series on a row with no tvdb_id", film, `"anidb_episode_ids":[900],"tvdb":[{"season":1,"episode":1},{"series":12,"season":1,"episode":2}],"tmdb_movies":[30,31]}`, ErrInvalid},
		{"episode 0", `{"season":1,"episode":3}`, `{"season":1,"episode":0}`, ErrInvalid},
		{"a target without season", `{"season":1,"episode":3}`, `{"episode":3}`, ErrInvalid},
		{"a target without episode", `{"season":1,"episode":3}`, `{"season":1}`, ErrInvalid},
		{"season -1", `{"season":1,"episode":3}`, `{"season":-1,"episode":3}`, ErrInvalid},
		{"default false", `{"season":2,"episode":1,"default":true}`, `{"season":2,"episode":1,"default":false}`, ErrInvalid},
		{"fewer TVDB episode ids than episodes", `"episode_ids":[7001,7002]`, `"episode_ids":[7001]`, ErrInvalid},
		{"more TVDB episode ids than episodes", `"episode_ids":[7001,7002]`, `"episode_ids":[7001,7002,7003]`, ErrInvalid},
		{"no TVDB episode id", `"episode_ids":[7005]`, `"episode_ids":[]`, ErrInvalid},
		{"a TVDB episode id of 0", `"episode_ids":[7001,7002]`, `"episode_ids":[7001,0]`, ErrInvalid},
		{"a negative TVDB episode id", `"episode_ids":[7001,7002]`, `"episode_ids":[-7001,7002]`, ErrInvalid},
		{"TVDB episode ids as strings", `"episode_ids":[7005]`, `"episode_ids":["7005"]`, ErrInvalid},
		{"TVDB episode ids null", `"episode_ids":[7005]`, `"episode_ids":null`, ErrInvalid},
		{"one TVDB episode with two ids", `"tvdb":[{"season":0,"episode":5}]`, `"tvdb":[{"season":0,"episode":5,"episode_ids":[7006]}]`, ErrInvalid},
		{"one TVDB episode id on two TVDB episodes", `{"season":1,"episode":3}`, `{"season":1,"episode":3,"episode_ids":[7002]}`, ErrInvalid},
		{"one TVDB episode id on two rows' episodes", `"tvdb":[{"season":2,"episode":1,"default":true}]`, `"tvdb":[{"season":2,"episode":1,"episode_ids":[7001,7010],"default":true}]`, ErrInvalid},
		{"a row with only its id", `{"anidb_id":4,"type":"OVA"}`, `{"anidb_id":4}`, ErrInvalid},
		{"a row with no anidb_id", `"anime":[{"anidb_id":1,`, `"anime":[{"type":"OVA","mal_ids":[9]},{"anidb_id":1,`, ErrInvalid},
		{"tvdb_id 0", `"tvdb_id":10,"mal_ids"`, `"tvdb_id":0,"mal_ids"`, ErrInvalid},
		{"tmdb_movies empty", `"tmdb_movies":[30,31]`, `"tmdb_movies":[]`, ErrInvalid},
		{"tmdb_movies unsorted", `"tmdb_movies":[30,31]`, `"tmdb_movies":[31,30]`, ErrInvalid},
		{"tmdb_movies repeated", `"tmdb_movies":[30,31]`, `"tmdb_movies":[30,30]`, ErrInvalid},
		{"tmdb_movies with 0", `"tmdb_movies":[30,31]`, `"tmdb_movies":[0,31]`, ErrInvalid},
		{"mal_ids empty", `"mal_ids":[3]`, `"mal_ids":[]`, ErrInvalid},
		{"mal_ids unsorted", `"mal_ids":[3]`, `"mal_ids":[3,2]`, ErrInvalid},
		{"mal_ids repeated", `"mal_ids":[3]`, `"mal_ids":[3,3]`, ErrInvalid},
		{"mal_ids with 0", `"mal_ids":[3]`, `"mal_ids":[0]`, ErrInvalid},
		{"an unknown type", `"type":"OVA"}`, `"type":"TV\n@x"}`, ErrInvalid},
		{"an empty type", `"type":"OVA"}`, `"type":""}`, ErrInvalid},
		{"entries out of AniList order", `{"anilist_id":2,`, `{"anilist_id":1,`, ErrInvalid},
		{"an entry with no anilist_id", `{"anilist_id":1,"type":"TV",`, `{"type":"TV",`, ErrInvalid},
		{"anilist_id 0", `{"anilist_id":3,`, `{"anilist_id":0,`, ErrInvalid},
		{"ids not ascending", `"anidb":[1,2]`, `"anidb":[2,1]`, ErrInvalid},
		{"empty ids", `"ids":{"anidb":[1,2]}`, `"ids":{}`, ErrInvalid},
		{"empty ids.mal", `"ids":{"mal":[3]}`, `"ids":{"mal":[]}`, ErrInvalid},
		{"ids.mal with 0", `"ids":{"mal":[3]}`, `"ids":{"mal":[0]}`, ErrInvalid},
		{"ids.anidb with 0", `"anidb":[1,2]`, `"anidb":[0,2]`, ErrInvalid},
		{"a part naming no row", `{"anidb_id":3,"kind":"regular"}`, `{"anidb_id":7,"kind":"regular"}`, ErrInvalid},
		{"a part past last", `"kind":"special","start":1,"end":2}`, `"kind":"special","start":1,"end":5}`, ErrInvalid},
		{"a part with only a start", `"kind":"special","start":1,"end":2}`, `"kind":"special","start":1}`, ErrInvalid},
		{"a combined special", `"kind":"regular","combined":true`, `"kind":"special","combined":true`, ErrInvalid},
		{"a combined range", `"kind":"regular","combined":true`, `"kind":"regular","start":1,"end":1,"combined":true`, ErrInvalid},
		{"empty parts", `,"parts":[{"anidb_id":3,"kind":"regular"}]`, `,"parts":[]`, ErrInvalid},
		{"a null member", `"type":"MOVIE",`, `"type":null,`, ErrInvalid},
		{"a wrong JSON type", `"anidb_id":3,`, `"anidb_id":"3",`, ErrInvalid},
		{"a fractional number", `"anidb_id":3,`, `"anidb_id":3.5,`, ErrInvalid},
		{"an integer written with a fraction", `"anidb_id":3,`, `"anidb_id":3.0,`, ErrInvalid},
		{"an integer written with an exponent", `"anidb_id":3,`, `"anidb_id":3e0,`, ErrInvalid},
		{"an id the smallest int", `"anidb_id":3,`, `"anidb_id":` + strconv.Itoa(math.MinInt) + `,`, ErrInvalid},
		{"an id past the int range", `"anidb_id":3,`, `"anidb_id":99999999999999999999,`, ErrInvalid},
		{"a repeated key", `{"anidb_id":4,"type":"OVA"}`, `{"anidb_id":4,"type":"OVA","type":"TV"}`, ErrInvalid},
		{"a case-folded repeated key", `{"anidb_id":4,"type":"OVA"}`, `{"anidb_id":4,"type":"OVA","TYPE":"TV"}`, ErrInvalid},
		{"a key matching only case-insensitively", `{"anidb_id":4,"type":"OVA"}`, `{"ANIDB_ID":4,"type":"OVA"}`, ErrInvalid},
		{"another licence", `"license":"ODbL-1.0"`, `"license":"MIT"`, ErrInvalid},
		{"a number past the format's bound", `"last":{"regular":2}`, `"last":{"regular":1048577}`, ErrInvalid},
		{"a TVDB run landing past the format's bound", `"tvdb":[{"season":2,"episode":1,"default":true}]`, `"tvdb":[{"season":2,"episode":1048576,"default":true}]`, ErrInvalid},
		{
			"a listed run split in two",
			`{"kind":"regular","start":1,"end":2,"anidb_episode_ids":[101,102],"tvdb":[{"season":1,"episode":1,"episode_ids":[7001,7002]}]}`,
			`{"kind":"regular","start":1,"end":1,"anidb_episode_ids":[101],"tvdb":[{"season":1,"episode":1,"episode_ids":[7001]}]},` +
				`{"kind":"regular","start":2,"end":2,"anidb_episode_ids":[102],"tvdb":[{"season":1,"episode":2,"episode_ids":[7002]}]}`,
			ErrInvalid,
		},
		{
			"an unlisted run split in two",
			`{"kind":"regular","start":1,"end":2,"tvdb":[{"season":2,"episode":1,"default":true}]}`,
			`{"kind":"regular","start":1,"end":1,"tvdb":[{"season":2,"episode":1,"default":true}]},{"kind":"regular","start":2,"end":2,"tvdb":[{"season":2,"episode":2,"default":true}]}`,
			ErrInvalid,
		},
		{
			"a run on another series with its movies split in two",
			special4,
			`{"kind":"special","start":3,"end":3,"anidb_episode_ids":[203],"tvdb":[{"series":11,"season":0,"episode":1,"episode_ids":[7100]}],"tmdb_movies":[9]},` +
				`{"kind":"special","start":4,"end":4,"anidb_episode_ids":[204],"tvdb":[{"series":11,"season":0,"episode":2,"episode_ids":[7101]}],"tmdb_movies":[9]}`,
			ErrInvalid,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(good, tc.old) {
				t.Fatalf("Setup: the sample lacks %q", tc.old)
			}
			body := strings.Replace(good, tc.old, tc.new, 1)
			doc, err := Decode(strings.NewReader(body), DefaultLimits())
			if !errors.Is(err, tc.want) || doc != nil {
				t.Errorf("Decode = %v, %v; want %v", doc, err, tc.want)
			}
		})
	}
}

func TestDecodeReportsTheVersion(t *testing.T) {
	for _, v := range []int{0, 1, 4, -1, math.MinInt, math.MaxInt} {
		_, err := Decode(strings.NewReader(`{"version":`+strconv.Itoa(v)+`,"records":[]}`), DefaultLimits())
		if got, ok := errors.AsType[*VersionError](err); !ok || got.Found != v || !errors.Is(err, ErrVersion) {
			t.Errorf("Decode(version %d) = %v, want a *VersionError for version %d matching ErrVersion", v, err, v)
		}
	}
}

// A release that still carries imdb_ids on its rows decodes to the same
// document, the member skipped whatever its value.
func TestDecodeSkipsIMDbIDs(t *testing.T) {
	good, err := os.ReadFile("testdata/mini.json")
	if err != nil {
		t.Fatal(err)
	}
	film, ova := `{"anidb_id":18,"type":"MOVIE","mal_ids":[1018]`, `{"anidb_id":12,"type":"OVA"`
	for _, tc := range []struct {
		name  string
		edits [][2]string
	}{
		{"after mal_ids", [][2]string{{film, film + `,"imdb_ids":["tt0000003"]`}}},
		{"before type", [][2]string{{film, `{"anidb_id":18,"imdb_ids":["tt0000003","tt0000004"],"type":"MOVIE","mal_ids":[1018]`}}},
		{"a malformed id", [][2]string{{film, film + `,"imdb_ids":["nm0000003","nm0000003"]`}}},
		{"an empty list", [][2]string{{film, film + `,"imdb_ids":[]`}}},
		{"another value", [][2]string{{film, film + `,"imdb_ids":{"tt":1}`}}},
		{"on two rows", [][2]string{{film, film + `,"imdb_ids":["tt0000003"]`}, {ova, ova + `,"imdb_ids":["tt0000012"]`}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := good
			for _, e := range tc.edits {
				if !bytes.Contains(body, []byte(e[0])) {
					t.Fatalf("Setup: the golden lacks %s", e[0])
				}
				body = bytes.Replace(body, []byte(e[0]), []byte(e[1]), 1)
			}
			doc, err := Decode(bytes.NewReader(body), DefaultLimits())
			if err != nil {
				t.Fatalf("Decode = %v, want the member skipped", err)
			}
			got, err := Encode(doc)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, good) {
				t.Errorf("Encode(Decode(golden with imdb_ids)) = %s, want the golden", got)
			}
		})
	}
}

// A document of the earlier version 2 shape, testdata/earlier-shape.json
// being rows of a release in it, is refused as another version once its
// sources are read, by any one of that shape's sources members, before
// the tables and wherever the member stands.
func TestDecodeRefusesTheEarlierShape(t *testing.T) {
	earlier, err := os.ReadFile("testdata/earlier-shape.json")
	if err != nil {
		t.Fatal(err)
	}
	head, _, ok := bytes.Cut(earlier, []byte(`,"attribution":`))
	if !ok {
		t.Fatal("Setup: the earlier-shape fixture lacks attribution")
	}
	good := encodeSample(t)
	bodies := map[string]string{
		"the release's rows":       string(earlier),
		"cut after its sources":    string(head),
		"its sources and no table": string(head) + `}`,
	}
	for _, key := range []string{"anime_offline_database", "anime_lists", "anidb_mirror", "overlay"} {
		bodies[key+" first"] = strings.Replace(good, `"sources":{`, `"sources":{"`+key+`":{},`, 1)
		bodies[key+" last"] = strings.Replace(good, `"titles_dump":"2026-10-04"}`, `"titles_dump":"2026-10-04"},"`+key+`":1`, 1)
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			doc, err := Decode(strings.NewReader(body), DefaultLimits())
			_, isVersion := errors.AsType[*VersionError](err)
			if !errors.Is(err, ErrVersion) || errors.Is(err, ErrInvalid) || isVersion || doc != nil || !strings.Contains(fmt.Sprint(err), "earlier version 2 shape") {
				t.Errorf("Decode = %v, %v; want ErrVersion alone, naming the earlier version 2 shape", doc, err)
			}
		})
	}
}

// intOf tells null from every integer, the smallest included, and refuses
// any other spelling.
func TestIntOf(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		v       int
		null    bool
		refused string
	}{
		{raw: "null", null: true},
		{raw: "0"},
		{raw: "-0"},
		{raw: "17", v: 17},
		{raw: strconv.Itoa(math.MinInt), v: math.MinInt},
		{raw: strconv.Itoa(math.MaxInt), v: math.MaxInt},
		{raw: "99999999999999999999", refused: "outside this platform's int"},
		{raw: "2.0", refused: "not written as an integer"},
		{raw: "2e0", refused: "not written as an integer"},
		{raw: "2E0", refused: "not written as an integer"},
		{raw: `"2"`, refused: "not an integer"},
		{raw: "true", refused: "not an integer"},
		{raw: "[2]", refused: "not an integer"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			v, null, err := intOf([]byte(tc.raw))
			if tc.refused != "" {
				if err == nil || !strings.Contains(err.Error(), tc.refused) {
					t.Errorf("intOf(%s) = %d, %t, %v; want an error saying %q", tc.raw, v, null, err, tc.refused)
				}
				return
			}
			if err != nil || v != tc.v || null != tc.null {
				t.Errorf("intOf(%s) = %d, %t, %v; want %d, %t", tc.raw, v, null, err, tc.v, tc.null)
			}
		})
	}
	_, err := Decode(strings.NewReader(strings.Replace(encodeSample(t), `"anidb_id":3,`, `"anidb_id":`+strconv.Itoa(math.MinInt)+`,`, 1)), DefaultLimits())
	if err == nil || strings.Contains(err.Error(), "null") || !strings.Contains(err.Error(), "below 1") {
		t.Errorf("Decode(anidb_id the smallest int) = %v, want it below 1, not null", err)
	}
}

// An empty, truncated or unreadable body matches no sentinel, so a caller
// can retry it.
// Decode's class depends on whether the stream is whole: a body cut or
// failing anywhere is a plain error, a complete body of the wrong shape a
// refusal.
func TestDecodeErrorClasses(t *testing.T) {
	good := encodeSample(t)
	cutAfter := func(s string) string { return good[:strings.Index(good, s)+len(s)] }
	failing := func(s string) io.Reader {
		return io.MultiReader(strings.NewReader(s), iotest.ErrReader(io.ErrClosedPipe))
	}
	for _, tc := range []struct {
		r    io.Reader
		want error
		name string
		lim  Limits
	}{
		{name: "empty", r: strings.NewReader("")},
		{name: "an open brace", r: strings.NewReader("{")},
		{name: "an open brace and a space", r: strings.NewReader("{ ")},
		{name: "a cut after version", r: strings.NewReader(`{"version":2`)},
		{name: "a cut after version's comma", r: strings.NewReader(`{"version":2,`)},
		{name: "a cut after sources", r: strings.NewReader(cutAfter(`"sources"`))},
		{name: "a cut halfway", r: strings.NewReader(good[:len(good)/2])},
		{name: "a cut mid-rune", r: iotest.OneByteReader(strings.NewReader(cutAfter(`"notice":"`) + "\xe7\xbf"))},
		{name: "a read error after the brace", r: failing("{")},
		{name: "a read error after version", r: failing(`{"version":2`)},
		{name: "a read error mid-document", r: failing(good[:100])},
		{name: "a read error after the document", r: failing(good)},
		{name: "an empty object", r: strings.NewReader("{}"), want: ErrNotDocument},
		{name: "version alone", r: strings.NewReader(`{"version":2}`), want: ErrNotDocument},
		{name: "no entries", r: strings.NewReader(good[:strings.Index(good, `,"entries"`)] + "}"), want: ErrNotDocument},
		{name: "an array", r: strings.NewReader("[1]"), want: ErrNotDocument},
		{name: "null", r: strings.NewReader("null"), want: ErrNotDocument},
		{name: "one byte over the cap", r: strings.NewReader(good), lim: Limits{MaxDocumentBytes: int64(len(good)) - 1}, want: ErrTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Decode(tc.r, tc.lim)
			if err == nil || doc != nil || Refusal(err) != tc.want {
				t.Errorf("Decode = %v, %v; want an error Refusal reads as %v", doc, err, tc.want)
			}
		})
	}
	bodies := map[string][]byte{"the sample": []byte(good)}
	for _, path := range goldens {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		bodies[path] = body
	}
	for name, body := range bodies {
		for n := range body {
			if _, err := Decode(bytes.NewReader(body[:n]), Limits{}); err == nil || Refusal(err) != nil {
				t.Fatalf("Decode(the first %d bytes of %s) = %v, want a plain error", n, name, err)
			}
		}
	}
}

// encoding/json reads an invalid byte in a string as U+FFFD, so Decode
// checks the stream itself; a rune split across reads is still UTF-8.
func TestDecodeRefusesInvalidUTF8(t *testing.T) {
	good, err := os.ReadFile("testdata/mini.json")
	if err != nil {
		t.Fatal(err)
	}
	notice := []byte(`"notice":"a`)
	if !bytes.Contains(good, notice) {
		t.Fatalf("Setup: the golden lacks %s", notice)
	}
	swap := func(old, new string) []byte {
		if !bytes.Contains(good, []byte(old)) {
			t.Fatalf("Setup: the golden lacks %s", old)
		}
		return bytes.Replace(good, []byte(old), []byte(new), 1)
	}
	for name, body := range map[string][]byte{
		"an invalid byte in attribution.notice": swap(`"notice":"a`, "\"notice\":\"\xffa"),
		"a rune cut by a later byte":            swap(`"notice":"a`, "\"notice\":\"\xe7\xbfa"),
		"a surrogate":                           swap(`"notice":"a`, "\"notice\":\"\xed\xa0\x80a"),
		"an invalid byte in a skipped member":   swap(`{"version":2,`, "{\"version\":2,\"future\":\"\xff\","),
	} {
		for reader, r := range map[string]func() io.Reader{
			"whole":    func() io.Reader { return bytes.NewReader(body) },
			"one byte": func() io.Reader { return iotest.OneByteReader(bytes.NewReader(body)) },
		} {
			t.Run(name+", "+reader, func(t *testing.T) {
				if _, err := Decode(r(), DefaultLimits()); !errors.Is(err, ErrNotDocument) {
					t.Errorf("Decode = %v, want ErrNotDocument", err)
				}
			})
		}
	}
	// Reads of 1 to 4 bytes cut these runes at shifting offsets inside them.
	valid := swap(`"notice":"a`, "\"notice\":\"é翼🎌\uFFFDxé翼🎌xx\uFFFDé翼🎌a")
	for _, n := range []int{1, 2, 3, 4, len(valid)} {
		t.Run(fmt.Sprintf("valid non-ASCII, reads of %d bytes", n), func(t *testing.T) {
			doc, err := Decode(&chunkReader{b: valid, n: n}, DefaultLimits())
			if err != nil {
				t.Fatalf("Decode = %v", err)
			}
			if want := "é翼🎌\uFFFDxé翼🎌xx\uFFFDé翼🎌a"; !strings.HasPrefix(doc.Attribution.Notice, want) {
				t.Errorf("attribution.notice = %.40q, want it to start with %q", doc.Attribution.Notice, want)
			}
		})
	}
}

// chunkReader reads b at most n bytes at a time.
type chunkReader struct {
	b []byte
	n int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(c.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p[:min(len(p), c.n)], c.b)
	c.b = c.b[n:]
	return n, nil
}

// A zero field takes the default the README states, and so does a
// negative one.
func TestZeroLimitsTakeTheDefaults(t *testing.T) {
	want := Limits{MaxDocumentBytes: 32 << 20, MaxRows: 131072, MaxRowBytes: 256 << 10, MaxEpisodes: 2097152}
	if got := DefaultLimits(); got != want {
		t.Errorf("DefaultLimits() = %+v, want %+v", got, want)
	}
	for _, lim := range []Limits{{}, {MaxDocumentBytes: -1, MaxRows: -1, MaxRowBytes: -1, MaxEpisodes: -1}} {
		if got := lim.orDefault(); got != want {
			t.Errorf("%+v takes %+v, want %+v", lim, got, want)
		}
	}
}

func TestDecodeLimits(t *testing.T) {
	good := encodeSample(t)
	for _, tc := range []struct {
		name string
		lim  Limits
		ok   bool
	}{
		{"the document at its cap", Limits{MaxDocumentBytes: int64(len(good))}, true},
		{"the document over its cap", Limits{MaxDocumentBytes: int64(len(good)) - 1}, false},
		{"six entries at their cap", Limits{MaxRows: 6}, true},
		{"rows over their cap", Limits{MaxRows: 5}, false},
		{"the largest row at its cap", Limits{MaxRowBytes: 1018}, true},
		{"the entries' episodes at their cap", Limits{MaxEpisodes: 11}, true},
		{"the entries' episodes over their cap", Limits{MaxEpisodes: 10}, false},
		{"the largest row over its cap", Limits{MaxRowBytes: 1017}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode(strings.NewReader(good), tc.lim)
			if tc.ok != (err == nil) || !tc.ok && !errors.Is(err, ErrTooLarge) {
				t.Errorf("Decode under %+v = %v, want ok=%t or ErrTooLarge", tc.lim, err, tc.ok)
			}
		})
	}
	big := strings.Replace(good, `"generated_at":"`, `"generated_at":"`+strings.Repeat("x", 1000), 1)
	if _, err := Decode(strings.NewReader(big), Limits{MaxRowBytes: 1018}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("Decode(a member over the row cap) = %v, want ErrTooLarge", err)
	}
	// The sample's runs name 4 movie episodes, so 10 movies on the film's
	// one episode name 12 and 9 name 11, against the entries' 11.
	for movies, ok := range map[string]bool{"[30,31,32,33,34,35,36,37,38,39]": false, "[30,31,32,33,34,35,36,37,38]": true} {
		body := strings.Replace(good, `"tmdb_movies":[30,31]`, `"tmdb_movies":`+movies, 1)
		_, err := Decode(strings.NewReader(body), Limits{MaxEpisodes: 11})
		if ok != (err == nil) || !ok && !errors.Is(err, ErrTooLarge) {
			t.Errorf("Decode(the film on %s) under MaxEpisodes 11 = %v, want ok=%t or ErrTooLarge", movies, err, ok)
		}
	}
}

// addEpisodes refuses a sum past limit without wrapping past an int: on a
// 32-bit int 4,096 parts of 1<<20 episodes would wrap.
func TestAddEpisodesCannotWrap(t *testing.T) {
	for _, tc := range []struct {
		name            string
		named, n, limit int
		want            int
		ok              bool
	}{
		{"under the cap", 3, 1, 5, 4, true},
		{"at the cap", 3, 2, 5, 5, true},
		{"over the cap", 3, 3, 5, 3, false},
		{"at the cap of a full int", math.MaxInt - 10, 10, math.MaxInt, math.MaxInt, true},
		{"a sum past a full int", math.MaxInt - 5, 10, math.MaxInt, math.MaxInt - 5, false},
		{"a sum past a 32-bit int", math.MaxInt32 - 5, 1 << 20, math.MaxInt32, math.MaxInt32 - 5, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := addEpisodes(tc.named, tc.n, tc.limit); got != tc.want || ok != tc.ok {
				t.Errorf("addEpisodes(%d, %d, %d) = %d, %t; want %d, %t", tc.named, tc.n, tc.limit, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// A member Decode does not know is ignored at every level (at the top only
// after version), so one added within version 2 reads with this reader,
// and so are the members of the earlier version 2 shape it adds (a row's
// tmdb_movie_ids, a run's tmdb, an entry's episodes, the ids' kitsu); that
// shape's tmdb_tv_id is not ignored, since version 3 defines it
// (TestDecodeRefusesVersion3Members).
func TestDecodeIgnoresUnknownMembers(t *testing.T) {
	good := encodeSample(t)
	body := good
	for _, r := range [][2]string{
		{`{"version":2,`, `{"version":2,"future":{"a":[1]},`},
		{`"sources":{`, `"sources":{"future":1,`},
		{`"mapping":{`, `"mapping":{"future":1,`},
		{`"anidb":{"titles_dump"`, `"anidb":{"future":1,"titles_dump"`},
		{`"attribution":{`, `"attribution":{"future":1,`},
		{`{"anidb_id":1,`, `{"anidb_id":1,"future":[],`},
		{`"tvdb_id":10,"mal_ids"`, `"tvdb_id":10,"tmdb_movie_ids":[5],"mal_ids"`},
		{`"last":{"regular":4,`, `"last":{"future":1,"regular":4,`},
		{`{"kind":"regular","start":1,`, `{"future":true,"kind":"regular","start":1,`},
		{`"tvdb":[{"season":1,"episode":1,"episode_ids":[7001,7002]}]}`, `"tvdb":[{"season":1,"episode":1,"episode_ids":[7001,7002],"future":"x"}],"tmdb":[{"season":1,"episode":1}]}`},
		{`{"anilist_id":1,"type":"TV",`, `{"anilist_id":1,"future":null,"type":"TV","episodes":12,`},
		{`"ids":{"anidb":[1],`, `"ids":{"kitsu":[3],"crunchyroll":["x"],"anidb":[1],`},
		{`{"anidb_id":3,"kind":"regular"}`, `{"anidb_id":3,"kind":"regular","future":1}`},
		{`"end":4}]}]}`, `"end":4}]}],"later":[]}`},
	} {
		if !strings.Contains(body, r[0]) {
			t.Fatalf("Setup: the sample lacks %q", r[0])
		}
		body = strings.Replace(body, r[0], r[1], 1)
	}
	doc, err := Decode(strings.NewReader(body), DefaultLimits())
	if err != nil {
		t.Fatalf("Decode(unknown members at every level) = %v", err)
	}
	if !reflect.DeepEqual(doc, sample()) {
		t.Errorf("Decode read an unknown member into the document: %+v", doc)
	}
}

// A refusal of a TVDB episode id names the run and target that break the
// rule.
func TestDecodeIDRefusalsNameTheTarget(t *testing.T) {
	good := encodeSample(t)
	for _, tc := range []struct{ name, old, new, says string }{
		{
			"one TVDB episode with two ids", `"tvdb":[{"season":0,"episode":5}]`, `"tvdb":[{"season":0,"episode":5,"episode_ids":[7006]}]`,
			"anime[0]: episodes[8].tvdb[0]: TVDB 10 S0E5 has the episode ids 7005 and 7006",
		},
		{
			"one TVDB episode id on two TVDB episodes", `{"season":1,"episode":3}`, `{"season":1,"episode":3,"episode_ids":[7002]}`,
			"anime[0]: episodes[1].tvdb[0]: TVDB episode id 7002 names TVDB 10 S1E2 and TVDB 10 S1E3",
		},
		{
			"one TVDB episode id on two rows' episodes", `"tvdb":[{"season":2,"episode":1,"default":true}]`, `"tvdb":[{"season":2,"episode":1,"episode_ids":[7001,7010],"default":true}]`,
			"anime[1]: episodes[0].tvdb[0]: TVDB episode id 7001 names TVDB 10 S1E1 and TVDB 10 S2E1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Decode(strings.NewReader(strings.Replace(good, tc.old, tc.new, 1)), DefaultLimits())
			if !errors.Is(err, ErrInvalid) || doc != nil || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("Decode = %v, %v; want ErrInvalid saying %q", doc, err, tc.says)
			}
		})
	}
}

// A version 2 document may not carry a member only version 3 defines: one
// that does is not a version 2 document, and each is refused at its path.
func TestDecodeRefusesVersion3Members(t *testing.T) {
	good := encodeSample(t)
	for _, tc := range []struct{ name, old, new, path string }{
		{"tmdb_tv_id on a row", `"tvdb_id":10,"mal_ids"`, `"tvdb_id":10,"tmdb_tv_id":20,"mal_ids"`, "anime[0]: tmdb_tv_id"},
		{"tmdb_tv on a run", `"anidb_episode_ids":[101,102],`, `"anidb_episode_ids":[101,102],"tmdb_tv":[],`, "anime[0]: episodes[0].tmdb_tv"},
		{"tvdb_order_only on a run", `"anidb_episode_ids":[101,102],`, `"anidb_episode_ids":[101,102],"tvdb_order_only":[{"episode_ids":[1,2]}],`, "anime[0]: episodes[0].tvdb_order_only"},
		{"the tvdb table", `"end":4}]}]}`, `"end":4}]}],"tvdb":[]}`, ": tvdb is a version 3 member"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(good, tc.old) {
				t.Fatalf("Setup: the sample lacks %q", tc.old)
			}
			doc, err := Decode(strings.NewReader(strings.Replace(good, tc.old, tc.new, 1)), DefaultLimits())
			if !errors.Is(err, ErrInvalid) || doc != nil || !strings.Contains(err.Error(), tc.path) {
				t.Errorf("Decode = %v, %v; want ErrInvalid at %s", doc, err, tc.path)
			}
		})
	}
}

// Each document is valid: a newer producer may write it, or the format
// allows it, so refusing it would cost a reader its whole map.
func TestDecodeAccepts(t *testing.T) {
	good := encodeSample(t)
	for _, tc := range []struct {
		check          func(*testing.T, *Document)
		name, old, new string
	}{
		{
			name: "a part with no range on a kind its anime has no last of",
			old:  `{"anidb_id":4,"kind":"regular"}`, new: `{"anidb_id":4,"kind":"regular"}`,
			check: func(t *testing.T, doc *Document) {
				if got := NewIndex(doc).Episodes(doc.Entries[4]); len(got) != 1 || got[0].Refs[0].AniDB != 2 {
					t.Errorf("Episodes(AniList 5) = %+v, want only AniDB 2's combined episode", got)
				}
			},
		},
		{
			name: "ids holding only a service this reader does not know",
			old:  `"ids":{"mal":[3]}`, new: `"ids":{"kitsu":[3]}`,
			check: func(t *testing.T, doc *Document) {
				if got := doc.Entries[3].IDs; got == nil || !reflect.DeepEqual(*got, IDs{}) {
					t.Errorf("entries[3].ids = %+v, want present with no service this reader knows", got)
				}
			},
		},
		{
			name: "a row with no tvdb_id whose targets all name their series",
			old:  `"anidb_episode_ids":[900],"tmdb_movies"`, new: `"anidb_episode_ids":[900],"tvdb":[{"series":12,"season":1,"episode":1}],"tmdb_movies"`,
			check: func(t *testing.T, doc *Document) {
				ep, ok := NewIndex(doc).Episode(Ref{AniDB: 3, Kind: Regular, Number: 1})
				if !ok || !reflect.DeepEqual(ep.TVDB, landsOn(placed(12, 1, 1))) {
					t.Errorf("Episode(AniDB 3 regular 1) = %+v, %t; want TVDB 12 S1E1", ep, ok)
				}
			},
		},
		{
			name: "an unlisted run with only targets on another series",
			old:  `{"anidb_id":4,"type":"OVA"}`,
			new:  `{"anidb_id":4,"type":"OVA","last":{"special":1},"episodes":[{"kind":"special","start":1,"end":1,"tvdb":[{"series":12,"season":0,"episode":1}]}]}`,
			check: func(t *testing.T, doc *Document) {
				if got, want := NewIndex(doc).AtTVDB(TVDBEpisode{12, 0, 1}), []Landing{landing(4, Special, 1, 0, false)}; !reflect.DeepEqual(got, want) {
					t.Errorf("AtTVDB(12 S0E1) = %+v, want %+v", got, want)
				}
			},
		},
		{
			name: "one episode on the same season and episode of two series",
			old:  `"tvdb":[{"series":11,"season":0,"episode":1,"episode_ids":[7101]}]`, new: `"tvdb":[{"season":0,"episode":1},{"series":11,"season":0,"episode":1}]`,
			check: func(t *testing.T, doc *Document) {
				ep, _ := NewIndex(doc).Episode(Ref{AniDB: 1, Kind: Special, Number: 4})
				if want := landsOn(placed(10, 0, 1), placed(11, 0, 1)); !reflect.DeepEqual(ep.TVDB, want) {
					t.Errorf("Episode(AniDB 1 special 4).TVDB = %+v, want %+v", ep.TVDB, want)
				}
			},
		},
		{
			name: "two consecutive runs differing only by a target's series",
			old:  special4,
			new: `{"kind":"special","start":3,"end":3,"anidb_episode_ids":[203],"tvdb":[{"series":12,"season":0,"episode":1}]},` +
				`{"kind":"special","start":4,"end":4,"anidb_episode_ids":[204],"tvdb":[{"series":11,"season":0,"episode":2}]}`,
			check: func(t *testing.T, doc *Document) {
				if got := len(doc.Anime[0].Episodes); got != 10 {
					t.Errorf("AniDB 1 has %d runs, want 10", got)
				}
			},
		},
		{
			name: "two consecutive runs differing only by tmdb_movies",
			old:  special4,
			new: `{"kind":"special","start":3,"end":3,"anidb_episode_ids":[203],"tvdb":[{"series":11,"season":0,"episode":1}],"tmdb_movies":[8]},` +
				`{"kind":"special","start":4,"end":4,"anidb_episode_ids":[204],"tvdb":[{"series":11,"season":0,"episode":2}],"tmdb_movies":[9]}`,
			check: func(t *testing.T, doc *Document) {
				if got := len(doc.Anime[0].Episodes); got != 10 {
					t.Errorf("AniDB 1 has %d runs, want 10", got)
				}
			},
		},
		{
			name: "two consecutive runs differing only by holding TVDB episode ids",
			old:  `{"kind":"regular","start":1,"end":2,"anidb_episode_ids":[101,102],"tvdb":[{"season":1,"episode":1,"episode_ids":[7001,7002]}]}`,
			new: `{"kind":"regular","start":1,"end":1,"anidb_episode_ids":[101],"tvdb":[{"season":1,"episode":1,"episode_ids":[7001]}]},` +
				`{"kind":"regular","start":2,"end":2,"anidb_episode_ids":[102],"tvdb":[{"season":1,"episode":2}]}`,
			check: func(t *testing.T, doc *Document) {
				ep, _ := NewIndex(doc).Episode(Ref{AniDB: 1, Kind: Regular, Number: 2})
				if got := len(doc.Anime[0].Episodes); got != 10 || !reflect.DeepEqual(ep.TVDB, landsOn(placed(10, 1, 2))) {
					t.Errorf("AniDB 1 has %d runs and regular 2 reads %+v, want 10 runs and S1E2 with no id", got, ep.TVDB)
				}
			},
		},
		{
			name: "one TVDB episode given its id by two targets",
			old:  `"tvdb":[{"season":0,"episode":5}]`, new: `"tvdb":[{"season":0,"episode":5,"episode_ids":[7005]}]`,
			check: func(t *testing.T, doc *Document) {
				ep, _ := NewIndex(doc).Episode(Ref{AniDB: 1, Kind: Other, Number: 1})
				if !reflect.DeepEqual(ep.TVDB, landsOn(placedID(10, 0, 5, 7005))) {
					t.Errorf("Episode(AniDB 1 other 1).TVDB = %+v, want S0E5 with id 7005", ep.TVDB)
				}
			},
		},
		{
			name: "an anime row holding only a member this reader does not know",
			old:  `{"anidb_id":4,"type":"OVA"}`, new: `{"anidb_id":4,"future":1}`,
			check: func(t *testing.T, doc *Document) {
				if !reflect.DeepEqual(doc.Anime[3], Anime{AniDBID: 4}) {
					t.Errorf("anime[3] = %+v, want AniDB 4 with nothing this reader knows", doc.Anime[3])
				}
			},
		},
		{
			name: "a row with AniDB's list and no episode",
			old:  `{"anidb_id":4,"type":"OVA"}`, new: `{"anidb_id":4,"episodes_listed":true}`,
			check: func(t *testing.T, doc *Document) {
				if ep, ok := NewIndex(doc).Episode(Ref{AniDB: 4, Kind: Regular, Number: 1}); !ok || ep.Listing != NotListed {
					t.Errorf("Episode(AniDB 4 regular 1) = %+v, %t; want NotListed", ep, ok)
				}
			},
		},
		{
			name: "a run whose last episode lands on the format's bound",
			old:  `"tvdb":[{"season":2,"episode":1,"default":true}]`, new: `"tvdb":[{"season":2,"episode":1048575,"default":true}]`,
			check: func(t *testing.T, doc *Document) {
				ep, ok := NewIndex(doc).Episode(Ref{AniDB: 2, Kind: Regular, Number: 2})
				if !ok || ep.TVDB == nil || len(ep.TVDB.Placements) != 1 || ep.TVDB.Placements[0].Episode != 1048576 {
					t.Errorf("Episode(AniDB 2 regular 2) = %+v, %t; want TVDB S2E1048576", ep, ok)
				}
			},
		},
		{
			name: "generated_at at the offset +00:00",
			old:  `"generated_at":"2026-10-05T00:00:00Z"`, new: `"generated_at":"2026-10-05T00:00:00+00:00"`,
			check: func(t *testing.T, doc *Document) {
				if doc.GeneratedAt != "2026-10-05T00:00:00+00:00" {
					t.Errorf("generated_at = %q", doc.GeneratedAt)
				}
			},
		},
		{
			name: "generated_at in lower case",
			old:  `"generated_at":"2026-10-05T00:00:00Z"`, new: `"generated_at":"2026-10-05t00:00:00z"`,
			check: func(t *testing.T, doc *Document) {
				if doc.GeneratedAt != "2026-10-05t00:00:00z" {
					t.Errorf("generated_at = %q", doc.GeneratedAt)
				}
			},
		},
		{
			name: "generated_at a leap second",
			old:  `"generated_at":"2026-10-05T00:00:00Z"`, new: `"generated_at":"2016-12-31T23:59:60Z"`,
			check: func(t *testing.T, doc *Document) {
				if doc.GeneratedAt != "2016-12-31T23:59:60Z" {
					t.Errorf("generated_at = %q", doc.GeneratedAt)
				}
			},
		},
		{
			name: "generated_at on a leap day",
			old:  `"generated_at":"2026-10-05T00:00:00Z"`, new: `"generated_at":"2028-02-29T00:00:00Z"`,
			check: func(t *testing.T, doc *Document) {
				if doc.GeneratedAt != "2028-02-29T00:00:00Z" {
					t.Errorf("generated_at = %q", doc.GeneratedAt)
				}
			},
		},
		{
			name: "generated_at with a fraction of a second",
			old:  `"generated_at":"2026-10-05T00:00:00Z"`, new: `"generated_at":"2026-10-05T00:00:00.5Z"`,
			check: func(t *testing.T, doc *Document) {
				if doc.GeneratedAt != "2026-10-05T00:00:00.5Z" {
					t.Errorf("generated_at = %q", doc.GeneratedAt)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(good, tc.old) {
				t.Fatalf("Setup: the sample lacks %q", tc.old)
			}
			doc, err := Decode(strings.NewReader(strings.Replace(good, tc.old, tc.new, 1)), DefaultLimits())
			if err != nil {
				t.Fatalf("Decode = %v, want the document", err)
			}
			tc.check(t, doc)
		})
	}
}
