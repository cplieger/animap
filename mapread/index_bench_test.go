package mapread

import (
	"fmt"
	"testing"
)

// longRun is an index of one anime whose regular episodes 1 to length are
// one run landing on targets series, each its own, and stating movie 1.
func longRun(length, series int) (*Index, Entry) {
	ts := make([]Target, series)
	for i := range ts {
		ts[i] = on(100+i, 1, 1)
	}
	doc := &Document{Anime: []Anime{{
		AniDBID: 1, Type: "TV", TVDBID: 10, Last: Last{Regular: length},
		Episodes: []Run{{Kind: Regular, Start: 1, End: length, TVDB: &ts, TMDBMovies: []int{1}}},
	}}}
	return NewIndex(doc), Entry{Parts: []Part{{AniDBID: 1, Kind: Regular}}}
}

func BenchmarkRoutes(b *testing.B) {
	for _, length := range []int{16, 1024, 65536} {
		for _, series := range []int{1, 16, 256} {
			b.Run(fmt.Sprintf("L=%d,T=%d", length, series), func(b *testing.B) {
				x, e := longRun(length, series)
				b.ReportAllocs()
				for b.Loop() {
					x.Routes(e)
				}
			})
		}
	}
}

func BenchmarkMovies(b *testing.B) {
	for _, length := range []int{16, 1024, 65536} {
		b.Run(fmt.Sprintf("L=%d", length), func(b *testing.B) {
			x, e := longRun(length, 1)
			b.ReportAllocs()
			for b.Loop() {
				x.Movies(e)
			}
		})
	}
}

// BenchmarkNewIndexWideRuns indexes rows whose one run spans every
// regular number on one slot-form target and lists no per-episode id: the
// work follows the rows, not the numbers their runs span.
func BenchmarkNewIndexWideRuns(b *testing.B) {
	doc := &Document{Version: 2}
	for i := range 64 {
		doc.Anime = append(doc.Anime, Anime{
			AniDBID: i + 1, Type: "TV", TVDBID: 10, Last: Last{Regular: maxNumber},
			Episodes: []Run{{Kind: Regular, Start: 1, End: maxNumber, TVDB: &[]Target{{Season: 1, Episode: 1}}}},
		})
	}
	if err := validate(doc, DefaultLimits()); err != nil {
		b.Fatalf("Setup: the rows break a rule: %v", err)
	}
	b.ReportAllocs()
	for b.Loop() {
		NewIndex(doc)
	}
}
