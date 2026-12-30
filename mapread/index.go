package mapread

import (
	"cmp"
	"fmt"
	"iter"
	"slices"
	"sort"
)

// Index answers lookups over one decoded document. Every result is a
// copy, so a caller may change it freely.
type Index struct {
	doc       *Document
	anime     map[int]int
	entries   map[int]int
	tvdb      map[int][]int
	tmdb      map[int][]int
	movies    map[int][]int
	tvdbIDs   map[int]TVDBEpisode
	tmdbIDs   map[int]TMDBEpisode
	orderOnly map[int][]Landing
	orders    map[int]int
}

// TVDBEpisode is an episode of a TVDB series in official order.
type TVDBEpisode struct{ Series, Season, Episode int }

// TMDBEpisode is an episode of a TMDB TV show in TMDB's default order.
type TMDBEpisode struct{ Show, Season, Episode int }

// TMDBPlacement is a TMDB TV episode an AniDB episode is, as an Index
// answers it: its show resolved, never 0, ID its TMDB episode id, and Share
// how much of it the episode is.
type TMDBPlacement struct {
	TMDBEpisode
	Share Share
	ID    int
}

// OrderSlot is a slot of a TVDB episode order.
type OrderSlot struct{ Season, Episode int }

// TVDBRecord is a TVDB episode record of a series.
type TVDBRecord struct{ Series, ID int }

// Placement is a TVDB episode an AniDB episode lands on, as an Index
// answers it: its series resolved, never 0; ID its TVDB episode id, 0 when
// the document does not hold it; Default when it rests only on a
// default, not on a stated placement; and Share how much of it the episode is.
type Placement struct {
	TVDBEpisode
	Share   Share
	ID      int
	Default bool
}

// Ref is one AniDB episode: its anime, kind and number in that kind.
type Ref struct {
	Kind   Kind
	AniDB  int
	Number int
}

// AniDBEpisode is an AniDB episode the document names, with its AniDB
// episode id, 0 when AniDB's list does not hold it.
type AniDBEpisode struct {
	Ref
	ID int
}

// Landing is an AniDB episode found on a TVDB or TMDB TV episode, a TVDB
// record or a TMDB movie. Default marks a TVDB placement that rests only
// on a default; OrderOnly one found through a record only a non-official
// order places; and Share how much of the episode or movie it is.
type Landing struct {
	AniDBEpisode
	Share     Share
	Default   bool
	OrderOnly bool
}

// OrderLanding is an AniDB episode found at a slot of a TVDB episode order
// through the record RecordID the order places there.
type OrderLanding struct {
	Landing
	RecordID int
}

// Listing is what AniDB's episode list says of an episode.
type Listing int

const (
	// ListingUnknown is an anime whose row carries no AniDB episode list.
	ListingUnknown Listing = iota
	// Listed is an episode AniDB lists, with its AniDB episode id.
	Listed
	// NotListed is a number AniDB's list holds no episode at.
	NotListed
)

// State is what a Statement or a TMDBStatement says of an episode.
type State int

const (
	// Unstated is a run that omits the member, or on TMDB TV no run: the
	// document states nothing.
	Unstated State = iota
	// Nowhere is an episode that lands nowhere there.
	Nowhere
	// Lands is an episode landing on the statement's Placements.
	Lands
)

// Statement is what the document says about one episode on TVDB.
// Placements is non-empty when State is Lands, and nil otherwise.
type Statement struct {
	Placements []Placement
	State      State
}

// TMDBStatement is what the document says about one episode on TMDB TV.
// Placements is non-empty when State is Lands, and nil otherwise.
type TMDBStatement struct {
	Placements []TMDBPlacement
	State      State
}

// Episode is an AniDB episode's TVDB statement, nil when it is off TVDB,
// its TMDB TV statement, nil on a version 2 index, the TMDB movies it is,
// nil for none stated, with its share of them, and what AniDB's list says of it: ID is its AniDB
// episode id when Listing is Listed, else 0.
type Episode struct {
	TVDB            *Statement
	TMDBTV          *TMDBStatement
	TMDBMoviesShare Share
	TMDBMovies      []int
	Listing         Listing
	ID              int
}

// EntryEpisode is entry episode Number (from 1) and the AniDB episodes it
// is: one, or every regular episode of a combined part.
type EntryEpisode struct {
	Refs   []AniDBEpisode
	Number int
}

// Routes are what an entry reaches through its parts. TVDB is, per part,
// the series its episodes land on in landing order, or its anime's TVDBID
// when none of them lands, each once. Films are the works its AniDB
// episodes are, ordered by each one's first episode in entry order, those that
// are only a part or a repeat of one too, and NoFilm counts its AniDB
// episodes that state no film.
type Routes struct {
	TVDB   []int
	Films  []FilmRoute
	NoFilm int
}

// FilmRoute is one work, its TMDB movies being aliases of it, and the
// entry's AniDB episodes that are it, a combined entry episode's each on
// its own.
type FilmRoute struct {
	TMDBMovies []int
	Refs       []AniDBEpisode
}

