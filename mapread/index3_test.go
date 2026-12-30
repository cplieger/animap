package mapread

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// example3Index indexes the version 3 example with old replaced by new
// once, or as it is when old is "".
func example3Index(t *testing.T, old, new string) *Index {
	t.Helper()
	good := example3(t)
	doc, err := Decode(strings.NewReader(good), DefaultLimits())
	if old != "" {
		doc, err = decodeEdit(t, good, [2]string{old, new})
	}
	if err != nil {
		t.Fatalf("Decode = %v", err)
	}
	return NewIndex(doc)
}

// The TMDB TV lookups answer from tmdb_tv, the show of a target with no
// show being the row's tmdb_tv_id.
func TestTMDBTVLookups(t *testing.T) {
	x := example3Index(t, "", "")
	regular := func(n int) []Landing { return []Landing{landing(100, Regular, n, 1000+n, false)} }
	for _, tc := range []struct {
		name string
		got  any
		want any
	}{
		{"AtTMDBTV of a target", x.AtTMDBTV(TMDBEpisode{800, 1, 2}), regular(2)},
		{"AtTMDBTV of an episode no target names", x.AtTMDBTV(TMDBEpisode{800, 1, 9}), []Landing(nil)},
		{"AtTMDBTV of another show", x.AtTMDBTV(TMDBEpisode{801, 1, 1}), []Landing(nil)},
		{"AtTMDBTVEpisodeID of a target's id", x.AtTMDBTVEpisodeID(50003), regular(3)},
		{"AtTMDBTVEpisodeID of a TVDB record", x.AtTMDBTVEpisodeID(9001), []Landing(nil)},
		{"AtTMDBTVEpisodeID of 0", x.AtTMDBTVEpisodeID(0), []Landing(nil)},
		{"TMDBTVShow of the row's show", x.TMDBTVShow(800), []TMDBSpan{{TMDBEpisode{800, 1, 1}, TMDBEpisode{800, 1, 3}, 100}}},
		{"TMDBTVShow of a show nothing names", x.TMDBTVShow(900), []TMDBSpan(nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !reflect.DeepEqual(tc.got, tc.want) {
				t.Errorf("got %+v, want %+v", tc.got, tc.want)
			}
		})
	}
}

// Episode states TMDB TV on a version 3 index in the three states, and not
// at all on a version 2 one.
func TestEpisodeTMDBTV(t *testing.T) {
	x := example3Index(t, "", "")
	for _, tc := range []struct {
		want *TMDBStatement
		name string
		ref  Ref
	}{
		{&TMDBStatement{Placements: []TMDBPlacement{{TMDBEpisode: TMDBEpisode{800, 1, 1}, ID: 50001}}, State: Lands}, "a run's target", Ref{AniDB: 100, Kind: Regular, Number: 1}},
		{&TMDBStatement{State: Nowhere}, "tmdb_tv []", Ref{AniDB: 100, Kind: Special, Number: 1}},
		{&TMDBStatement{State: Unstated}, "no tmdb_tv on a row with tmdb_tv_id", Ref{AniDB: 100, Kind: Special, Number: 2}},
		{&TMDBStatement{State: Unstated}, "no tmdb_tv on a row with no tmdb_tv_id", Ref{AniDB: 200, Kind: Regular, Number: 1}},
		{&TMDBStatement{State: Unstated}, "an episode no run covers", Ref{AniDB: 100, Kind: Other, Number: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if ep, _ := x.Episode(tc.ref); !reflect.DeepEqual(ep.TMDBTV, tc.want) {
				t.Errorf("Episode(%+v).TMDBTV = %+v, want %+v", tc.ref, ep.TMDBTV, tc.want)
			}
		})
	}
	uncovered := example3Index(t, `"last":{"regular":1},"episodes":[`+ex3Run200+`]`, `"last":{"regular":2},"episodes":[`+ex3Run200+`]`)
	if ep, ok := uncovered.Episode(Ref{AniDB: 200, Kind: Regular, Number: 2}); !ok || !reflect.DeepEqual(ep.TMDBTV, &TMDBStatement{State: Unstated}) {
		t.Errorf("Episode of an uncovered episode on a row with no tmdb_tv_id = %+v, %t; want Unstated", ep.TMDBTV, ok)
	}
	if ep, ok := NewIndex(sample()).Episode(Ref{AniDB: 1, Kind: Regular, Number: 1}); !ok || ep.TMDBTV != nil {
		t.Errorf("Episode on a version 2 index = %+v, %t; want no TMDB TV statement", ep.TMDBTV, ok)
	}
}

