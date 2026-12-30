package mapread

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"reflect"
	"slices"
	"testing"
)

func censusSample() *Document {
	return &Document{
		Version: 2, GeneratedAt: "2026-10-05T00:00:00Z",
		Anime: []Anime{
			{AniDBID: 2, TVDBID: 3, Last: Last{Regular: 12, Special: 2}, EpisodesListed: true, Episodes: []Run{
				{Kind: Regular, Start: 1, End: 10, AniDBEpisodeIDs: []int{21, 22, 23, 24, 25, 26, 27, 28, 29, 30}, TVDB: targets(at(1, 1))},
				{Kind: Regular, Start: 11, End: 12, TVDB: targets()},
				{Kind: Special, Start: 1, End: 2, TMDBMovies: []int{5, 6}, TMDBTV: &[]TMDBTarget{{Show: 9, Season: 0, Episode: 1, EpisodeIDs: []int{91, 92}}}},
			}},
			{AniDBID: 8, Last: Last{Special: 1}, Episodes: []Run{
				{Kind: Special, Start: 1, End: 1, TVDB: targets(Target{Series: 4, Season: 0, Episode: 1, EpisodeIDs: []int{41}}, Target{Series: 5, Season: 1, Episode: 1, EpisodeIDs: []int{51}}, on(6, 1, 1))},
			}},
			{AniDBID: 9, Type: "MOVIE"},
			{AniDBID: 10, TVDBID: 11, Type: "MOVIE"},
		},
		Entries: []Entry{
			{AniListID: 1, Parts: []Part{{AniDBID: 2, Kind: Regular}}},
			{AniListID: 3},
			{AniListID: 4, IDs: &IDs{MAL: []int{7}}, Parts: []Part{{AniDBID: 9, Kind: Regular}}},
		},
	}
}

func TestCensusOf(t *testing.T) {
	want := Census{Entries: 3, EntriesWithParts: 2, RowsOnTVDB: 3, EpisodesOnTVDB: 11, EpisodesWithMovies: 2, AniDBEpisodeIDs: 10, TVDBEpisodeIDs: 2, EpisodesOnTMDBTV: 2}
	if got := CensusOf(censusSample()); got != want {
		t.Errorf("CensusOf = %+v, want %+v", got, want)
	}
	onlyOrderOnly, err := decodeEdit(t, example3(t),
		[2]string{
			`"tvdb_id":600,"last":{"regular":1},"episodes":[` + ex3Run200,
			`"last":{"regular":1},"episodes_listed":true,"episodes":[{"kind":"regular","start":1,"end":1,"anidb_episode_ids":[2001],"tvdb_order_only":[{"series":500,"episode_ids":[9102]}]}`,
		},
		[2]string{`,` + ex3Row600, ``},
		[2]string{ex3AltOrder, ex3AltMore},
	)
	if err != nil {
		t.Fatalf("Setup: the example with row 200 on order-only records alone: %v", err)
	}
	if got := CensusOf(onlyOrderOnly).RowsOnTVDB; got != 1 {
		t.Errorf("CensusOf(row 200 with only order-only records).RowsOnTVDB = %d, want 1 (row 100)", got)
	}
}

// censusTags are Census's json member names in field order.
func censusTags(t *testing.T) []string {
	t.Helper()
	typ := reflect.TypeFor[Census]()
	tags := make([]string, typ.NumField())
	for i := range tags {
		tags[i] = typ.Field(i).Tag.Get("json")
	}
	return tags
}

func TestCensusPopulationsMatchTheJSONNames(t *testing.T) {
	names := make([]string, len(populations))
	for i, p := range populations {
		names[i] = p.name
	}
	if tags := censusTags(t); !slices.Equal(names, tags) {
		t.Fatalf("populations = %q, want the json tags %q", names, tags)
	}
	// Each accessor reads its own field: set field i alone and only
	// population i sees it.
	for i := range populations {
		var c Census
		reflect.ValueOf(&c).Elem().Field(i).SetInt(7)
		for j, p := range populations {
			want := 0
			if i == j {
				want = 7
			}
			if got := p.of(&c); got != want {
				t.Errorf("population %s reads %d of a census with only %s set, want %d", p.name, got, populations[i].name, want)
			}
		}
	}
}