// SeriesSeasons is where an entry's episodes land on one TVDB series:
// each season with the entry episodes landing there, and how many land
// nowhere on it or have nothing stated.
type SeriesSeasons struct {
	Seasons  []SeasonEpisodes
	Series   int
	Nowhere  int
	Unstated int
}

// SeasonEpisodes are the entry episodes landing on one season, ascending,
// by their SeasonBasis there: Default when any of an entry episode's
// landings on the season rests on a default alone, else Stated.
type SeasonEpisodes struct {
	Stated  []int
	Default []int
	Season  int
}

// TVDBReading is where one entry episode lands on TVDB: on each series one
// of its AniDB episodes lands on or whose anime's TVDBID it is, in the
// order they first name it; Off when one of them is off TVDB; and
// Unstated when one of them has nothing stated on TVDB, its Statement
// Unstated. On reads it on any one series.
type TVDBReading struct {
	Series   []SeriesReading
	Off      bool
	Unstated bool
}

// On is r on series: its reading there when it has one, and else one
// landing on no season there, Unstated when r is, so an episode with
// nothing stated is never read as fully stated on a series it names none
// of.
func (r TVDBReading) On(series int) SeriesReading {
	for _, sr := range r.Series {
		if sr.Series == series {
			sr.Seasons = slices.Clone(sr.Seasons)
			return sr
		}
	}
	return SeriesReading{Series: series, Unstated: r.Unstated}
}

// SeriesReading is an entry episode on one TVDB series: the seasons it
// lands on, ascending; Unstated when it lands on none there and one of its
// AniDB episodes has nothing stated on TVDB, and it lands nowhere there
// when it lands on none and is not Unstated.
type SeriesReading struct {
	Seasons  []SeasonBasis
	Series   int
	Unstated bool
}

// SeasonBasis is a season an entry episode lands on: Default when any of
// its landings there rests on a default alone, so not Default means every
// one is stated.
type SeasonBasis struct {
	Season  int
	Default bool
}

// Span is the range of an AniDB anime's regular-episode landings on one
// TVDB series: First to Last, not every number between; Exact when every
// landing is stated, not a default.
type Span struct {
	First, Last TVDBEpisode
	AniDB       int
	Exact       bool
}

// TMDBSpan is the range of an AniDB anime's regular episodes on one TMDB
// TV show: First to Last, not every number between.
type TMDBSpan struct {
	First, Last TMDBEpisode
	AniDB       int
}

// NewIndex indexes doc, which must be non-nil and accepted by Decode; the
// Index then owns it, and the caller must not modify doc afterwards.
func NewIndex(doc *Document) *Index {
	x := &Index{
		doc: doc, anime: map[int]int{}, entries: map[int]int{}, tvdb: map[int][]int{}, tmdb: map[int][]int{}, movies: map[int][]int{},
		tvdbIDs: map[int]TVDBEpisode{}, tmdbIDs: map[int]TMDBEpisode{}, orderOnly: map[int][]Landing{}, orders: map[int]int{},
	}
	for i := range doc.Anime {
		x.addAnime(i)
	}
	for i := range doc.Entries {
		x.entries[doc.Entries[i].AniListID] = i
	}
	for i := range doc.TVDB {
		x.orders[doc.TVDB[i].Series] = i
	}
	return x
}

// addAnime indexes row i under its id, each series and show it may land
// on, each TVDB and TMDB episode id its targets give, each order-only
// record's episodes and each movie its runs state. Rows come in AniDB id
// order, runs in kind and number order, and a run with order-only objects
// has its episodes walked in number order across them, so each record's
// episodes are in AtTVDB's order; Decode refuses an episode naming one
// record twice. Only such a run is walked by number, so that walk's work
// is the order-only ids the file holds, never the numbers a run spans.
func (x *Index) addAnime(i int) {
	a := &x.doc.Anime[i]
	x.anime[a.AniDBID] = i
	for _, s := range a.TVDBSeries() {
		x.tvdb[s] = append(x.tvdb[s], i)
	}
	for _, s := range a.TMDBTVShows() {
		x.tmdb[s] = append(x.tmdb[s], i)
	}
	for g := range tvdbEpisodeIDs(a) {
		x.tvdbIDs[g.id] = g.ep
	}
	for g := range tmdbEpisodeIDs(a) {
		x.tmdbIDs[g.id] = g.ep
	}
	for j := range a.Episodes {
		x.addRun(i, &a.Episodes[j])
	}
}

// addRun indexes run r of row i: each order-only record's episodes, in
// number order across r's objects, and each movie r states.
func (x *Index) addRun(i int, r *Run) {
	aid := x.doc.Anime[i].AniDBID
	if len(r.TVDBOrderOnly) > 0 {
		for off := range r.End - r.Start + 1 {
			for _, o := range r.TVDBOrderOnly {
				id := o.EpisodeIDs[off]
				x.orderOnly[id] = append(x.orderOnly[id], Landing{AniDBEpisode: episodeAt(aid, r, off), OrderOnly: true})
			}
		}
	}
	for _, m := range r.TMDBMovies {
		if rows := x.movies[m]; len(rows) == 0 || rows[len(rows)-1] != i {
			x.movies[m] = append(rows, i)
		}
	}
}

