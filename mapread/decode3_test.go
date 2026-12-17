package mapread

import (
	"os"
	"reflect"
	"testing"
)

// The design's version 3 example decodes, and Decode fills each
// record-form target's slot from the table's official order.
func TestDecodeVersion3Example(t *testing.T) {
	f, err := os.Open("testdata/example-v3.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := Decode(f, DefaultLimits())
	if err != nil {
		t.Fatalf("Decode(example-v3.json) = %v", err)
	}
	if doc.Version != 3 || len(doc.TVDB) != 2 || !doc.TVDB[1].Dead || doc.TVDB[1].MergedInto != 500 {
		t.Fatalf("Decode read version %d with table %+v", doc.Version, doc.TVDB)
	}
	a := doc.Anime[0]
	for i, want := range []Target{
		{Season: 1, Episode: 1, EpisodeIDs: []int{9001}},
		{Season: 1, Episode: 2, EpisodeIDs: []int{9002}},
		{Season: 1, Episode: 3, EpisodeIDs: []int{9003}},
		{Season: 0, Episode: 1, EpisodeIDs: []int{9000}},
		{Season: 0, Episode: 2, Default: true},
	} {
		if got := (*a.Episodes[i].TVDB)[0]; !reflect.DeepEqual(got, want) {
			t.Errorf("episodes[%d].tvdb[0] = %+v, want %+v", i, got, want)
		}
	}
	if a.TMDBTVID != 800 || a.Episodes[3].TMDBTV == nil || len(*a.Episodes[3].TMDBTV) != 0 || a.Episodes[4].TMDBTV != nil {
		t.Errorf("TMDB TV members = %d, %v, %v", a.TMDBTVID, a.Episodes[3].TMDBTV, a.Episodes[4].TMDBTV)
	}
	if got := a.Episodes[1].TVDBOrderOnly; !reflect.DeepEqual(got, []OrderOnly{{EpisodeIDs: []int{9101}}}) {
		t.Errorf("episodes[1].tvdb_order_only = %+v", got)
	}
}