// TMDBTVShow answers each anime on a show by its first episode there, then
// AniDB id, whatever the row order.
func TestTMDBTVShowOrder(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		want         []TMDBSpan
	}{
		{"an anime starting earlier on the show comes first", `{"show":800,"season":0,"episode":5,"episode_ids":[60005]}`, []TMDBSpan{
			{TMDBEpisode{800, 0, 5}, TMDBEpisode{800, 0, 5}, 200}, {TMDBEpisode{800, 1, 1}, TMDBEpisode{800, 1, 3}, 100},
		}},
		{"two anime starting on one episode come by AniDB id", `{"show":800,"season":1,"episode":1,"episode_ids":[50001]}`, []TMDBSpan{
			{TMDBEpisode{800, 1, 1}, TMDBEpisode{800, 1, 3}, 100}, {TMDBEpisode{800, 1, 1}, TMDBEpisode{800, 1, 1}, 200},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := example3Index(t, ex3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1}],"tmdb_tv":[`+tc.target+`]}`)
			if got := x.TMDBTVShow(800); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("TMDBTVShow(800) = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The order lookups read the table: Orders a row, InOrder a record's slots
// in an order, AtOrderSlot the episodes on an order's slot with the record
// each comes by, and OrderOnly an episode's order-only records.
func TestOrderLookups(t *testing.T) {
	x := example3Index(t, "", "")
	doc := x.doc
	only := Landing{AniDBEpisode: anidbEpisode(100, Regular, 2, 1002), OrderOnly: true}
	for _, tc := range []struct {
		name string
		got  any
		want any
	}{
		{"InOrder of a record in the official order", x.InOrder(500, "official", 9000), []OrderSlot{{0, 1}}},
		{"InOrder of a record in the DVD order", x.InOrder(500, "dvd", 9000), []OrderSlot{{2, 2}}},
		{"InOrder of an order-only record", x.InOrder(500, "alternate", 9101), []OrderSlot{{1, 2}}},
		{"InOrder of a record the order drops", x.InOrder(500, "dvd", 9101), []OrderSlot(nil)},
		{"InOrder of an order the row lacks", x.InOrder(500, "absolute", 9001), []OrderSlot(nil)},
		{"InOrder on a dead row", x.InOrder(600, "official", 9001), []OrderSlot(nil)},
		{"AtOrderSlot of a target's record", x.AtOrderSlot("dvd", TVDBEpisode{500, 1, 2}), []OrderLanding{{landing(100, Regular, 2, 1002, false), 9002}}},
		{"AtOrderSlot of a special's record", x.AtOrderSlot("dvd", TVDBEpisode{500, 2, 2}), []OrderLanding{{landing(100, Special, 1, 1011, false), 9000}}},
		{"AtOrderSlot of an order-only record", x.AtOrderSlot("alternate", TVDBEpisode{500, 1, 2}), []OrderLanding{{only, 9101}}},
		{"AtOrderSlot of a slot the order lacks", x.AtOrderSlot("official", TVDBEpisode{500, 9, 9}), []OrderLanding(nil)},
		{"AtOrderSlot on a dead row", x.AtOrderSlot("official", TVDBEpisode{600, 1, 1}), []OrderLanding(nil)},
		{"AtOrderSlot of a regional order with no runs", x.AtOrderSlot("regional", TVDBEpisode{500, 1, 1}), []OrderLanding(nil)},
		{"OrderOnly of an episode with one", x.OrderOnly(Ref{AniDB: 100, Kind: Regular, Number: 2}), []TVDBRecord{{500, 9101}}},
		{"OrderOnly of an episode with none", x.OrderOnly(Ref{AniDB: 100, Kind: Regular, Number: 1}), []TVDBRecord(nil)},
		{"OrderOnly of an anime with no row", x.OrderOnly(Ref{AniDB: 9, Kind: Regular, Number: 1}), []TVDBRecord(nil)},
		{"AtTVDBEpisodeID of a target's record", x.AtTVDBEpisodeID(9001), []Landing{landing(100, Regular, 1, 1001, false)}},
		{"AtTVDBEpisodeID of an order-only record", x.AtTVDBEpisodeID(9101), []Landing{only}},
		{"AtTVDBEpisodeID of a season id", x.AtTVDBEpisodeID(7001), []Landing(nil)},
		{"AtTVDB of a default target with no ids", x.AtTVDB(TVDBEpisode{500, 0, 2}), []Landing{landing(100, Special, 2, 1012, true)}},
		{"Series of a live row", x.Series(500), []Span{{TVDBEpisode{500, 1, 1}, TVDBEpisode{500, 1, 3}, 100, true}}},
		{"Series of a dead row", x.Series(600), []Span{{TVDBEpisode{600, 1, 1}, TVDBEpisode{600, 1, 1}, 200, true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !reflect.DeepEqual(tc.got, tc.want) {
				t.Errorf("got %+v, want %+v", tc.got, tc.want)
			}
		})
	}
	for i, series := range []int{500, 600} {
		if got, ok := x.Orders(series); !ok || !reflect.DeepEqual(got, doc.TVDB[i]) {
			t.Errorf("Orders(%d) = %+v, %t; want its row", series, got, ok)
		}
	}
	if got, ok := x.Orders(499); ok || !reflect.DeepEqual(got, SeriesOrders{}) {
		t.Errorf("Orders(499) = %+v, %t; want none", got, ok)
	}
}

// InOrder gives every slot an order places a record at, as TVDB's orders
// do for a record they repeat (series 255289 places one at three slots).
func TestInOrderRepeatedRecord(t *testing.T) {
	x := example3Index(t, ex3Regional,
		`{"type":"regional","id":5,"name":"Regional Order","records":"aired","seasons":[{"season":1,"ids":[7004],"episodes":2},{"season":3,"episodes":1}],`+
			`"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9001]},{"season":3,"episode":1,"episode_ids":[9001]}]}`)
	if got, want := x.InOrder(500, "regional", 9001), []OrderSlot{{1, 1}, {1, 2}, {3, 1}}; !reflect.DeepEqual(got, want) {
		t.Errorf("InOrder(regional, 9001) = %+v, want %+v", got, want)
	}
	if got, want := x.AtOrderSlot("regional", TVDBEpisode{500, 1, 2}), []OrderLanding{{landing(100, Regular, 1, 1001, false), 9001}}; !reflect.DeepEqual(got, want) {
		t.Errorf("AtOrderSlot(regional S1E2) = %+v, want %+v", got, want)
	}
}

// AtOrderSlot answers each record of a slot several records share, by
// record id, with the record each episode comes by.
func TestAtOrderSlotSharedSlot(t *testing.T) {
	x := example3Index(t, `{"season":2,"episode":1,"episode_ids":[9003,9000]}`,
		`{"season":2,"episode":1,"episode_ids":[9000]},{"season":2,"episode":1,"episode_ids":[9003]}`)
	want := []OrderLanding{{landing(100, Special, 1, 1011, false), 9000}, {landing(100, Regular, 3, 1003, false), 9003}}
	if got := x.AtOrderSlot("dvd", TVDBEpisode{500, 2, 1}); !reflect.DeepEqual(got, want) {
		t.Errorf("AtOrderSlot(dvd S2E1) = %+v, want %+v", got, want)
	}
	if got := x.AtOrderSlot("dvd", TVDBEpisode{500, 2, 2}); got != nil {
		t.Errorf("AtOrderSlot(dvd S2E2) = %+v, want nil", got)
	}
}

// The version 3 lookups answer nothing on a version 2 index.
func TestVersion3LookupsOnVersion2(t *testing.T) {
	x := NewIndex(sample())
	if _, ok := x.Orders(10); ok {
		t.Error("Orders(10) = true on a version 2 index")
	}
	for name, got := range map[string]any{
		"AtTMDBTV":          x.AtTMDBTV(TMDBEpisode{10, 1, 1}),
		"AtTMDBTVEpisodeID": x.AtTMDBTVEpisodeID(7001),
		"TMDBTVShow":        x.TMDBTVShow(10),
		"InOrder":           x.InOrder(10, "official", 7001),
		"AtOrderSlot":       x.AtOrderSlot("official", TVDBEpisode{10, 1, 1}),
		"OrderOnly":         x.OrderOnly(Ref{AniDB: 1, Kind: Regular, Number: 1}),
	} {
		if !reflect.ValueOf(got).IsNil() {
			t.Errorf("%s = %+v on a version 2 index, want nil", name, got)
		}
	}
}

// A version 3 result is the caller's: changing it leaves the index as it
// was.
func TestVersion3LookupsReturnCopies(t *testing.T) {
	x := example3Index(t, "", "")
	want := example3Index(t, "", "")
	rows, _ := x.Orders(500)
	rows.Orders[1].Episodes[0].EpisodeIDs[0] = 1
	rows.Orders[1].Seasons[0].IDs[0] = 1
	a, _ := x.Anime(100)
	(*a.Episodes[0].TMDBTV)[0].EpisodeIDs[0] = 1
	(*a.Episodes[0].TMDBTV)[0].Season = 9
	a.Episodes[1].TVDBOrderOnly[0].EpisodeIDs[0] = 1
	ep, _ := x.Episode(Ref{AniDB: 100, Kind: Regular, Number: 1})
	ep.TMDBTV.Placements[0].ID = 1
	x.OrderOnly(Ref{AniDB: 100, Kind: Regular, Number: 2})[0].ID = 1
	x.AtTVDBEpisodeID(9101)[0].Number = 9
	x.InOrder(500, "dvd", 9001)[0].Season = 9
	if !reflect.DeepEqual(x.doc, want.doc) {
		t.Error("the index's document changed with a result")
	}
	if got, _ := x.Episode(Ref{AniDB: 100, Kind: Regular, Number: 1}); got.TMDBTV.Placements[0].ID != 50001 {
		t.Errorf("Episode(regular 1) after editing a result = %+v", got.TMDBTV)
	}
	if got := x.AtTVDBEpisodeID(9101); got[0].Number != 2 {
		t.Errorf("AtTVDBEpisodeID(9101) after editing a result = %+v", got)
	}
	if got := x.OrderOnly(Ref{AniDB: 100, Kind: Regular, Number: 2}); !reflect.DeepEqual(got, []TVDBRecord{{500, 9101}}) {
		t.Errorf("OrderOnly(regular 2) after editing a result = %+v", got)
	}
	if got := x.InOrder(500, "dvd", 9001); !reflect.DeepEqual(got, []OrderSlot{{1, 1}}) {
		t.Errorf("InOrder(dvd, 9001) after editing a result = %+v", got)
	}
	gotRows, _ := x.Orders(500)
	if wantRows, _ := want.Orders(500); !reflect.DeepEqual(gotRows, wantRows) {
		t.Errorf("Orders(500) after editing a result = %+v", gotRows)
	}
	gotAnime, _ := x.Anime(100)
	if wantAnime, _ := want.Anime(100); !reflect.DeepEqual(gotAnime, wantAnime) {
		t.Errorf("Anime(100) after editing a result = %+v", gotAnime)
	}
}

// ContentHash covers the table: a document differing only there hashes
// apart.
func TestContentHashCoversTheTable(t *testing.T) {
	good := example3(t)
	hash := func(body string) string {
		t.Helper()
		doc, err := Decode(strings.NewReader(body), DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		h, err := ContentHash(doc)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if hash(good) == hash(strings.Replace(good, `"name":"Regional Order"`, `"name":"Regional"`, 1)) {
		t.Error("ContentHash is alike for documents whose tables differ")
	}
}

// A share reaches every lookup that places an AniDB episode, and leaves the
// episode in it; version 3 alone has it, and Encode writes it back.
func TestShare(t *testing.T) {
	good := example3(t)
	body := strings.NewReplacer(
		ex3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"series":500,"season":1,"episode":1,"episode_ids":[9001],"share":"repeat"}],"tmdb_movies":[30],"tmdb_movies_share":"part"}`,
		`"tvdb":[{"season":0,"episode":2,"default":true}]`, `"tvdb":[{"season":0,"episode":2,"default":true,"share":"part"}]`,
		ex3TMDB2, `"tmdb_tv":[{"season":1,"episode":2,"episode_ids":[50002],"share":"repeat"}]`,
	).Replace(good)
	doc, err := Decode(strings.NewReader(body), DefaultLimits())
	if err != nil {
		t.Fatalf("Decode = %v", err)
	}
	if got, err := Encode(doc); err != nil || string(got) != body {
		t.Errorf("Encode = %s, %v; want %s", got, err, body)
	}
	x := NewIndex(doc)
	repeat, special := landing(200, Regular, 1, 0, false), landing(100, Special, 2, 1012, true)
	repeat.Share, special.Share = ShareRepeat, SharePart
	film := landing(200, Regular, 1, 0, false)
	film.Share = SharePart
	whole, again := landing(100, Regular, 1, 1001, false), landing(100, Regular, 2, 1002, false)
	again.Share = ShareRepeat
	onTMDB, _ := x.Episode(Ref{AniDB: 100, Kind: Regular, Number: 2})
	ep, _ := x.Episode(Ref{AniDB: 200, Kind: Regular, Number: 1})
	other, _ := x.Episode(Ref{AniDB: 100, Kind: Regular, Number: 1})
	for _, tc := range []struct {
		name string
		got  any
		want any
	}{
		{"AtTVDB of a slot with a whole and a repeat", x.AtTVDB(TVDBEpisode{500, 1, 1}), []Landing{whole, repeat}},
		{"AtTVDBEpisodeID of the same", x.AtTVDBEpisodeID(9001), []Landing{whole, repeat}},
		{"AtTVDB of a part by default", x.AtTVDB(TVDBEpisode{500, 0, 2}), []Landing{special}},
		{"AtOrderSlot of the same record", x.AtOrderSlot("dvd", TVDBEpisode{500, 1, 1}), []OrderLanding{{whole, 9001}, {repeat, 9001}}},
		{"AtTMDBMovie of a film in parts", x.AtTMDBMovie(30), []Landing{film}},
		{"AtTMDBTV of a whole", x.AtTMDBTV(TMDBEpisode{800, 1, 1}), []Landing{whole}},
		{"AtTMDBTV of a repeat", x.AtTMDBTV(TMDBEpisode{800, 1, 2}), []Landing{again}},
		{"AtTMDBTVEpisodeID of the same", x.AtTMDBTVEpisodeID(50002), []Landing{again}},
		{"Episode's TMDB placement", onTMDB.TMDBTV.Placements, []TMDBPlacement{{TMDBEpisode: TMDBEpisode{800, 1, 2}, ID: 50002, Share: ShareRepeat}}},
		{"Episode's share on TheTVDB beside it", onTMDB.TVDB.Placements[0].Share, Share("")},
		{"Episode's placement", ep.TVDB.Placements, []Placement{{TVDBEpisode: TVDBEpisode{500, 1, 1}, ID: 9001, Share: ShareRepeat}}},
		{"Episode's share of its movie", ep.TMDBMoviesShare, SharePart},
		{"Episode's share of a whole", []Share{other.TVDB.Placements[0].Share, other.TMDBMoviesShare}, []Share{"", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !reflect.DeepEqual(tc.got, tc.want) {
				t.Errorf("got %+v, want %+v", tc.got, tc.want)
			}
		})
	}
	// One episode on two slots and one film of two anime keep each mark at
	// its own.
	doc, err = Decode(strings.NewReader(strings.NewReplacer(
		ex3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"series":500,"season":1,"episode":1,"episode_ids":[9001],"share":"repeat"},{"season":1,"episode":1,"share":"part"}],"tmdb_movies":[30],"tmdb_movies_share":"part"}`,
		`,"tvdb":[{"season":0,"episode":2,"default":true}]`, `,"tvdb":[{"season":0,"episode":2,"default":true}],"tmdb_movies":[30],"tmdb_movies_share":"repeat"`,
	).Replace(good)), DefaultLimits())
	if err != nil {
		t.Fatalf("Decode of two marks = %v", err)
	}
	x = NewIndex(doc)
	ep, _ = x.Episode(Ref{AniDB: 200, Kind: Regular, Number: 1})
	if want := []Placement{{TVDBEpisode: TVDBEpisode{500, 1, 1}, ID: 9001, Share: ShareRepeat}, {TVDBEpisode: TVDBEpisode{600, 1, 1}, Share: SharePart}}; !reflect.DeepEqual(ep.TVDB.Placements, want) {
		t.Errorf("placements = %+v, want %+v", ep.TVDB.Placements, want)
	}
	special = landing(100, Special, 2, 1012, false)
	special.Share = ShareRepeat
	if got, want := x.AtTMDBMovie(30), []Landing{special, film}; !reflect.DeepEqual(got, want) {
		t.Errorf("AtTMDBMovie = %+v, want %+v", got, want)
	}
	// Each episode of a run has its mark.
	doc, err = decodeEdit(t, good, [2]string{`"last":{"regular":1},"episodes":[` + ex3Run200, `"last":{"regular":3},"episodes":[{"kind":"regular","start":1,"end":3,"tmdb_movies":[38142],"tmdb_movies_share":"part"}`})
	if err != nil {
		t.Fatalf("Decode of a film in three parts = %v", err)
	}
	var parts []Landing
	for n := range 3 {
		l := landing(200, Regular, n+1, 0, false)
		l.Share = SharePart
		parts = append(parts, l)
	}
	if got := NewIndex(doc).AtTMDBMovie(38142); !reflect.DeepEqual(got, parts) {
		t.Errorf("AtTMDBMovie of a film in three parts = %+v, want %+v", got, parts)
	}
	v2 := encodeSample(t)
	for name, edit := range map[string][2]string{
		"share":             {`"tvdb":[{"season":0,"episode":5}]`, `"tvdb":[{"season":0,"episode":5,"share":"part"}]`},
		"tmdb_movies_share": {`"tmdb_movies":[30,31]`, `"tmdb_movies":[30,31],"tmdb_movies_share":"part"`},
	} {
		t.Run("version 2 with "+name, func(t *testing.T) {
			if !strings.Contains(v2, edit[0]) {
				t.Fatalf("Setup: the sample lacks %s", edit[0])
			}
			if _, err := Decode(strings.NewReader(strings.Replace(v2, edit[0], edit[1], 1)), DefaultLimits()); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), name+" is a version 3 member") {
				t.Errorf("Decode = %v, want ErrInvalid naming %s as a version 3 member", err, name)
			}
		})
	}
}