// Entry is the entry of AniList id al.
func (x *Index) Entry(al int) (Entry, bool) {
	i, ok := x.entries[al]
	if !ok {
		return Entry{}, false
	}
	return copyEntry(&x.doc.Entries[i]), true
}

// Anime is the row of AniDB id aid.
func (x *Index) Anime(aid int) (Anime, bool) {
	a := x.row(aid)
	if a == nil {
		return Anime{}, false
	}
	return copyAnime(a), true
}

func (x *Index) row(aid int) *Anime {
	if i, ok := x.anime[aid]; ok {
		return &x.doc.Anime[i]
	}
	return nil
}

// Episode applies the reading rule to one AniDB episode. It is false when
// ref's kind is not one of the six or its number is below 1, when its
// anime has no row, or when the row carries no AniDB episode list and no
// run covers the number and it is past the kind's last. Otherwise a
// covering run gives its statements and movies; with none it lands
// nowhere on TVDB (off TVDB on a row with no tvdb_id), is unstated on TMDB
// TV (nil on version 2) and is no movie. A covering run with ids makes it
// Listed, and else it is NotListed on a row with AniDB's list.
func (x *Index) Episode(ref Ref) (Episode, bool) {
	if ref.Kind.order() < 0 || ref.Number < 1 {
		return Episode{}, false
	}
	a := x.row(ref.AniDB)
	if a == nil {
		return Episode{}, false
	}
	r := covering(a.Episodes, ref.Kind, ref.Number)
	if r == nil && !a.EpisodesListed && ref.Number > a.Last.Of(ref.Kind) {
		return Episode{}, false
	}
	ep := Episode{TVDB: tvdbStatement(a, r, ref.Number)}
	if x.doc.Version == version3 {
		ep.TMDBTV = tmdbStatement(a, r, ref.Number)
	}
	switch {
	case r != nil && r.AniDBEpisodeIDs != nil:
		ep.Listing, ep.ID = Listed, r.AniDBEpisodeIDs[ref.Number-r.Start]
	case a.EpisodesListed:
		ep.Listing = NotListed
	}
	if r != nil {
		ep.TMDBMovies, ep.TMDBMoviesShare = slices.Clone(r.TMDBMovies), r.TMDBMoviesShare
	}
	return ep, true
}

// covering is the run of kind k covering n, nil for none.
func covering(runs []Run, k Kind, n int) *Run {
	o := k.order()
	i := sort.Search(len(runs), func(i int) bool {
		ro := runs[i].Kind.order()
		return ro > o || ro == o && runs[i].Start > n
	})
	if i == 0 {
		return nil
	}
	r := &runs[i-1]
	if r.Kind != k || n > r.End {
		return nil
	}
	return r
}

// tvdbStatement is what r, nil for none, says of a's episode n on TVDB,
// each placement on its series with its TVDB episode id; nil is off TVDB.
func tvdbStatement(a *Anime, r *Run, n int) *Statement {
	switch {
	case a.TVDBID == 0 && (r == nil || r.TVDB == nil):
		return nil
	case r == nil:
		return &Statement{State: Nowhere}
	case r.TVDB == nil:
		return &Statement{State: Unstated}
	case len(*r.TVDB) == 0:
		return &Statement{State: Nowhere}
	}
	off := n - r.Start
	s := &Statement{State: Lands, Placements: make([]Placement, 0, len(*r.TVDB))}
	for _, t := range *r.TVDB {
		p := Placement{TVDBEpisode: TVDBEpisode{t.on(a.TVDBID), t.Season, t.Episode + off}, Default: t.Default, Share: t.Share}
		if t.EpisodeIDs != nil {
			p.ID = t.EpisodeIDs[off]
		}
		s.Placements = append(s.Placements, p)
	}
	return s
}

// tmdbStatement is what r, nil for none, says of a's episode n on TMDB TV:
// no run, or one omitting tmdb_tv, states nothing, whether or not a has a
// TMDBTVID, since a show's episode may not be placed yet.
func tmdbStatement(a *Anime, r *Run, n int) *TMDBStatement {
	switch {
	case r == nil || r.TMDBTV == nil:
		return &TMDBStatement{State: Unstated}
	case len(*r.TMDBTV) == 0:
		return &TMDBStatement{State: Nowhere}
	}
	off := n - r.Start
	s := &TMDBStatement{State: Lands, Placements: make([]TMDBPlacement, 0, len(*r.TMDBTV))}
	for _, t := range *r.TMDBTV {
		s.Placements = append(s.Placements, TMDBPlacement{TMDBEpisode{t.on(a.TMDBTVID), t.Season, t.Episode + off}, t.Share, t.EpisodeIDs[off]})
	}
	return s
}

