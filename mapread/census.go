package mapread

import (
	"errors"
	"strconv"
)

// Census is a document's populations, the counts a publisher compares
// across releases. Its JSON is the census.json a release may carry.
type Census struct {
	Entries            int `json:"entries"`
	EntriesWithParts   int `json:"entries_with_parts"`
	RowsOnTVDB         int `json:"rows_on_tvdb"`
	EpisodesOnTVDB     int `json:"episodes_on_tvdb"`
	EpisodesWithMovies int `json:"episodes_with_movies"`
	AniDBEpisodeIDs    int `json:"anidb_episode_ids"`
	TVDBEpisodeIDs     int `json:"tvdb_episode_ids"`
	EpisodesOnTMDBTV   int `json:"episodes_on_tmdb_tv"`
}

// CensusOf counts doc, which must be one Decode returned: its entries and
// those with parts, the anime rows on any TVDB series, the AniDB episodes
// that land on TVDB or state a TMDB movie, the AniDB episode ids listed, the
// TVDB episode ids the targets give, and the AniDB episodes on TMDB TV, 0 in
// version 2.
func CensusOf(doc *Document) Census {
	c := Census{Entries: len(doc.Entries)}
	for i := range doc.Entries {
		if len(doc.Entries[i].Parts) > 0 {
			c.EntriesWithParts++
		}
	}
	for i := range doc.Anime {
		c.addAnime(&doc.Anime[i])
	}
	return c
}

func (c *Census) addAnime(a *Anime) {
	onTVDB := a.TVDBID > 0
	for j := range a.Episodes {
		r := &a.Episodes[j]
		n := r.End - r.Start + 1
		if len(r.targets()) > 0 {
			c.EpisodesOnTVDB += n
			onTVDB = true
		}
		if len(r.tmdbTargets()) > 0 {
			c.EpisodesOnTMDBTV += n
		}
		if len(r.TMDBMovies) > 0 {
			c.EpisodesWithMovies += n
		}
		c.AniDBEpisodeIDs += len(r.AniDBEpisodeIDs)
	}
	for range tvdbEpisodeIDs(a) {
		c.TVDBEpisodeIDs++
	}
	if onTVDB {
		c.RowsOnTVDB++
	}
}

// KeepPercent is the percentage of each previous count that CheckShrink
// requires when acceptShrink is false.
const KeepPercent = 90

// ErrShrunk is the error CheckShrink and CheckFloors return, as *ShrinkError.
var ErrShrunk = errors.New("mapread: census shrank")

// ShrinkError names the first population, in Census order, that failed.
type ShrinkError struct {
	Population string // its JSON member name, such as "rows_on_tvdb"
	Was, Now   int    // the baseline's count (or the floor) and the new one
	Extinct    bool   // Was > 0 and Now == 0
	Floor      bool   // judged against floors, not a previous release
}

// Error names the population and its counts.
func (e *ShrinkError) Error() string {
	head := ErrShrunk.Error() + ": " + e.Population
	was, now := strconv.Itoa(e.Was), strconv.Itoa(e.Now)
	switch {
	case e.Floor:
		return head + " is " + now + ", under its floor " + was
	case e.Extinct:
		return head + " went from " + was + " to 0"
	default:
		return head + " fell from " + was + " to " + now + ", under " + strconv.Itoa(KeepPercent) + " % of the release it replaces"
	}
}

// Unwrap returns ErrShrunk.
func (*ShrinkError) Unwrap() error { return ErrShrunk }

// populations lists Census's fields in order under their JSON member names;
// a test holds the names to the struct's tags, since census.json is a format.
var populations = []struct {
	of   func(*Census) int
	name string
}{
	{func(c *Census) int { return c.Entries }, "entries"},
	{func(c *Census) int { return c.EntriesWithParts }, "entries_with_parts"},
	{func(c *Census) int { return c.RowsOnTVDB }, "rows_on_tvdb"},
	{func(c *Census) int { return c.EpisodesOnTVDB }, "episodes_on_tvdb"},
	{func(c *Census) int { return c.EpisodesWithMovies }, "episodes_with_movies"},
	{func(c *Census) int { return c.AniDBEpisodeIDs }, "anidb_episode_ids"},
	{func(c *Census) int { return c.TVDBEpisodeIDs }, "tvdb_episode_ids"},
	{func(c *Census) int { return c.EpisodesOnTMDBTV }, "episodes_on_tmdb_tv"},
}

// CheckShrink judges c against prev, the census of the release c
// replaces. A population prev holds may never reach 0. Without
// acceptShrink each must reach the least whole count that keeps
// KeepPercent percent of prev's: with KeepPercent at 90, 900 of 1,000
// and 901 of 1,001. A version 2 document that replaces one of version 3 is
// judged against prev with EpisodesOnTMDBTV set to 0, which it cannot state.
func (c Census) CheckShrink(prev Census, acceptShrink bool) error {
	for _, p := range populations {
		was, now := p.of(&prev), p.of(&c)
		extinct := was > 0 && now == 0
		if extinct || !acceptShrink && now < kept(was) {
			return &ShrinkError{Population: p.name, Was: was, Now: now, Extinct: extinct}
		}
	}
	return nil
}

// kept is the least whole count that keeps KeepPercent percent of was, a
// count of 0 or more. Its products, was/100*KeepPercent (at most was) and
// was%100*KeepPercent (under 10,000), fit in an int, so a count near
// math.MaxInt cannot wrap.
func kept(was int) int {
	return was/100*KeepPercent + (was%100*KeepPercent+99)/100
}

// CheckFloors judges c when there is no release to compare with: each
// population must reach floors'. No override applies.
func (c Census) CheckFloors(floors Census) error {
	for _, p := range populations {
		floor, now := p.of(&floors), p.of(&c)
		if now < floor {
			return &ShrinkError{Population: p.name, Was: floor, Now: now, Extinct: now == 0, Floor: true}
		}
	}
	return nil
}