func TestCensusJSON(t *testing.T) {
	c := Census{Entries: 1, EntriesWithParts: 2, RowsOnTVDB: 3, EpisodesOnTVDB: 4, EpisodesWithMovies: 5, AniDBEpisodeIDs: 6, TVDBEpisodeIDs: 7, EpisodesOnTMDBTV: 8}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"entries":1,"entries_with_parts":2,"rows_on_tvdb":3,"episodes_on_tvdb":4,"episodes_with_movies":5,"anidb_episode_ids":6,"tvdb_episode_ids":7,"episodes_on_tmdb_tv":8}`
	if string(b) != want {
		t.Errorf("Marshal = %s, want %s", b, want)
	}
	var back Census
	if err := json.Unmarshal(b, &back); err != nil || back != c {
		t.Errorf("Unmarshal = %+v, %v, want %+v", back, err, c)
	}
}

// filled is a census holding n in every population.
func filled(n int) Census {
	var c Census
	for i := range reflect.TypeFor[Census]().NumField() {
		reflect.ValueOf(&c).Elem().Field(i).SetInt(int64(n))
	}
	return c
}

// with is c holding n in the population named name.
func with(t *testing.T, c Census, name string, n int) Census {
	t.Helper()
	i := slices.Index(censusTags(t), name)
	if i < 0 {
		t.Fatalf("no population %q", name)
	}
	reflect.ValueOf(&c).Elem().Field(i).SetInt(int64(n))
	return c
}

// wantShrink checks err is the *ShrinkError want, matching ErrShrunk and no
// refusal.
func wantShrink(t *testing.T, err error, want *ShrinkError) {
	t.Helper()
	if want == nil {
		if err != nil {
			t.Errorf("err = %v, want nil", err)
		}
		return
	}
	var se *ShrinkError
	if !errors.Is(err, ErrShrunk) || !errors.As(err, &se) {
		t.Fatalf("err = %v, want a *ShrinkError matching ErrShrunk", err)
	}
	if *se != *want {
		t.Errorf("ShrinkError = %+v, want %+v", *se, *want)
	}
	if r := Refusal(err); r != nil {
		t.Errorf("Refusal(%v) = %v, want nil: a shrink judges a publish, not a download", err, r)
	}
}

func TestCheckShrink(t *testing.T) {
	for _, name := range censusTags(t) {
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				label      string
				prev, cur  int
				accept     bool
				wantFailed bool
				extinct    bool
			}{
				{label: "exactly 90 %", prev: 100, cur: 90},
				{label: "one under 90 %", prev: 100, cur: 89, wantFailed: true},
				{label: "one under 90 % with the override", prev: 100, cur: 89, accept: true},
				{label: "10 to 9", prev: 10, cur: 9},
				{label: "10 to 8", prev: 10, cur: 8, wantFailed: true},
				{label: "1 to 0", prev: 1, cur: 0, wantFailed: true, extinct: true},
				{label: "1 to 0 with the override", prev: 1, cur: 0, accept: true, wantFailed: true, extinct: true},
				{label: "100 to 0 with the override", prev: 100, cur: 0, accept: true, wantFailed: true, extinct: true},
				{label: "0 to 0", prev: 0, cur: 0},
				{label: "grown", prev: 100, cur: 1000},
			} {
				t.Run(tc.label, func(t *testing.T) {
					prev := with(t, filled(100), name, tc.prev)
					cur := with(t, filled(100), name, tc.cur)
					var want *ShrinkError
					if tc.wantFailed {
						want = &ShrinkError{Population: name, Was: tc.prev, Now: tc.cur, Extinct: tc.extinct}
					}
					wantShrink(t, cur.CheckShrink(prev, tc.accept), want)
				})
			}
		})
	}
}

func TestCheckShrinkNamesTheFirstFailingPopulation(t *testing.T) {
	names := censusTags(t)
	for i, first := range names {
		cur := filled(100)
		for _, name := range names[i:] {
			cur = with(t, cur, name, 50)
		}
		wantShrink(t, cur.CheckShrink(filled(100), false), &ShrinkError{Population: first, Was: 100, Now: 50})
	}
	// Extinction later in field order wins over a partial shrink the
	// override accepts earlier.
	cur := with(t, with(t, filled(100), "entries", 50), "anidb_episode_ids", 0)
	wantShrink(t, cur.CheckShrink(filled(100), true), &ShrinkError{Population: "anidb_episode_ids", Was: 100, Now: 0, Extinct: true})
}

// A count near the int's top is judged without wrapping: an unchanged count
// passes, and so does the least count that keeps KeepPercent, computed apart
// in big integers, while one fewer fails. A hundredfold of MaxInt/95 wraps
// and its 90-fold does not, on 32- and 64-bit ints alike.
func TestCheckShrinkNearTheIntTop(t *testing.T) {
	for _, was := range []int{math.MaxInt / 95, math.MaxInt} {
		least := new(big.Int).Mul(big.NewInt(int64(was)), big.NewInt(KeepPercent))
		n := int(least.Add(least, big.NewInt(99)).Quo(least, big.NewInt(100)).Int64())
		prev := filled(was)
		wantShrink(t, filled(was).CheckShrink(prev, false), nil)
		wantShrink(t, filled(n).CheckShrink(prev, false), nil)
		wantShrink(t, filled(n-1).CheckShrink(prev, false), &ShrinkError{Population: "entries", Was: was, Now: n - 1})
	}
}

func TestCheckFloors(t *testing.T) {
	floors := Census{Entries: 10000, EntriesWithParts: 6500, RowsOnTVDB: 3500, EpisodesOnTVDB: 70000, EpisodesWithMovies: 1400, AniDBEpisodeIDs: 145000, TVDBEpisodeIDs: 70000, EpisodesOnTMDBTV: 60000}
	wantShrink(t, floors.CheckFloors(floors), nil)
	wantShrink(t, filled(1_000_000).CheckFloors(floors), nil)
	wantShrink(t, Census{}.CheckFloors(Census{}), nil)
	for i, name := range censusTags(t) {
		floor := populations[i].of(&floors)
		t.Run(name, func(t *testing.T) {
			wantShrink(t, with(t, floors, name, floor-1).CheckFloors(floors), &ShrinkError{Population: name, Was: floor, Now: floor - 1, Floor: true})
			wantShrink(t, with(t, floors, name, 0).CheckFloors(floors), &ShrinkError{Population: name, Was: floor, Now: 0, Floor: true, Extinct: true})
		})
	}
	all := with(t, with(t, floors, "rows_on_tvdb", 1), "episodes_with_movies", 1)
	wantShrink(t, all.CheckFloors(floors), &ShrinkError{Population: "rows_on_tvdb", Was: 3500, Now: 1, Floor: true})
}

func TestShrinkErrorText(t *testing.T) {
	for _, tc := range []struct {
		err  ShrinkError
		want string
	}{
		{ShrinkError{Population: "rows_on_tvdb", Was: 100, Now: 0, Extinct: true}, "mapread: census shrank: rows_on_tvdb went from 100 to 0"},
		{ShrinkError{Population: "entries", Was: 100, Now: 89}, "mapread: census shrank: entries fell from 100 to 89, under 90 % of the release it replaces"},
		{ShrinkError{Population: "entries", Was: 10000, Now: 9999, Floor: true}, "mapread: census shrank: entries is 9999, under its floor 10000"},
		{ShrinkError{Population: "entries", Was: 10000, Now: 0, Floor: true, Extinct: true}, "mapread: census shrank: entries is 0, under its floor 10000"},
	} {
		if got := tc.err.Error(); got != tc.want {
			t.Errorf("Error() = %q, want %q", got, tc.want)
		}
	}
}
