package mapread

import "testing"

// encodeEdges is a version 2 document holding what an encoder can write
// two ways: HTML characters, U+2028 and U+2029, invalid UTF-8, control
// characters, empty lists beside absent ones, a pointer to an empty target
// list, an empty ids object and a nil table.
func encodeEdges() *Document {
	return &Document{
		Version:     2,
		GeneratedAt: "<&>\u2029",
		Sources:     Sources{Mapping: MappingSource{Revision: "r\xff"}, AniDB: AniDBSource{TitlesDump: "\"\\\n\t\x01"}},
		Attribution: Attribution{License: "ODbL-1.0", Notice: "<&>\u2028é😀"},
		Anime: []Anime{
			{AniDBID: 1, MALIDs: []int{}, Episodes: []Run{{Kind: Regular, Start: 1, End: 1, AniDBEpisodeIDs: []int{}, TVDB: &[]Target{}, TMDBMovies: []int{}}}},
			{AniDBID: 2, TVDBID: 5, Last: Last{Special: 2}, Episodes: []Run{{Kind: Special, Start: 1, End: 2, TVDB: &[]Target{{Episode: 1, EpisodeIDs: []int{}}}}}},
		},
		Entries: []Entry{{AniListID: 1, IDs: &IDs{AniDB: []int{}}, Parts: []Part{}}},
	}
}

// Encode and ContentHash write a version 2 document byte for byte as
// mapread v0.4.0-dev.3 does; the wants are that release's output.
func TestEncodeVersion2Bytes(t *testing.T) {
	const (
		wantEncode = "{\"version\":2,\"generated_at\":\"<&>\\u2029\",\"sources\":{\"mapping\":{\"revision\":\"r\uFFFD\"},\"anidb\":{\"titles_dump\":\"\\\"\\\\\\n\\t\\u0001\"}},\"attribution\":{\"license\":\"ODbL-1.0\",\"license_url\":\"\",\"contents_license\":\"\",\"contents_license_url\":\"\",\"notice\":\"<&>\\u2028é😀\"},\"anime\":[{\"anidb_id\":1,\"episodes\":[{\"kind\":\"regular\",\"start\":1,\"end\":1,\"tvdb\":[]}]},{\"anidb_id\":2,\"tvdb_id\":5,\"last\":{\"special\":2},\"episodes\":[{\"kind\":\"special\",\"start\":1,\"end\":2,\"tvdb\":[{\"season\":0,\"episode\":1}]}]}],\"entries\":[{\"anilist_id\":1,\"ids\":{}}]}"
		wantNil    = "{\"version\":2,\"generated_at\":\"<&>\\u2029\",\"sources\":{\"mapping\":{\"revision\":\"r\uFFFD\"},\"anidb\":{\"titles_dump\":\"\\\"\\\\\\n\\t\\u0001\"}},\"attribution\":{\"license\":\"ODbL-1.0\",\"license_url\":\"\",\"contents_license\":\"\",\"contents_license_url\":\"\",\"notice\":\"<&>\\u2028é😀\"},\"anime\":[{\"anidb_id\":1,\"episodes\":[{\"kind\":\"regular\",\"start\":1,\"end\":1,\"tvdb\":[]}]},{\"anidb_id\":2,\"tvdb_id\":5,\"last\":{\"special\":2},\"episodes\":[{\"kind\":\"special\",\"start\":1,\"end\":2,\"tvdb\":[{\"season\":0,\"episode\":1}]}]}],\"entries\":null}"
		wantHash   = "fe0caed6420dd5a47f3082ede501a49c792781e74429f6b2c0ff268a40d355b7"
	)
	doc := encodeEdges()
	if got, err := Encode(doc); err != nil || string(got) != wantEncode {
		t.Errorf("Encode = %s, %v; want %s", got, err, wantEncode)
	}
	if got, err := ContentHash(doc); err != nil || got != wantHash {
		t.Errorf("ContentHash = %s, %v; want %s", got, err, wantHash)
	}
	doc.Entries = nil
	if got, err := Encode(doc); err != nil || string(got) != wantNil {
		t.Errorf("Encode with no entries = %s, %v; want %s", got, err, wantNil)
	}
}
