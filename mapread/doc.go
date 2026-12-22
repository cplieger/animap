// Package mapread reads and writes animap.json, format versions 2 and 3,
// the anime id mapping between AniDB, AniList, MyAnimeList, TheTVDB, TMDB
// TV and TMDB movies.
//
// Decode reads a document under caps and refuses one that breaks a rule
// the README lists under "Decode rules", or one in the earlier version 2
// shape; Encode writes its canonical form and ContentHash hashes what a
// release publishes as data. Source.Latest and Release.Fetch download a
// release and verify it against its .sha256 sidecar, which Sidecar writes
// and ParseSidecar strictly reads. An Index answers the lookups: an
// AniList entry to its episodes, routes, movies and TVDB seasons, an AniDB
// episode to its TVDB and TMDB TV placements with their episode ids, its
// movies and its AniDB episode id, a TVDB or TMDB TV episode, either's
// episode id or a TMDB movie to every AniDB episode on it, a TVDB series
// or TMDB TV show to its anime in its order, and a TVDB series' other
// episode orders to the records and AniDB episodes at each slot. The
// README states the reading rule every lookup applies.
//
// A Refresher keeps a caller's value on the newest release its Build
// accepts, trying each request up to three times on a transient answer
// and remembering each refusal per Reader. CensusOf counts a
// document's populations, and a Census's CheckShrink and CheckFloors
// methods judge a new release's census before it is published.
package mapread