// episodeSpan is the episodes from to to, both included, of one kind of
// one anime; from > to is an empty span.
type episodeSpan struct {
	kind     Kind
	from, to int
}

// partRange is the span p names on a: a combined part names every regular
// episode, and a part with no range 1 to the kind's last.
func partRange(a *Anime, p Part) episodeSpan {
	switch {
	case p.Combined:
		return episodeSpan{kind: Regular, from: 1, to: a.Last.Regular}
	case p.Start > 0:
		return episodeSpan{kind: p.Kind, from: p.Start, to: p.End}
	}
	return episodeSpan{kind: p.Kind, from: 1, to: a.Last.Of(p.Kind)}
}

// firstRun is the index in runs, sorted as a row's runs are, of the first
// run of s's kind that ends at or after s.from; else of the first run of a
// later kind; else len(runs).
func (s episodeSpan) firstRun(runs []Run) int {
	o := s.kind.order()
	return sort.Search(len(runs), func(i int) bool {
		ro := runs[i].Kind.order()
		return ro > o || ro == o && runs[i].End >= s.from
	})
}

// Episodes expands e's parts into its episodes, in order.
func (x *Index) Episodes(e Entry) []EntryEpisode {
	var out []EntryEpisode
	for _, p := range e.Parts {
		a := x.row(p.AniDBID)
		if a == nil {
			continue
		}
		s := partRange(a, p)
		if p.Combined {
			if s.to == 0 {
				continue
			}
			ep := EntryEpisode{Number: len(out) + 1}
			for n := s.from; n <= s.to; n++ {
				ep.Refs = append(ep.Refs, named(a, s.kind, n))
			}
			out = append(out, ep)
			continue
		}
		for n := s.from; n <= s.to; n++ {
			out = append(out, EntryEpisode{Number: len(out) + 1, Refs: []AniDBEpisode{named(a, s.kind, n)}})
		}
	}
	return out
}

// named is a's episode n of kind k with its AniDB episode id, if listed.
func named(a *Anime, k Kind, n int) AniDBEpisode {
	ep := AniDBEpisode{AniDB: a.AniDBID, Kind: k, Number: n}
	if r := covering(a.Episodes, k, n); r != nil && r.AniDBEpisodeIDs != nil {
		ep.ID = r.AniDBEpisodeIDs[n-r.Start]
	}
	return ep
}

// Routes are what e reaches through its parts.
func (x *Index) Routes(e Entry) Routes {
	var r Routes
	seen, films := map[int]bool{}, map[string]int{}
	for _, p := range e.Parts {
		a := x.row(p.AniDBID)
		if a == nil {
			continue
		}
		r.addPart(a, p, seen)
		r.addFilms(a, p, films)
	}
	return r
}

// addPart adds the series p's episodes land on, else a's TVDBID.
func (r *Routes) addPart(a *Anime, p Part, seen map[int]bool) {
	landed := false
	for run := range crossed(a.Episodes, partRange(a, p)) {
		if run == nil {
			continue
		}
		for _, t := range run.targets() {
			r.addSeries(seen, t.on(a.TVDBID))
			landed = true
		}
	}
	if !landed {
		r.addSeries(seen, a.TVDBID)
	}
}

// addSeries appends s to r's series unless it is 0 or in seen.
func (r *Routes) addSeries(seen map[int]bool, s int) {
	if s > 0 && !seen[s] {
		seen[s] = true
		r.TVDB = append(r.TVDB, s)
	}
}

// addFilms adds each of p's AniDB episodes, in number order, to the film
// its run states, else to NoFilm. It walks p's runs once, and films
// holds each film's place in r.Films by its movies, so a run finds its
// film once for all its episodes.
func (r *Routes) addFilms(a *Anime, p Part, films map[string]int) {
	s := partRange(a, p)
	if s.from > s.to {
		return
	}
	runs, n := a.Episodes, s.from
	for i := s.firstRun(runs); i < len(runs) && runs[i].Kind == s.kind && runs[i].Start <= s.to; i++ {
		run := &runs[i]
		lo, hi := max(run.Start, n), min(run.End, s.to)
		r.NoFilm += lo - n
		n = hi + 1
		if run.TMDBMovies == nil {
			r.NoFilm += hi - lo + 1
			continue
		}
		key := fmt.Sprint(run.TMDBMovies)
		f, ok := films[key]
		if !ok {
			f = len(r.Films)
			films[key] = f
			r.Films = append(r.Films, FilmRoute{TMDBMovies: slices.Clone(run.TMDBMovies)})
		}
		for off := lo - run.Start; off <= hi-run.Start; off++ {
			r.Films[f].Refs = append(r.Films[f].Refs, episodeAt(a.AniDBID, run, off))
		}
	}
	r.NoFilm += max(s.to-n+1, 0)
}

