package mapread

import (
	"slices"
	"strings"
	"testing"
)

func TestKindsReturnsACopy(t *testing.T) {
	ks := Kinds()
	ks[0] = Other
	if got := Kinds(); got[0] != Regular {
		t.Errorf("Kinds() after a caller changed its result = %v, want regular first", got)
	}
	if _, err := Decode(strings.NewReader(encodeSample(t)), DefaultLimits()); err != nil {
		t.Errorf("Decode after a caller changed Kinds()' result = %v, want the document", err)
	}
}

func TestPartIdentity(t *testing.T) {
	for _, tc := range []struct {
		name string
		part Part
		want bool
	}{
		{"the rangeless regular part", Part{AniDBID: 1, Kind: Regular}, true},
		{"a ranged regular part", Part{AniDBID: 1, Kind: Regular, Start: 1, End: 12}, false},
		{"a start alone", Part{AniDBID: 1, Kind: Regular, Start: 3}, false},
		{"an end alone", Part{AniDBID: 1, Kind: Regular, End: 12}, false},
		{"a combined part", Part{AniDBID: 1, Kind: Regular, Combined: true}, false},
		{"rangeless specials", Part{AniDBID: 1, Kind: Special}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.part.Identity(); got != tc.want {
				t.Errorf("%+v.Identity() = %t, want %t", tc.part, got, tc.want)
			}
		})
	}
}

func TestRunExtendedBy(t *testing.T) {
	run := Run{Kind: Regular, Start: 1, End: 2, AniDBEpisodeIDs: []int{1, 2}, TVDB: targets(at(1, 1), dflt(2, 5), on(20, 0, 3)), TMDBMovies: []int{7}}
	next := func(ts *[]Target, movies ...int) Run {
		return Run{Kind: Regular, Start: 3, End: 3, AniDBEpisodeIDs: []int{3}, TVDB: ts, TMDBMovies: movies}
	}
	for _, tc := range []struct {
		name string
		next Run
		want bool
	}{
		{"the next episode on every target", Run{Kind: Regular, Start: 3, End: 4, AniDBEpisodeIDs: []int{3, 4}, TVDB: targets(at(1, 3), dflt(2, 7), on(20, 0, 5)), TMDBMovies: []int{7}}, true},
		{"another kind", Run{Kind: Special, Start: 3, End: 3, AniDBEpisodeIDs: []int{3}, TVDB: targets(at(1, 3), dflt(2, 7), on(20, 0, 5)), TMDBMovies: []int{7}}, false},
		{"a gap in the numbers", Run{Kind: Regular, Start: 4, End: 4, AniDBEpisodeIDs: []int{4}, TVDB: targets(at(1, 4), dflt(2, 8), on(20, 0, 6)), TMDBMovies: []int{7}}, false},
		{"not listed", Run{Kind: Regular, Start: 3, End: 3, TVDB: targets(at(1, 3), dflt(2, 7), on(20, 0, 5)), TMDBMovies: []int{7}}, false},
		{"a target not one on", next(targets(at(1, 4), dflt(2, 7), on(20, 0, 5)), 7), false},
		{"a target on another season", next(targets(at(1, 3), dflt(3, 7), on(20, 0, 5)), 7), false},
		{"a target's default flag differs", next(targets(at(1, 3), at(2, 7), on(20, 0, 5)), 7), false},
		{"a target on another series", next(targets(at(1, 3), dflt(2, 7), on(21, 0, 5)), 7), false},
		{"a target moved onto the row's series", next(targets(at(1, 3), dflt(2, 7), at(0, 5)), 7), false},
		{"fewer targets", next(targets(at(1, 3), dflt(2, 7)), 7), false},
		{"TVDB stating nothing", next(nil, 7), false},
		{"other movies", next(targets(at(1, 3), dflt(2, 7), on(20, 0, 5)), 8), false},
		{"another alias of the movie", next(targets(at(1, 3), dflt(2, 7), on(20, 0, 5)), 7, 9), false},
		{"no movie", next(targets(at(1, 3), dflt(2, 7), on(20, 0, 5))), false},
		{"TVDB episode ids on one target of the next only", next(targets(at(1, 3), dflt(2, 7), withIDs(on(20, 0, 5), 9)), 7), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := run.ExtendedBy(&tc.next); got != tc.want {
				t.Errorf("ExtendedBy(%+v) = %t, want %t", tc.next, got, tc.want)
			}
		})
	}
	withIDsRun := Run{Kind: Regular, Start: 1, End: 1, TVDB: targets(withIDs(at(1, 1), 5))}
	if !withIDsRun.ExtendedBy(&Run{Kind: Regular, Start: 2, End: 2, TVDB: targets(withIDs(at(1, 2), 6))}) {
		t.Error("ExtendedBy of two runs whose target holds TVDB episode ids on each = false, want true")
	}
	if withIDsRun.ExtendedBy(&Run{Kind: Regular, Start: 2, End: 2, TVDB: targets(at(1, 2))}) {
		t.Error("ExtendedBy of a run with TVDB episode ids by one without = true, want false")
	}
	film := Run{Kind: Regular, Start: 1, End: 1, TMDBMovies: []int{30}, TMDBMoviesShare: SharePart}
	part := Run{Kind: Regular, Start: 1, End: 1, TVDB: targets(Target{Season: 1, Episode: 1, Share: SharePart})}
	for share, want := range map[Share]bool{SharePart: true, ShareRepeat: false, "": false} {
		if got := part.ExtendedBy(&Run{Kind: Regular, Start: 2, End: 2, TVDB: targets(Target{Season: 1, Episode: 2, Share: share})}); got != want {
			t.Errorf("ExtendedBy of a part and the next slot's share %q = %t, want %t", share, got, want)
		}
		if got := film.ExtendedBy(&Run{Kind: Regular, Start: 2, End: 2, TMDBMovies: []int{30}, TMDBMoviesShare: share}); got != want {
			t.Errorf("ExtendedBy of a part of a film and its share %q = %t, want %t", share, got, want)
		}
	}
	unstated := Run{Kind: Other, Start: 1, End: 1}
	if !unstated.ExtendedBy(&Run{Kind: Other, Start: 2, End: 2}) {
		t.Error("ExtendedBy of two runs stating nothing = false, want true")
	}
}

