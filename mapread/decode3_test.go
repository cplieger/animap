package mapread

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// The version 3 example decodes to the members it holds.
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

// Encode writes the decoded version 3 example back byte for byte.
func TestEncodeVersion3Example(t *testing.T) {
	b, err := os.ReadFile("testdata/example-v3.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Decode(bytes.NewReader(b), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Encode(doc); err != nil || !bytes.Equal(got, b) {
		t.Errorf("Encode(Decode(example-v3.json)) = %s, %v; want the file", got, err)
	}
}

// ContentHash of the version 3 example is the hash of its own members, less
// generated_at and sources, in name order.
func TestContentHashVersion3Example(t *testing.T) {
	b, err := os.ReadFile("testdata/example-v3.json")
	if err != nil {
		t.Fatal(err)
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(b, &members); err != nil {
		t.Fatal(err)
	}
	delete(members, "generated_at")
	delete(members, "sources")
	data, err := json.Marshal(members)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	doc, err := Decode(bytes.NewReader(b), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ContentHash(doc); err != nil || got != hex.EncodeToString(sum[:]) {
		t.Errorf("ContentHash = %s, %v; want %x", got, err, sum)
	}
}