// crossed yields, in episode order, each run of s's kind holding an
// episode of s, and nil once for each stretch of s no run covers.
func crossed(runs []Run, s episodeSpan) iter.Seq[*Run] {
	return func(yield func(*Run) bool) {
		next := s.from
		for i := s.firstRun(runs); next <= s.to && i < len(runs) && runs[i].Kind == s.kind && runs[i].Start <= s.to; i++ {
			if runs[i].Start > next && !yield(nil) {
				return
			}
			if !yield(&runs[i]) {
				return
			}
			next = runs[i].End + 1
		}
		if next <= s.to {
			yield(nil)
		}
	}
}

// Movies is the TMDB movies of e's episodes: one list per distinct work,
// that is per distinct list an episode states, in episode order. An
// episode stating none adds nothing.
func (x *Index) Movies(e Entry) [][]int {
	var out [][]int
	for _, p := range e.Parts {
		a := x.row(p.AniDBID)
		if a == nil {
			continue
		}
		for r := range crossed(a.Episodes, partRange(a, p)) {
			if r == nil || r.TMDBMovies == nil || slices.ContainsFunc(out, func(l []int) bool { return slices.Equal(l, r.TMDBMovies) }) {
				continue
			}
			out = append(out, slices.Clone(r.TMDBMovies))
		}
	}
	return out
}

// TVDBSeasons groups e's episodes per TVDB series and season by their
// OnTVDB reading, on each series one of them names, in the order they
// first name it. Every entry episode counts on every such series, read as
// TVDBReading.On reads it there: once per season it lands on, and where
// it lands on none, as unstated or as nowhere.
func (x *Index) TVDBSeasons(e Entry) []SeriesSeasons {
	out := []SeriesSeasons{}
	at := map[int]int{}
	var all tally
	var landed []tally
	for _, ep := range x.Episodes(e) {
		r := x.OnTVDB(ep)
		all.add(r.Unstated)
		for _, sr := range r.Series {
			i, ok := at[sr.Series]
			if !ok {
				i = len(out)
				at[sr.Series] = i
				out = append(out, SeriesSeasons{Series: sr.Series})
				landed = append(landed, tally{})
			}
			if len(sr.Seasons) > 0 {
				landed[i].add(r.Unstated)
				out[i].add(sr, ep.Number)
			}
		}
	}
	for i := range out {
		out[i].Nowhere, out[i].Unstated = all.stated-landed[i].stated, all.unstated-landed[i].unstated
	}
	return out
}

// tally counts entry episodes apart by whether one of their AniDB episodes
// has nothing stated. TVDBReading.On reads one landing on no season of a
// series as unstated there exactly when it has, so a series' unstated and
// nowhere counts are the entry's tallies less the episodes landing there.
type tally struct{ stated, unstated int }

func (t *tally) add(unstated bool) {
	if unstated {
		t.unstated++
	} else {
		t.stated++
	}
}

func (ss *SeriesSeasons) add(sr SeriesReading, episode int) {
	for _, b := range sr.Seasons {
		i, found := slices.BinarySearchFunc(ss.Seasons, b.Season, func(se SeasonEpisodes, season int) int { return cmp.Compare(se.Season, season) })
		if !found {
			ss.Seasons = slices.Insert(ss.Seasons, i, SeasonEpisodes{Season: b.Season})
		}
		if se := &ss.Seasons[i]; b.Default {
			se.Default = append(se.Default, episode)
		} else {
			se.Stated = append(se.Stated, episode)
		}
	}
}

// OnTVDB reads every AniDB episode of ep on TVDB, the one aggregate of an
// entry episode's landings that TVDBSeasons and other readers derive from.
// Each placement counts on its series, and each AniDB episode of an anime
// with a TVDBID also reads on that series, so one landing only elsewhere
// lands on no season there. ep comes from Episodes; a ref the document
// does not hold reads as Off.
func (x *Index) OnTVDB(ep EntryEpisode) TVDBReading {
	var r TVDBReading
	at := map[int]int{}
	for _, ref := range ep.Refs {
		st, _ := x.Episode(ref.Ref)
		if st.TVDB == nil {
			r.Off = true
			continue
		}
		r.Unstated = r.Unstated || st.TVDB.State == Unstated
		if a := x.row(ref.AniDB); a.TVDBID > 0 {
			r.reading(at, a.TVDBID)
		}
		for _, p := range st.TVDB.Placements {
			r.reading(at, p.Series).add(p)
		}
	}
	for i := range r.Series {
		r.Series[i].Unstated = len(r.Series[i].Seasons) == 0 && r.Unstated
	}
	return r
}

// reading is r's reading on series, added last when r has none; at maps
// each series to its reading's index.
func (r *TVDBReading) reading(at map[int]int, series int) *SeriesReading {
	i, ok := at[series]
	if !ok {
		i = len(r.Series)
		at[series] = i
		r.Series = append(r.Series, SeriesReading{Series: series})
	}
	return &r.Series[i]
}

func (sr *SeriesReading) add(p Placement) {
	i, found := slices.BinarySearchFunc(sr.Seasons, p.Season, func(b SeasonBasis, season int) int { return cmp.Compare(b.Season, season) })
	if !found {
		sr.Seasons = slices.Insert(sr.Seasons, i, SeasonBasis{Season: p.Season})
	}
	sr.Seasons[i].Default = sr.Seasons[i].Default || p.Default
}

