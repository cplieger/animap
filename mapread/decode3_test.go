package mapread

import (
	"bytes"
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

// Encode writes the decoded version 3 example back byte for byte, with no
// slot on a record-form target, and ContentHash hashes the decoded copy as
// the same document built with no slots, as a writer builds it.
func TestEncodeVersion3Example(t *testing.T) {
	b, err := os.ReadFile("testdata/example-v3.json")
	if err != nil {
		t.Fatal(err)
	}
	decode := func(t *testing.T) *Document {
		t.Helper()
		doc, err := Decode(bytes.NewReader(b), DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	doc := decode(t)
	got, err := Encode(doc)
	if err != nil || !bytes.Equal(got, b) {
		t.Errorf("Encode(Decode(example-v3.json)) = %s, %v; want the file", got, err)
	}
	built := decode(t)
	for i := range built.Anime {
		for j := range built.Anime[i].Episodes {
			for k, tg := range built.Anime[i].Episodes[j].targets() {
				if tg.EpisodeIDs != nil {
					(*built.Anime[i].Episodes[j].TVDB)[k].Season, (*built.Anime[i].Episodes[j].TVDB)[k].Episode = 0, 0
				}
			}
		}
	}
	want, err := ContentHash(doc)
	if err != nil {
		t.Fatal(err)
	}
	if h, err := ContentHash(built); err != nil || h != want {
		t.Errorf("ContentHash(built) = %s, %v; want the decoded copy's %s", h, err, want)
	}
}