// On version 3 members, ExtendedBy holds a target to its ids or none and the
// next slot, order-only objects to their series, and TMDB TV statements to
// their form, show, season and the next episode.
func TestRunExtendedByVersion3(t *testing.T) {
	record := func(episode, id int) Target { return Target{Season: 1, Episode: episode, EpisodeIDs: []int{id}} }
	tmdb := func(ts ...TMDBTarget) *[]TMDBTarget {
		if ts == nil {
			ts = []TMDBTarget{}
		}
		return &ts
	}
	onShow := func(show, season, episode, id int) TMDBTarget {
		return TMDBTarget{Show: show, Season: season, Episode: episode, EpisodeIDs: []int{id}}
	}
	only := func(series, id int) []OrderOnly { return []OrderOnly{{Series: series, EpisodeIDs: []int{id}}} }
	run := Run{Kind: Regular, Start: 1, End: 1, AniDBEpisodeIDs: []int{1}, TVDB: targets(record(1, 9001)), TMDBTV: tmdb(onShow(0, 1, 1, 50001)), TVDBOrderOnly: only(0, 9101)}
	next := func(tv *[]Target, tm *[]TMDBTarget, oo []OrderOnly) Run {
		return Run{Kind: Regular, Start: 2, End: 2, AniDBEpisodeIDs: []int{2}, TVDB: tv, TMDBTV: tm, TVDBOrderOnly: oo}
	}
	for _, tc := range []struct {
		name string
		next Run
		want bool
	}{
		{"the next slot and episode on every member", next(targets(record(2, 9002)), tmdb(onShow(0, 1, 2, 50002)), only(0, 9102)), true},
		{"a target with ids at another slot", next(targets(record(3, 9003)), tmdb(onShow(0, 1, 2, 50002)), only(0, 9102)), false},
		{"a target of another share", next(targets(Target{Season: 1, Episode: 2, EpisodeIDs: []int{9002}, Share: SharePart}), tmdb(onShow(0, 1, 2, 50002)), only(0, 9102)), false},
		{"a target with no ids at the next slot", next(targets(at(1, 2)), tmdb(onShow(0, 1, 2, 50002)), only(0, 9102)), false},
		{"a TMDB target on another show", next(targets(record(2, 9002)), tmdb(onShow(801, 1, 2, 50002)), only(0, 9102)), false},
		{"a TMDB target on another season", next(targets(record(2, 9002)), tmdb(onShow(0, 2, 2, 50002)), only(0, 9102)), false},
		{"a TMDB target of another share", next(targets(record(2, 9002)), tmdb(TMDBTarget{Season: 1, Episode: 2, EpisodeIDs: []int{50002}, Share: SharePart}), only(0, 9102)), false},
		{"a TMDB target not one on", next(targets(record(2, 9002)), tmdb(onShow(0, 1, 3, 50002)), only(0, 9102)), false},
		{"tmdb_tv []", next(targets(record(2, 9002)), tmdb(), only(0, 9102)), false},
		{"no tmdb_tv", next(targets(record(2, 9002)), nil, only(0, 9102)), false},
		{"an order-only object on another series", next(targets(record(2, 9002)), tmdb(onShow(0, 1, 2, 50002)), only(20, 9102)), false},
		{"no order-only object", next(targets(record(2, 9002)), tmdb(onShow(0, 1, 2, 50002)), nil), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := run.ExtendedBy(&tc.next); got != tc.want {
				t.Errorf("ExtendedBy(%+v) = %t, want %t", tc.next, got, tc.want)
			}
		})
	}
	nowhere := Run{Kind: Other, Start: 1, End: 1, TMDBTV: tmdb()}
	if !nowhere.ExtendedBy(&Run{Kind: Other, Start: 2, End: 2, TMDBTV: tmdb()}) {
		t.Error("ExtendedBy of two runs stating tmdb_tv [] = false, want true")
	}
	unstated := Run{Kind: Other, Start: 1, End: 1}
	for _, tc := range []struct {
		name      string
		first     Run
		following Run
	}{
		{"tmdb_tv [] by no tmdb_tv", nowhere, Run{Kind: Other, Start: 2, End: 2}},
		{"no tmdb_tv by tmdb_tv []", unstated, Run{Kind: Other, Start: 2, End: 2, TMDBTV: tmdb()}},
		{"tvdb [] by no tvdb", Run{Kind: Other, Start: 1, End: 1, TVDB: targets()}, Run{Kind: Other, Start: 2, End: 2}},
		{"no tvdb by tvdb []", unstated, Run{Kind: Other, Start: 2, End: 2, TVDB: targets()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.first.ExtendedBy(&tc.following) {
				t.Error("ExtendedBy of a stated empty list and an absent one = true, want false")
			}
		})
	}
}