// AtTVDB is every AniDB episode landing on at, stated or by default, by
// AniDB id, kind and number. Two or more is an ambiguity the caller sees.
func (x *Index) AtTVDB(at TVDBEpisode) []Landing {
	return landingsAt(x, x.tvdb[at.Series], at.Series, OrderSlot{at.Season, at.Episode}, tvdbOf)
}

// AtTMDBTV is every AniDB episode on at, by AniDB id, kind and number; a
// combined TMDB episode answers each of them.
func (x *Index) AtTMDBTV(at TMDBEpisode) []Landing {
	return landingsAt(x, x.tmdb[at.Show], at.Show, OrderSlot{at.Season, at.Episode}, tmdbOf)
}

// tvdbOf is r's TVDB targets and a's series, the one a target naming
// none is on.
func tvdbOf(a *Anime, r *Run) (ts []Target, series int) { return r.targets(), a.TVDBID }

// tmdbOf is r's TMDB TV targets and a's show, the one a target naming
// none is on.
func tmdbOf(a *Anime, r *Run) (ts []TMDBTarget, show int) { return r.tmdbTargets(), a.TMDBTVID }

// AtTMDBTVEpisodeID is AtTMDBTV of the TMDB episode of id, nil when no
// target gives id.
func (x *Index) AtTMDBTVEpisodeID(id int) []Landing {
	ep, ok := x.tmdbIDs[id]
	if !ok {
		return nil
	}
	return x.AtTMDBTV(ep)
}

// located is a run target: rowRef with the slot as its key, whether it
// rests only on a default, and its share of the slot.
type located interface {
	rowRef
	byDefault() bool
	share() Share
}

func (t Target) byDefault() bool   { return t.Default }
func (t Target) share() Share      { return t.Share }
func (TMDBTarget) byDefault() bool { return false }
func (t TMDBTarget) share() Share  { return t.Share }

