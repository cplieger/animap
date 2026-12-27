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

// Each edit of the version 2 sample breaks one rule of the format, and
// Decode refuses it with the class and the words that name the rule. A
// "precedence" case breaks two rules no edit can split and pins which
// refusal comes first.
func TestDecodeRefuses(t *testing.T) {
	good := encodeSample(t)
	const (
		tail  = `"end":4}]}]}`
		film  = `"anidb_episode_ids":[900],"tmdb_movies":[30,31]}`
		row4  = `{"anidb_id":4,"type":"OVA"}`
		part3 = `"kind":"special","start":1,"end":2}`
		unl1  = `{"kind":"regular","start":1,"end":2,"tvdb":[{"season":2`
		cred1 = `{"kind":"credit","start":1,"end":1,"anidb_episode_ids":[301],"tvdb":[]}`
		oth1  = `{"kind":"other","start":1,"end":1,"tvdb":[{"season":0,"episode":5}]}`
	)
	anime := good[strings.Index(good, `"anime":[`):strings.Index(good, `,"entries":[`)]
	entries := good[strings.Index(good, `"entries":[`) : strings.LastIndex(good, "]")+1]
	row3 := good[strings.Index(good, `{"anidb_id":3,"type"`):strings.Index(good, ","+row4)]
	entry1 := good[strings.Index(good, `{"anilist_id":1,`):strings.Index(good, `,{"anilist_id":2,`)]
	entry2 := good[strings.Index(good, `{"anilist_id":2,`):strings.Index(good, `,{"anilist_id":3,`)]
	minInt := strconv.Itoa(math.MinInt)
	for _, tc := range []struct {
		name, old, new string
		want           error
		says           string
	}{
		{"version 1", `"version":2`, `"version":1`, ErrVersion, "document is version 1"},
		{"version 4", `"version":2`, `"version":4`, ErrVersion, "document is version 4"},
		{
			"precedence: version not first, the first member before a version that is not an integer",
			`{"version":2,"generated_at":"2026-10-05T00:00:00Z",`, `{"generated_at":"2026-10-05T00:00:00Z","version":2,`, ErrNotDocument,
			"the first member is not version",
		},
		{"precedence: a member before version, the first member before a repeated version", `{"version":2,`, `{"x":3,"version":2,`, ErrNotDocument, "the first member is not version"},
		{"an integer member in version's place", `{"version":2,`, `{"x":2,`, ErrNotDocument, "the first member is not version"},
		{"version a string", `"version":2`, `"version":"2"`, ErrNotDocument, `version: not an integer`},
		{"precedence: version null, null before version 0", `"version":2`, `"version":null`, ErrNotDocument, "version is null"},
		{"version the smallest int", `"version":2`, `"version":` + minInt, ErrVersion, "document is version " + minInt},
		{
			"precedence: version past the int range, the int range before the version number", `"version":2`, `"version":99999999999999999999`, ErrNotDocument,
			"version: outside this platform's int",
		},
		{"version written with a fraction", `"version":2`, `"version":2.0`, ErrNotDocument, "version: not written as an integer"},
		{"a repeated version", tail, tail[:len(tail)-1] + `,"version":2}`, ErrNotDocument, "a member name is repeated"},
		{"a case-folded repeated version", tail, tail[:len(tail)-1] + `,"Version":3}`, ErrNotDocument, "a member name is repeated"},
		{"a case-folded repeated table", tail, tail[:len(tail)-1] + `,"ANIME":[]}`, ErrNotDocument, "a member name is repeated"},
		{"a case-folded repeated generated_at", tail, tail[:len(tail)-1] + `,"Generated_At":"x"}`, ErrNotDocument, "a member name is repeated"},
		{"an unknown member repeated case-folded", `{"version":2,`, `{"version":2,"future":1,"FUTURE":2,`, ErrNotDocument, "a member name is repeated"},
		{"precedence: a repeated table, the repeat before the member order", tail, tail[:len(tail)-1] + `,"entries":[]}`, ErrNotDocument, "a member name is repeated"},
		{"generated_at not a time", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"not-a-time"`, ErrInvalid, `generated_at is not an RFC 3339 time in UTC`},
		{
			"generated_at not in UTC", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05T02:00:00+02:00"`, ErrInvalid,
			`generated_at is not an RFC 3339 time in UTC`,
		},
		{"generated_at a date only", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05"`, ErrInvalid, `generated_at is not an RFC 3339 time in UTC`},
		{
			"generated_at at an unknown offset", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05T00:00:00-00:00"`, ErrInvalid,
			`generated_at is not an RFC 3339 time in UTC`,
		},
		{
			"generated_at a leap second before 23:59", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-12-31T22:59:60Z"`, ErrInvalid,
			`generated_at is not an RFC 3339 time in UTC`,
		},
		{
			"generated_at on a day the month lacks", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-02-29T00:00:00Z"`, ErrInvalid,
			`generated_at is not an RFC 3339 time in UTC`,
		},
		{
			"generated_at with a signed hour", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05T+1:00:00Z"`, ErrInvalid,
			`generated_at is not an RFC 3339 time in UTC`,
		},
		{"generated_at hour 24", `"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"2026-10-05T24:00:00Z"`, ErrInvalid, `generated_at is not an RFC 3339 time in UTC`},
		{"a table missing", `,"entries":[`, `,"rows":[`, ErrNotDocument, "a member of [generated_at sources attribution anime entries] is missing"},
		{"tables out of order", anime + "," + entries, entries + "," + anime, ErrNotDocument, "anime is out of order"},
		{"a table null", `"entries":[{"anilist_id":1`, `"entries":null,"x":[{"anilist_id":1`, ErrNotDocument, "entries is null"},
		{"trailing data", tail, tail + ` {}`, ErrNotDocument, "after the document: trailing data after the value"},
		{"sources.mapping.revision empty", `"revision":"r"`, `"revision":""`, ErrInvalid, "sources.mapping.revision is empty or over 100 bytes"},
		{"sources.mapping.revision of 101 bytes", `"revision":"r"`, `"revision":"` + strings.Repeat("r", 101) + `"`, ErrInvalid, "sources.mapping.revision is empty or over 100 bytes"},
		{"sources.mapping.revision null", `"revision":"r"`, `"revision":null`, ErrInvalid, "sources.mapping.revision is null"},
		{"precedence: sources.mapping without revision, missing before empty", `"mapping":{"revision":"r"}`, `"mapping":{}`, ErrInvalid, "sources.mapping.revision is missing"},
		{"sources.anidb.titles_dump malformed", `"titles_dump":"2026-10-04"`, `"titles_dump":"2026-10-4"`, ErrInvalid, `sources.anidb.titles_dump is not a yyyy-mm-dd date`},
		{
			"sources.anidb.titles_dump a time", `"titles_dump":"2026-10-04"`, `"titles_dump":"2026-10-04T00:00:00Z"`, ErrInvalid,
			`sources.anidb.titles_dump is not a yyyy-mm-dd date`,
		},
		{"sources.anidb.titles_dump impossible", `"titles_dump":"2026-10-04"`, `"titles_dump":"2026-02-30"`, ErrInvalid, `sources.anidb.titles_dump is not a yyyy-mm-dd date`},
		{"a missing source", `"mapping":{"revision":"r"},`, ``, ErrInvalid, "sources.mapping is missing"},
		{"a missing attribution member", `,"notice":"n"`, ``, ErrInvalid, "attribution.notice is missing"},
		{"another licence", `"license":"ODbL-1.0"`, `"license":"MIT"`, ErrInvalid, "attribution licenses are not ODbL-1.0 and DbCL-1.0"},
		{"anime out of order", row3 + "," + row4, row4 + "," + row3, ErrInvalid, "anime[3]: anidb_id 3 is not after 4"},
		{"a run past last", `"last":{"regular":2}`, `"last":{"regular":1}`, ErrInvalid, "anime[1]: episodes[0] (regular 1-2): ends past last.regular 1"},
		{"a run with no last", `"last":{"regular":2},`, ``, ErrInvalid, "anime[1]: episodes[0] (regular 1-2): ends past last.regular 0"},
		{"runs out of order", `{"kind":"special","start":1,"end":1,`, `{"kind":"special","start":3,"end":3,`, ErrInvalid, "anime[0]: episodes[5] (special 2-2): is not after special 3-3"},
		{"kinds out of order", cred1 + "," + oth1, oth1 + "," + cred1, ErrInvalid, "anime[0]: episodes[8] (credit 1-1): is not after other 1-1"},
		{
			"overlapping runs", `{"kind":"regular","start":3,"end":3,"anidb_episode_ids":[103]`, `{"kind":"regular","start":2,"end":3,"anidb_episode_ids":[102,103]`, ErrInvalid,
			"anime[0]: episodes[1] (regular 2-3): is not after regular 1-2",
		},
		{"start after end", unl1, `{"kind":"regular","start":2,"end":1,"tvdb":[{"season":2`, ErrInvalid, "anime[1]: episodes[0] starts at 2 after its end 1"},
		{"a run without start", unl1, `{"kind":"regular","end":2,"tvdb":[{"season":2`, ErrInvalid, "anime[1]: episodes[0] needs kind, start and end"},
		{
			"an unlisted run landing nowhere", oth1, `{"kind":"other","start":1,"end":1,"tvdb":[]}`, ErrInvalid,
			"anime[0]: episodes[8] (other 1-1): lists no AniDB episode and states no landing, which no run says",
		},
		{
			"an unlisted run with no landing on a row with no tvdb_id", `{"kind":"regular","start":1,"end":1,` + film, `{"kind":"regular","start":1,"end":1}`, ErrInvalid,
			"anime[2]: episodes[0] (regular 1-1): lists no AniDB episode and states no landing, which no run says",
		},
		{"fewer ids than episodes", `"anidb_episode_ids":[101,102]`, `"anidb_episode_ids":[101]`, ErrInvalid, "anime[0]: episodes[0] has 1 AniDB episode ids for 2 episodes"},
		{"more ids than episodes", `"anidb_episode_ids":[101,102]`, `"anidb_episode_ids":[101,102,103]`, ErrInvalid, "anime[0]: episodes[0] has 3 AniDB episode ids for 2 episodes"},
		{"an id of 0", `"anidb_episode_ids":[101,102]`, `"anidb_episode_ids":[101,0]`, ErrInvalid, "anime[0]: episodes[0].anidb_episode_ids[1] is 0, below 1"},
		{"an id the smallest int", `"anidb_episode_ids":[101,102]`, `"anidb_episode_ids":[101,` + minInt + `]`, ErrInvalid, "anime[0]: episodes[0].anidb_episode_ids[1] is " + minInt + ", below 1"},
		{"an empty id list", `"anidb_episode_ids":[105]`, `"anidb_episode_ids":[]`, ErrInvalid, "anime[0]: episodes[3] has 0 AniDB episode ids for 1 episodes"},
		{"ids as strings", `"anidb_episode_ids":[105]`, `"anidb_episode_ids":["105"]`, ErrInvalid, `anime[0]: episodes[3].anidb_episode_ids[0]: not an integer`},
		{"ids on a row without AniDB's list", `,"episodes_listed":true`, ``, ErrInvalid, "anime[0]: episodes[0] (regular 1-2): lists AniDB episode ids on a row without episodes_listed"},
		{"episodes_listed false", `"episodes_listed":true`, `"episodes_listed":false`, ErrInvalid, "anime[0]: episodes_listed is present and not true"},
		{
			"a run past last that states tvdb", `"anidb_episode_ids":[105]}`, `"anidb_episode_ids":[105],"tvdb":[{"season":1,"episode":5}]}`, ErrInvalid,
			"anime[0]: episodes[3] (regular 5-5): ends past last.regular 4",
		},
		{"a run past last that states tmdb_movies", `"anidb_episode_ids":[105]}`, `"anidb_episode_ids":[105],"tmdb_movies":[1]}`, ErrInvalid, "anime[0]: episodes[3] (regular 5-5): ends past last.regular 4"},
		{
			"a listed special past last", `{"kind":"regular","start":1,"end":1,"anidb_episode_ids":[900]`, `{"kind":"special","start":1,"end":1,"anidb_episode_ids":[900]`, ErrInvalid,
			"anime[2]: episodes[0] (special 1-1): ends past last.special 0",
		},
		{
			"targets out of order", `{"season":1,"episode":3},{"season":1,"episode":4}`, `{"season":1,"episode":4},{"season":1,"episode":3}`, ErrInvalid,
			"anime[0]: episodes[1] (regular 3-3): tvdb[1] is not after the target before it",
		},
		{
			"a repeated target", `{"season":1,"episode":3},{"season":1,"episode":4}`, `{"season":1,"episode":3},{"season":1,"episode":3,"default":true}`, ErrInvalid,
			"anime[0]: episodes[1] (regular 3-3): tvdb[1] is not after the target before it",
		},
		{
			"targets out of order across series", `"episode_ids":[7101]}]}`, `"episode_ids":[7101]},{"season":0,"episode":2}]}`, ErrInvalid,
			"anime[0]: episodes[6] (special 4-4): tvdb[1] is not after the target before it",
		},
		{
			"the same series, season and episode twice", `"tvdb":[{"series":11,"season":0,"episode":1,`, `"tvdb":[{"series":11,"season":0,"episode":1,"default":true},{"series":11,"season":0,"episode":1,`, ErrInvalid,
			"anime[0]: episodes[6] (special 4-4): tvdb[1] is not after the target before it",
		},
		{"a target's series 0", `{"series":11,`, `{"series":0,`, ErrInvalid, "anime[0]: episodes[6].tvdb[0].series is 0, below 1"},
		{"a target's series the row's tvdb_id", `{"series":11,`, `{"series":10,`, ErrInvalid, "anime[0]: episodes[6] (special 4-4): tvdb[0] names series 10, the row's tvdb_id"},
		{"a target's series a string", `{"series":11,`, `{"series":"11",`, ErrInvalid, `anime[0]: episodes[6].tvdb[0].series: not an integer`},
		{"tvdb [] on a row with no tvdb_id", film, `"anidb_episode_ids":[900],"tvdb":[],"tmdb_movies":[30,31]}`, ErrInvalid, "anime[2]: episodes[0] (regular 1-1): states tvdb [] on a row with no tvdb_id"},
		{
			"a target without series on a row with no tvdb_id", film, `"anidb_episode_ids":[900],"tvdb":[{"season":1,"episode":1},{"series":12,"season":1,"episode":2}],"tmdb_movies":[30,31]}`, ErrInvalid,
			"anime[2]: episodes[0] (regular 1-1): tvdb[0] names no series on a row with no tvdb_id",
		},
		{"precedence: episode 0, below 1 before no episode", `{"season":1,"episode":3}`, `{"season":1,"episode":0}`, ErrInvalid, "anime[0]: episodes[1].tvdb[0].episode is 0, below 1"},
		{"a target without season", `{"season":1,"episode":3}`, `{"episode":3}`, ErrInvalid, "anime[0]: episodes[1].tvdb[0] needs season and episode"},
		{"a target without episode", `{"season":1,"episode":3}`, `{"season":1}`, ErrInvalid, "anime[0]: episodes[1].tvdb[0] needs season and episode"},
		{"precedence: season -1, below 0 before no season", `{"season":1,"episode":3}`, `{"season":-1,"episode":3}`, ErrInvalid, "anime[0]: episodes[1].tvdb[0].season is -1, below 0"},
		{"season null", `{"season":1,"episode":3}`, `{"season":null,"episode":3}`, ErrInvalid, "anime[0]: episodes[1].tvdb[0].season is null"},
		{"default false", `{"season":2,"episode":1,"default":true}`, `{"season":2,"episode":1,"default":false}`, ErrInvalid, "anime[1]: episodes[0].tvdb[0].default is present and not true"},
		{"fewer TVDB episode ids than episodes", `"episode_ids":[7001,7002]`, `"episode_ids":[7001]`, ErrInvalid, "anime[0]: episodes[0].tvdb[0] has 1 TVDB episode ids for 2 episodes"},
		{"more TVDB episode ids than episodes", `"episode_ids":[7001,7002]`, `"episode_ids":[7001,7002,7003]`, ErrInvalid, "anime[0]: episodes[0].tvdb[0] has 3 TVDB episode ids for 2 episodes"},
		{"no TVDB episode id", `"episode_ids":[7005]`, `"episode_ids":[]`, ErrInvalid, "anime[0]: episodes[4].tvdb[0] has 0 TVDB episode ids for 1 episodes"},
		{"a TVDB episode id of 0", `"episode_ids":[7001,7002]`, `"episode_ids":[7001,0]`, ErrInvalid, "anime[0]: episodes[0].tvdb[0].episode_ids[1] is 0, below 1"},
		{"a negative TVDB episode id", `"episode_ids":[7001,7002]`, `"episode_ids":[-7001,7002]`, ErrInvalid, "anime[0]: episodes[0].tvdb[0].episode_ids[0] is -7001, below 1"},
		{"TVDB episode ids as strings", `"episode_ids":[7005]`, `"episode_ids":["7005"]`, ErrInvalid, `anime[0]: episodes[4].tvdb[0].episode_ids[0]: not an integer`},
		{"TVDB episode ids null", `"episode_ids":[7005]`, `"episode_ids":null`, ErrInvalid, "anime[0]: episodes[4].tvdb[0].episode_ids is null"},
		{
			"one TVDB episode with two ids", `"tvdb":[{"season":0,"episode":5}]`, `"tvdb":[{"season":0,"episode":5,"episode_ids":[7006]}]`, ErrInvalid,
			"anime[0]: episodes[8].tvdb[0]: TVDB 10 S0E5 has the episode ids 7005 and 7006",
		},
		{
			"one TVDB episode id on two TVDB episodes", `{"season":1,"episode":3}`, `{"season":1,"episode":3,"episode_ids":[7002]}`, ErrInvalid,
			"anime[0]: episodes[1].tvdb[0]: TVDB episode id 7002 names TVDB 10 S1E2 and TVDB 10 S1E3",
		},
		{
			"one TVDB episode id on two rows' episodes", `"tvdb":[{"season":2,"episode":1,"default":true}]`, `"tvdb":[{"season":2,"episode":1,"episode_ids":[7001,7010],"default":true}]`, ErrInvalid,
			"anime[1]: episodes[0].tvdb[0]: TVDB episode id 7001 names TVDB 10 S1E1 and TVDB 10 S2E1",
		},
		{"a row with only its id", row4, `{"anidb_id":4}`, ErrInvalid, "anime[3]: the row carries nothing besides anidb_id"},
		{"a row with no anidb_id", `"anime":[{"anidb_id":1,`, `"anime":[{"type":"OVA","mal_ids":[9]},{"anidb_id":1,`, ErrInvalid, "anime[0]: anidb_id is missing"},
		{"tvdb_id 0", row4, `{"anidb_id":4,"type":"OVA","tvdb_id":0}`, ErrInvalid, "anime[3]: tvdb_id is 0, below 1"},
		{"precedence: last null, null before empty", row4, `{"anidb_id":4,"type":"OVA","last":null}`, ErrInvalid, "anime[3]: last is null"},
		{"an empty last", row4, `{"anidb_id":4,"type":"OVA","last":{}}`, ErrInvalid, "anime[3]: last is empty"},
		{"an empty run list", row4, `{"anidb_id":4,"type":"OVA","episodes":[]}`, ErrInvalid, "anime[3]: episodes is empty"},
		{"tmdb_movies empty", `"tmdb_movies":[30,31]`, `"tmdb_movies":[]`, ErrInvalid, "anime[2]: episodes[0].tmdb_movies is empty"},
		{"tmdb_movies unsorted", `"tmdb_movies":[30,31]`, `"tmdb_movies":[31,30]`, ErrInvalid, "anime[2]: episodes[0].tmdb_movies is not ascending and unique at 1"},
		{"tmdb_movies repeated", `"tmdb_movies":[30,31]`, `"tmdb_movies":[30,30]`, ErrInvalid, "anime[2]: episodes[0].tmdb_movies is not ascending and unique at 1"},
		{"tmdb_movies with 0", `"tmdb_movies":[30,31]`, `"tmdb_movies":[0,31]`, ErrInvalid, "anime[2]: episodes[0].tmdb_movies[0] is 0, below 1"},
		{"mal_ids empty", `"mal_ids":[3]`, `"mal_ids":[]`, ErrInvalid, "anime[2]: mal_ids is empty"},
		{"mal_ids unsorted", `"mal_ids":[3]`, `"mal_ids":[3,2]`, ErrInvalid, "anime[2]: mal_ids is not ascending and unique at 1"},
		{"mal_ids repeated", `"mal_ids":[3]`, `"mal_ids":[3,3]`, ErrInvalid, "anime[2]: mal_ids is not ascending and unique at 1"},
		{"mal_ids with 0", `"mal_ids":[3]`, `"mal_ids":[0]`, ErrInvalid, "anime[2]: mal_ids[0] is 0, below 1"},
		{"an id past the int range", `"mal_ids":[3]`, `"mal_ids":[99999999999999999999]`, ErrInvalid, "anime[2]: mal_ids[0]: outside this platform's int"},
		{"an unknown type", `"type":"OVA"}`, `"type":"TV\n@x"}`, ErrInvalid, "anime[3]: type is not a type"},
		{"an empty type", `"type":"OVA"}`, `"type":""}`, ErrInvalid, "anime[3]: type is not a type"},
		{"a null member", `"type":"MOVIE",`, `"type":null,`, ErrInvalid, "anime[2]: type is null"},
		{"a wrong JSON type", `"anidb_id":3,`, `"anidb_id":"3",`, ErrInvalid, `anime[2]: anidb_id: not an integer`},
		{"a fractional number", `"anidb_id":3,`, `"anidb_id":3.5,`, ErrInvalid, "anime[2]: anidb_id: not written as an integer"},
		{"an integer written with a fraction", `"anidb_id":3,`, `"anidb_id":3.0,`, ErrInvalid, "anime[2]: anidb_id: not written as an integer"},
		{"an integer written with an exponent", `"anidb_id":3,`, `"anidb_id":3e0,`, ErrInvalid, "anime[2]: anidb_id: not written as an integer"},
		{"a repeated key", row4, `{"anidb_id":4,"type":"OVA","type":"TV"}`, ErrInvalid, "anime[3]: a member name is repeated"},
		{"a case-folded repeated key", row4, `{"anidb_id":4,"type":"OVA","TYPE":"TV"}`, ErrInvalid, "anime[3]: a member name is repeated"},
		{"a key matching only case-insensitively", `{"anilist_id":1,"type":"TV",`, `{"ANILIST_ID":1,"type":"TV",`, ErrInvalid, "entries[0]: anilist_id is missing"},
		{"a number past the format's bound", `"last":{"regular":2}`, `"last":{"regular":1048577}`, ErrInvalid, "anime[1]: last.regular is 1048577, above 1048576"},
		{
			"a TVDB run landing past the format's bound", `"tvdb":[{"season":2,"episode":1,"default":true}]`, `"tvdb":[{"season":2,"episode":1048576,"default":true}]`, ErrInvalid,
			"anime[1]: episodes[0].tvdb[0] lands episode 2 on target episode 1048577, above 1048576",
		},
		{
			"a listed run split in two",
			`{"kind":"regular","start":1,"end":2,"anidb_episode_ids":[101,102],"tvdb":[{"season":1,"episode":1,"episode_ids":[7001,7002]}]}`,
			`{"kind":"regular","start":1,"end":1,"anidb_episode_ids":[101],"tvdb":[{"season":1,"episode":1,"episode_ids":[7001]}]},` +
				`{"kind":"regular","start":2,"end":2,"anidb_episode_ids":[102],"tvdb":[{"season":1,"episode":2,"episode_ids":[7002]}]}`,
			ErrInvalid, "anime[0]: episodes[1] (regular 2-2): continues regular 1-1, so the two are one run",
		},
		{
			"an unlisted run split in two",
			`{"kind":"regular","start":1,"end":2,"tvdb":[{"season":2,"episode":1,"default":true}]}`,
			`{"kind":"regular","start":1,"end":1,"tvdb":[{"season":2,"episode":1,"default":true}]},{"kind":"regular","start":2,"end":2,"tvdb":[{"season":2,"episode":2,"default":true}]}`,
			ErrInvalid, "anime[1]: episodes[1] (regular 2-2): continues regular 1-1, so the two are one run",
		},
		{
			"a run on another series with its movies split in two",
			special4,
			`{"kind":"special","start":3,"end":3,"anidb_episode_ids":[203],"tvdb":[{"series":11,"season":0,"episode":1,"episode_ids":[7100]}],"tmdb_movies":[9]},` +
				`{"kind":"special","start":4,"end":4,"anidb_episode_ids":[204],"tvdb":[{"series":11,"season":0,"episode":2,"episode_ids":[7101]}],"tmdb_movies":[9]}`,
			ErrInvalid, "anime[0]: episodes[7] (special 4-4): continues special 3-3, so the two are one run",
		},
		{"entries out of AniList order", entry1 + "," + entry2, entry2 + "," + entry1, ErrInvalid, "entries[1]: AniList 1 is not after 2"},
		{"a repeated AniList id", `{"anilist_id":2,`, `{"anilist_id":1,`, ErrInvalid, "entries[1]: AniList 1 is not after 1"},
		{"an entry with no anilist_id", `{"anilist_id":1,"type":"TV",`, `{"type":"TV",`, ErrInvalid, "entries[0]: anilist_id is missing"},
		{"precedence: anilist_id 0, below 1 before no anilist_id", `{"anilist_id":3,`, `{"anilist_id":0,`, ErrInvalid, "entries[2]: anilist_id is 0, below 1"},
		{"ids not ascending", `"anidb":[1,2]`, `"anidb":[2,1]`, ErrInvalid, "entries[2]: ids.anidb is not ascending and unique at 1"},
		{"empty ids", `"ids":{"anidb":[1,2]}`, `"ids":{}`, ErrInvalid, "entries[2]: ids is empty"},
		{"empty ids.mal", `"ids":{"mal":[3]}`, `"ids":{"mal":[]}`, ErrInvalid, "entries[3]: ids.mal is empty"},
		{"ids.mal with 0", `"ids":{"mal":[3]}`, `"ids":{"mal":[0]}`, ErrInvalid, "entries[3]: ids.mal[0] is 0, below 1"},
		{"ids.anidb with 0", `"anidb":[1,2]`, `"anidb":[0,2]`, ErrInvalid, "entries[2]: ids.anidb[0] is 0, below 1"},
		{"a part naming no row", `{"anidb_id":3,"kind":"regular"}`, `{"anidb_id":7,"kind":"regular"}`, ErrInvalid, "entries[3]: parts[0]: names AniDB 7, which has no anime row"},
		{"a part with no kind", `{"anidb_id":3,"kind":"regular"}`, `{"anidb_id":3}`, ErrInvalid, "entries[3]: parts[0] needs anidb_id and kind"},
		{"an unknown kind", `{"anidb_id":3,"kind":"regular"}`, `{"anidb_id":3,"kind":"trailer"}`, ErrInvalid, `entries[3]: parts[0].kind is not a kind`},
		{"a part past last", part3, `"kind":"special","start":1,"end":5}`, ErrInvalid, "entries[1]: parts[0]: ends at special 5, past AniDB 1's last 4"},
		{"a part with only an end", part3, `"kind":"special","end":2}`, ErrInvalid, "entries[1]: parts[0] has one of start and end"},
		{"a part starting after its end", part3, `"kind":"special","start":2,"end":1}`, ErrInvalid, "entries[1]: parts[0] starts at 2 after its end 1"},
		{"a combined special", `"kind":"regular","combined":true`, `"kind":"special","combined":true`, ErrInvalid, "entries[4]: parts[0] is combined, so it is regular with no range"},
		{"a combined range", `"kind":"regular","combined":true`, `"kind":"regular","start":1,"end":1,"combined":true`, ErrInvalid, "entries[4]: parts[0] is combined, so it is regular with no range"},
		{"empty parts", `,"parts":[{"anidb_id":3,"kind":"regular"}]`, `,"parts":[]`, ErrInvalid, "entries[3]: parts is empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := decodeEdit(t, good, [2]string{tc.old, tc.new})
			if !errors.Is(err, tc.want) || doc != nil || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("Decode = %v, %v; want %v saying %q", doc, err, tc.want, tc.says)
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
// can retry it, unless what Decode read before the stream ended is already
// refused, such as a version it does not read. A complete body of the
// wrong shape is a refusal. Each case also checks the words that say what
// failed where.
func TestDecodeErrorClasses(t *testing.T) {
	good := encodeSample(t)
	cutAfter := func(s string) string { return good[:strings.Index(good, s)+len(s)] }
	oneRow := cutAfter(`"anime":[`) + `{"anidb_id":1,"type":"TV"}`
	wrapped := fmt.Errorf("body: %w", io.EOF)
	failing := func(s string) io.Reader {
		return io.MultiReader(strings.NewReader(s), iotest.ErrReader(io.ErrClosedPipe))
	}
	for _, tc := range []struct {
		r          io.Reader
		want       error
		name, says string
		lim        Limits
	}{
		{name: "empty", r: strings.NewReader(""), says: "body is empty"},
		{name: "an open brace", r: strings.NewReader("{"), says: "document key: document truncated"},
		{name: "an open brace and a space", r: strings.NewReader("{ "), says: "document key: document truncated"},
		{name: "a cut after version", r: strings.NewReader(`{"version":2`), says: "version: document truncated"},
		{name: "a cut after version's comma", r: strings.NewReader(`{"version":2,`), says: "version: document truncated"},
		{name: "a cut inside a version it does not read", r: strings.NewReader(`{"version":1`), says: "version: document truncated"},
		{name: "a cut after the last row the limit allows", r: strings.NewReader(oneRow), lim: Limits{MaxRows: 1}, says: "anime: document truncated"},
		{name: "a cut inside the first row over the limit", r: strings.NewReader(oneRow + `,{"anidb_id`), lim: Limits{MaxRows: 1}, says: "anime: document truncated"},
		{name: "a read error after the last row the limit allows", r: failing(oneRow + ","), lim: Limits{MaxRows: 1}, says: "anime: " + io.ErrClosedPipe.Error()},
		{name: "a cut after sources", r: strings.NewReader(cutAfter(`"sources"`)), says: "sources: document truncated"},
		{name: "a cut inside a row", r: strings.NewReader(cutAfter(`"anime":[{"anidb_id":1,`)), says: "anime[0]: document truncated"},
		{name: "a cut mid-rune", r: iotest.OneByteReader(strings.NewReader(cutAfter(`"notice":"`) + "\xe7\xbf")), says: "attribution: document truncated"},
		{name: "a read error after the brace", r: failing("{"), says: "document key: " + io.ErrClosedPipe.Error()},
		{name: "a read error after version", r: failing(`{"version":2`), says: "version: " + io.ErrClosedPipe.Error()},
		{name: "a read error mid-document", r: failing(cutAfter(`"mapping":{`)), says: "sources: " + io.ErrClosedPipe.Error()},
		{name: "a read error that wraps io.EOF", r: io.MultiReader(strings.NewReader(cutAfter(`"mapping":{`)), iotest.ErrReader(wrapped)), says: "sources: body: EOF"},
		{name: "a read error that wraps io.EOF after the document", r: io.MultiReader(strings.NewReader(good), iotest.ErrReader(wrapped)), says: "after the document: body: EOF"},
		{name: "a read error with the document's last bytes", r: &lastReader{b: good, err: wrapped}, says: "after the document: body: EOF"},
		{name: "a read error after the document", r: failing(good), says: "after the document: " + io.ErrClosedPipe.Error()},
		{name: "an empty object", r: strings.NewReader("{}"), want: ErrNotDocument, says: "document is empty"},
		{name: "version alone", r: strings.NewReader(`{"version":2}`), want: ErrNotDocument, says: "a member of [generated_at sources attribution anime entries] is missing"},
		{name: "no entries", r: strings.NewReader(good[:strings.Index(good, `,"entries"`)] + "}"), want: ErrNotDocument, says: "a member of [generated_at sources attribution anime entries] is missing"},
		{name: "an array", r: strings.NewReader("[1]"), want: ErrNotDocument, says: "document: starts with [, not {"},
		{name: "null", r: strings.NewReader("null"), want: ErrNotDocument, says: "document is null"},
		{
			name: "one byte over the cap", r: strings.NewReader(good), lim: Limits{MaxDocumentBytes: int64(len(good)) - 1}, want: ErrTooLarge,
			says: fmt.Sprintf("document over %d bytes", len(good)-1),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Decode(tc.r, tc.lim)
			if err == nil || doc != nil || Refusal(err) != tc.want || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("Decode = %v, %v; want an error Refusal reads as %v, saying %q", doc, err, tc.want, tc.says)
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

// A rune split across reads is still UTF-8.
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
		"an escaped lone surrogate":             swap(`"notice":"a`, `"notice":"\ud800a`),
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

// However the bytes arrive, a broken document gets one answer.
func TestDecodeAnswersAlikeWholeAndByteByByte(t *testing.T) {
	body := []byte("{\"version\":000000000000000\x83")
	_, whole := Decode(bytes.NewReader(body), Limits{})
	_, byByte := Decode(iotest.OneByteReader(bytes.NewReader(body)), Limits{})
	if Refusal(whole) != ErrNotDocument || Refusal(byByte) != ErrNotDocument {
		t.Errorf("Decode = %v whole and %v byte by byte, want ErrNotDocument for both", whole, byByte)
	}
}

// A member Decode does not know is skipped, but a name repeated in it is
// refused as in any other.
func TestDecodeRefusesARepeatInAMemberItDoesNotKnow(t *testing.T) {
	good := encodeSample(t)
	for name, tc := range map[string]struct {
		future string
		want   error
	}{
		"the same name":             {`{"a":[{"b":1,"b":2}]}`, ErrInvalid},
		"another case":              {`{"a":[{"b":1,"B":2}]}`, ErrInvalid},
		"a fold beyond ASCII":       {`{"k":1,"\u212a":2}`, ErrInvalid},
		"the same name, two levels": {`{"a":{"a":{"a":1}},"b":["a","a"]}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Decode(strings.NewReader(strings.Replace(good, `{"version":2,`, `{"version":2,"future":`+tc.future+`,`, 1)), Limits{})
			if Refusal(err) != tc.want || tc.want == nil && err != nil {
				t.Errorf("Decode = %v, want %v", err, tc.want)
			}
		})
	}
}

// No error quotes text of the document it refuses: it names the place.
func TestDecodeErrorsQuoteNothing(t *testing.T) {
	const mark = "quoted-mark"
	good := encodeSample(t)
	for name, edit := range map[string][2]string{
		"a first member":                    {`{"version":2,`, `{"` + mark + `":1,"version":2,`},
		"a version":                         {`"version":2`, `"version":"` + mark + `"`},
		"a syntax error in an unknown name": {`{"version":2,`, `{"version":2,"` + mark + `":?,`},
		"a malformed escape":                {`{"version":2,`, `{"version":2,"` + mark + `\u00zz":1,`},
		"an unknown name twice":             {`{"version":2,`, `{"version":2,"` + mark + `":1,"` + mark + `":2,`},
		"a name twice in an unknown member": {`{"version":2,`, `{"version":2,"` + mark + `":{"` + mark + `":1,"` + mark + `":2},`},
		"a name twice in a row":             {`"type":"OVA"}`, `"` + mark + `":1,"` + mark + `":2}`},
		"an id":                             {`"mal_ids":[3]`, `"mal_ids":["` + mark + `"]`},
		"a type":                            {`"type":"OVA"}`, `"type":"` + mark + `"}`},
		"a kind":                            {`{"anidb_id":3,"kind":"regular"}`, `{"anidb_id":3,"kind":"` + mark + `"}`},
		"a time":                            {`"generated_at":"2026-10-05T00:00:00Z"`, `"generated_at":"` + mark + `"`},
		"a date":                            {`"titles_dump":"2026-10-04"`, `"titles_dump":"` + mark + `"`},
		"a licence":                         {`"license":"ODbL-1.0"`, `"license":"` + mark + `"`},
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Count(good, edit[0]) != 1 {
				t.Fatalf("Setup: the sample holds %q other than once", edit[0])
			}
			body := strings.Replace(good, edit[0], edit[1], 1)
			if _, err := Decode(strings.NewReader(body), Limits{}); Refusal(err) == nil || strings.Contains(err.Error(), mark) {
				t.Errorf("Decode = %v, want a refusal that quotes nothing", err)
			}
			_, err := Decode(strings.NewReader(body[:strings.Index(body, mark)+len(mark)]), Limits{})
			if err == nil || strings.Contains(err.Error(), mark) {
				t.Errorf("Decode of the document cut there = %v, want an error that quotes nothing", err)
			}
		})
	}
	good = example3(t)
	for name, edit := range map[string][2]string{
		"an order's type": {`"orders":[{"type":"official"`, `"orders":[{"type":"` + mark + `"`},
		"an order's rule": {`"type":"dvd","id":2`, `"type":"` + mark + `","id":1`},
		"records":         {`"records":"aired"`, `"records":"` + mark + `"`},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeEdit(t, good, edit); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), mark) {
				t.Errorf("Decode = %v, want ErrInvalid that quotes nothing", err)
			}
		})
	}
}

// lastReader returns b and err in one read, then io.EOF.
type lastReader struct {
	err error
	b   string
}

func (l *lastReader) Read(p []byte) (int, error) {
	n := copy(p, l.b)
	l.b = l.b[n:]
	switch {
	case n == 0:
		return 0, io.EOF
	case l.b == "":
		return n, l.err
	}
	return n, nil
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

// episodeBudget.add refuses a sum past the limit without wrapping past an
// int: on a 32-bit int 4,096 parts of 1<<20 episodes would wrap.
func TestEpisodeBudgetCannotWrap(t *testing.T) {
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
			b := episodeBudget{named: tc.named, limit: tc.limit}
			if ok := b.add(tc.n); b.named != tc.want || ok != tc.ok {
				t.Errorf("episodeBudget{named: %d, limit: %d}.add(%d) = %t, named %d; want %t, named %d", tc.named, tc.limit, tc.n, ok, b.named, tc.ok, tc.want)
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