func TestTVDBSeries(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    Anime
		want []int
	}{
		{"the row's series alone", Anime{TVDBID: 10, Episodes: []Run{{TVDB: targets(at(1, 1))}, {TVDB: targets()}}}, []int{10}},
		{"the row's series first, then each other in run order, once", Anime{TVDBID: 10, Episodes: []Run{
			{TVDB: targets(on(30, 0, 1))}, {TVDB: targets(at(0, 1), on(20, 0, 1), on(30, 0, 2))}, {TMDBMovies: []int{5}}, {TVDB: targets(on(20, 0, 2))},
		}}, []int{10, 30, 20}},
		{"a row on no series of its own", Anime{Episodes: []Run{{TVDB: targets(on(20, 1, 1))}, {TVDB: targets(on(20, 0, 1), on(40, 0, 1))}}}, []int{20, 40}},
		{"a row on no series", Anime{Episodes: []Run{{TMDBMovies: []int{5}}}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.TVDBSeries(); !slices.Equal(got, tc.want) {
				t.Errorf("TVDBSeries() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTMDBTVShows(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    Anime
		want []int
	}{
		{"the row's show first, then each other in run order, once", Anime{TMDBTVID: 800, Episodes: []Run{
			{TMDBTV: &[]TMDBTarget{{Show: 30}}}, {TMDBTV: &[]TMDBTarget{{}, {Show: 20}, {Show: 30}}}, {TMDBMovies: []int{5}},
		}}, []int{800, 30, 20}},
		{"a row on no show of its own", Anime{Episodes: []Run{{TMDBTV: &[]TMDBTarget{{Show: 20}, {Show: 40}}}}}, []int{20, 40}},
		{"a row on no show", Anime{Episodes: []Run{{TMDBTV: &[]TMDBTarget{}}, {TMDBMovies: []int{5}}}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.TMDBTVShows(); !slices.Equal(got, tc.want) {
				t.Errorf("TMDBTVShows() = %v, want %v", got, tc.want)
			}
		})
	}
}

// An idSet keeps each positive id once, in first-added order, builds its
// index once it holds more than idScan ids, and then answers from it.
func TestIDSet(t *testing.T) {
	var s idSet
	var want []int
	for id := idScan + 2; id >= 1; id-- {
		for _, add := range []int{id, 0, -id, idScan + 2, id} {
			s.add(add)
		}
		want = append(want, id)
		if indexed := s.index != nil; indexed != (len(s.ids) > idScan) || indexed && len(s.index) != len(s.ids) {
			t.Fatalf("with %d ids, the index holds %d", len(s.ids), len(s.index))
		}
	}
	if !slices.Equal(s.ids, want) {
		t.Errorf("ids = %v, want %v", s.ids, want)
	}
	if indexOnly := (idSet{index: s.index}); !indexOnly.has(1) {
		t.Error("has(1) = false on the index alone, want true")
	}
}

// Versions answers a fresh slice each call, so a caller may change it.
func TestVersions(t *testing.T) {
	got := Versions()
	if !slices.Equal(got, []int{2, Version}) {
		t.Fatalf("Versions() = %v, want [2 %d]", got, Version)
	}
	got[0] = 0
	if again := Versions(); !slices.Equal(again, []int{2, Version}) {
		t.Errorf("Versions() after a change to its last answer = %v", again)
	}
}