// landingsAt is every episode of rows' runs whose targets, which list
// gives with their row's id, land on slot at of on, sorted as AtTVDB.
func landingsAt[T located](x *Index, rows []int, on int, at OrderSlot, list func(*Anime, *Run) ([]T, int)) []Landing {
	var out []Landing
	for _, i := range rows {
		a := &x.doc.Anime[i]
		for j := range a.Episodes {
			r := &a.Episodes[j]
			ts, row := list(a, r)
			for _, t := range ts {
				season, episode := t.key()
				if off := at.Episode - episode; t.on(row) == on && season == at.Season && off >= 0 && off <= r.End-r.Start {
					out = append(out, Landing{AniDBEpisode: episodeAt(a.AniDBID, r, off), Default: t.byDefault(), Share: t.share()})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(p, q Landing) int {
		return cmp.Or(cmp.Compare(p.AniDB, q.AniDB), cmp.Compare(p.Kind.order(), q.Kind.order()), cmp.Compare(p.Number, q.Number))
	})
	return out
}

// episodeAt is anime aid's episode off places into r, with its AniDB
// episode id when r lists one.
func episodeAt(aid int, r *Run, off int) AniDBEpisode {
	ep := AniDBEpisode{AniDB: aid, Kind: r.Kind, Number: r.Start + off}
	if r.AniDBEpisodeIDs != nil {
		ep.ID = r.AniDBEpisodeIDs[off]
	}
	return ep
}

// AtTVDBEpisodeID is every AniDB episode on the TVDB record id: for a
// record a target names, AtTVDB of its official slot, whether or not each
// placement there holds the id; for one only order-only records name, the
// episodes that are it, OrderOnly, sorted as AtTVDB; nil for any other id.
// A reader holding a TVDB episode by id, in any order, starts here.
func (x *Index) AtTVDBEpisodeID(id int) []Landing {
	if ep, ok := x.tvdbIDs[id]; ok {
		return x.AtTVDB(ep)
	}
	return slices.Clone(x.orderOnly[id])
}

// givenID is an episode id that target j of run i gives, with its episode.
type givenID[E any] struct {
	ep   E
	id   int
	i, j int
}

// tvdbEpisodeIDs yields each TVDB episode a's targets give an id, with it.
func tvdbEpisodeIDs(a *Anime) iter.Seq[givenID[TVDBEpisode]] {
	return func(yield func(givenID[TVDBEpisode]) bool) {
		for i := range a.Episodes {
			for j, t := range a.Episodes[i].targets() {
				for off, id := range t.EpisodeIDs {
					if !yield(givenID[TVDBEpisode]{TVDBEpisode{t.on(a.TVDBID), t.Season, t.Episode + off}, id, i, j}) {
						return
					}
				}
			}
		}
	}
}

// targets is r's TVDB targets, none when it states nothing there.
func (r *Run) targets() []Target {
	if r.TVDB == nil {
		return nil
	}
	return *r.TVDB
}

// tmdbEpisodeIDs yields each TMDB TV episode a's targets name, with its id.
func tmdbEpisodeIDs(a *Anime) iter.Seq[givenID[TMDBEpisode]] {
	return func(yield func(givenID[TMDBEpisode]) bool) {
		for i := range a.Episodes {
			for j, t := range a.Episodes[i].tmdbTargets() {
				for off, id := range t.EpisodeIDs {
					if !yield(givenID[TMDBEpisode]{TMDBEpisode{t.on(a.TMDBTVID), t.Season, t.Episode + off}, id, i, j}) {
						return
					}
				}
			}
		}
	}
}

// tmdbTargets is r's TMDB TV targets, none when it states nothing there.
func (r *Run) tmdbTargets() []TMDBTarget {
	if r.TMDBTV == nil {
		return nil
	}
	return *r.TMDBTV
}

// AtTMDBMovie is every AniDB episode stated to be TMDB movie id, by AniDB
// id, kind and number.
func (x *Index) AtTMDBMovie(id int) []Landing {
	var out []Landing
	for _, i := range x.movies[id] {
		a := &x.doc.Anime[i]
		for j := range a.Episodes {
			r := &a.Episodes[j]
			if _, ok := slices.BinarySearch(r.TMDBMovies, id); !ok {
				continue
			}
			for off := range r.End - r.Start + 1 {
				out = append(out, Landing{AniDBEpisode: episodeAt(a.AniDBID, r, off), Share: r.TMDBMoviesShare})
			}
		}
	}
	return out
}

// Series lists the AniDB anime whose regular episodes land on TVDB series,
// in TVDB order: by first landing, default targets included.
func (x *Index) Series(series int) []Span {
	var out []Span
	for _, i := range x.tvdb[series] {
		a := &x.doc.Anime[i]
		if rc, ok := reachOf(a, series, tvdbOf); ok {
			out = append(out, Span{TVDBEpisode{series, rc.first.Season, rc.first.Episode}, TVDBEpisode{series, rc.last.Season, rc.last.Episode}, a.AniDBID, rc.exact})
		}
	}
	slices.SortStableFunc(out, func(a, b Span) int {
		return cmp.Or(cmp.Compare(a.First.Season, b.First.Season), cmp.Compare(a.First.Episode, b.First.Episode), cmp.Compare(a.AniDB, b.AniDB))
	})
	return out
}

// TMDBTVShow lists the AniDB anime whose regular episodes are on TMDB TV
// show, by first episode there.
func (x *Index) TMDBTVShow(show int) []TMDBSpan {
	var out []TMDBSpan
	for _, i := range x.tmdb[show] {
		a := &x.doc.Anime[i]
		if rc, ok := reachOf(a, show, tmdbOf); ok {
			out = append(out, TMDBSpan{TMDBEpisode{show, rc.first.Season, rc.first.Episode}, TMDBEpisode{show, rc.last.Season, rc.last.Episode}, a.AniDBID})
		}
	}
	slices.SortStableFunc(out, func(a, b TMDBSpan) int {
		return cmp.Or(cmp.Compare(a.First.Season, b.First.Season), cmp.Compare(a.First.Episode, b.First.Episode), cmp.Compare(a.AniDB, b.AniDB))
	})
	return out
}

// reach is the range of an anime's regular landings on one series or
// show, exact when none rests only on a default.
type reach struct {
	first, last OrderSlot
	exact       bool
}

// reachOf is the earliest and the latest slot of on where a regular
// target of a, which list gives with its row's id, places an episode; the
// slots between them may hold none. False when no regular target is on on.
func reachOf[T located](a *Anime, on int, list func(*Anime, *Run) ([]T, int)) (reach, bool) {
	rc := reach{exact: true}
	found := false
	for j := range a.Episodes {
		r := &a.Episodes[j]
		if r.Kind != Regular {
			continue
		}
		ts, row := list(a, r)
		for _, t := range ts {
			if t.on(row) == on {
				season, episode := t.key()
				l := reach{first: OrderSlot{season, episode}, last: OrderSlot{season, episode + r.End - r.Start}, exact: !t.byDefault()}
				if found {
					rc.widen(l)
				} else {
					rc = l
				}
				found = true
			}
		}
	}
	return rc, found
}

// widen makes rc reach l's landings too, exact while both are.
func (rc *reach) widen(l reach) {
	if l.first.before(rc.first) {
		rc.first = l.first
	}
	if rc.last.before(l.last) {
		rc.last = l.last
	}
	rc.exact = rc.exact && l.exact
}

func (s OrderSlot) before(t OrderSlot) bool {
	return s.Season < t.Season || s.Season == t.Season && s.Episode < t.Episode
}

// Orders is the TVDB table's row of series, false for none or on a version
// 2 index.
func (x *Index) Orders(series int) (SeriesOrders, bool) {
	i, ok := x.orders[series]
	if !ok {
		return SeriesOrders{}, false
	}
	return copySeriesOrders(&x.doc.TVDB[i]), true
}

// order is order typ of series' live row, nil for none.
func (x *Index) order(series int, typ string) *Order {
	i, ok := x.orders[series]
	if !ok {
		return nil
	}
	s := &x.doc.TVDB[i]
	for j := range s.Orders {
		if s.Orders[j].Type == typ {
			return &s.Orders[j]
		}
	}
	return nil
}

// InOrder is every slot at which order typ of series places record id, by
// season then episode, each once; nil for no live row, no such order, or a
// record the order drops.
func (x *Index) InOrder(series int, typ string, id int) []OrderSlot {
	o := x.order(series, typ)
	if o == nil {
		return nil
	}
	var out []OrderSlot
	for _, r := range o.Episodes {
		for k, rid := range r.EpisodeIDs {
			if rid == id {
				out = append(out, OrderSlot{r.Season, r.Episode + k})
			}
		}
	}
	return out
}

// AtOrderSlot is, for each record order typ of at.Series places at that
// slot, the episodes AtTVDBEpisodeID gives it, with its RecordID; by
// record id, then AniDB id, kind and number. Canonical runs place several
// records at one slot as one-record runs in id order, so none is sorted.
func (x *Index) AtOrderSlot(typ string, at TVDBEpisode) []OrderLanding {
	o := x.order(at.Series, typ)
	if o == nil {
		return nil
	}
	var out []OrderLanding
	for _, r := range o.Episodes {
		if k := at.Episode - r.Episode; r.Season == at.Season && k >= 0 && k < len(r.EpisodeIDs) {
			id := r.EpisodeIDs[k]
			for _, l := range x.AtTVDBEpisodeID(id) {
				out = append(out, OrderLanding{l, id})
			}
		}
	}
	return out
}

// OrderOnly is the TVDB records ref's episode is that only a non-official
// order places, series resolved, by series then id, each once; nil for
// none or an unknown ref.
func (x *Index) OrderOnly(ref Ref) []TVDBRecord {
	a := x.row(ref.AniDB)
	if a == nil || ref.Kind.order() < 0 {
		return nil
	}
	r := covering(a.Episodes, ref.Kind, ref.Number)
	if r == nil || r.TVDBOrderOnly == nil {
		return nil
	}
	out := make([]TVDBRecord, 0, len(r.TVDBOrderOnly))
	for _, o := range r.TVDBOrderOnly {
		out = append(out, TVDBRecord{o.on(a.TVDBID), o.EpisodeIDs[ref.Number-r.Start]})
	}
	slices.SortFunc(out, func(p, q TVDBRecord) int { return cmp.Or(cmp.Compare(p.Series, q.Series), cmp.Compare(p.ID, q.ID)) })
	return out
}

func copyEntry(e *Entry) Entry {
	c := *e
	c.Parts = slices.Clone(e.Parts)
	if e.IDs != nil {
		c.IDs = &IDs{AniDB: slices.Clone(e.IDs.AniDB), MAL: slices.Clone(e.IDs.MAL)}
	}
	return c
}

func copyAnime(a *Anime) Anime {
	c := *a
	c.MALIDs = slices.Clone(a.MALIDs)
	c.Episodes = make([]Run, len(a.Episodes))
	for i, r := range a.Episodes {
		r.TVDB = copyTargets(r.TVDB, func(t *Target) { t.EpisodeIDs = slices.Clone(t.EpisodeIDs) })
		r.TMDBTV = copyTargets(r.TMDBTV, func(t *TMDBTarget) { t.EpisodeIDs = slices.Clone(t.EpisodeIDs) })
		r.TVDBOrderOnly = slices.Clone(r.TVDBOrderOnly)
		for j := range r.TVDBOrderOnly {
			r.TVDBOrderOnly[j].EpisodeIDs = slices.Clone(r.TVDBOrderOnly[j].EpisodeIDs)
		}
		r.AniDBEpisodeIDs, r.TMDBMovies = slices.Clone(r.AniDBEpisodeIDs), slices.Clone(r.TMDBMovies)
		c.Episodes[i] = r
	}
	if a.Episodes == nil {
		c.Episodes = nil
	}
	return c
}

// copyTargets copies a run's target list, keeping nil and empty apart, and
// deepens each copy with deep.
func copyTargets[T any](ts *[]T, deep func(*T)) *[]T {
	if ts == nil {
		return nil
	}
	c := slices.Clone(*ts)
	if c == nil {
		c = []T{}
	}
	for i := range c {
		deep(&c[i])
	}
	return &c
}

func copySeriesOrders(s *SeriesOrders) SeriesOrders {
	c := *s
	c.Orders = slices.Clone(s.Orders)
	for i := range c.Orders {
		o := &c.Orders[i]
		o.Seasons = slices.Clone(o.Seasons)
		for j := range o.Seasons {
			o.Seasons[j].IDs = slices.Clone(o.Seasons[j].IDs)
		}
		o.Episodes = slices.Clone(o.Episodes)
		for j := range o.Episodes {
			o.Episodes[j].EpisodeIDs = slices.Clone(o.Episodes[j].EpisodeIDs)
		}
	}
	return c
}
