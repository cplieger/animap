package mapread

import (
	"cmp"
	"errors"
	"fmt"
)

// validate checks what one row cannot: the table orders, the runs against
// their row, the TVDB and TMDB TV episode ids across rows, every part
// against the anime it names, and against lim.MaxEpisodes the episodes the
// parts name and those the runs' movies name. On a version 3 document it
// first reads the TVDB table, fills each record-form target's slot from it
// and holds the order-only records to it, then holds every table row to a
// series the anime name.
func validate(doc *Document, lim Limits) error {
	var table *orderTable
	if doc.Version == version3 {
		var err error
		if table, err = newOrderTable(doc.TVDB); err != nil {
			return err
		}
	}
	byID := make(map[int]*Anime, len(doc.Anime))
	tvdb, tmdb := newBijection[TVDBEpisode](&tvdbRefs), newBijection[TMDBEpisode](&tmdbRefs)
	movies := 0
	for i := range doc.Anime {
		a := &doc.Anime[i]
		if i > 0 && a.AniDBID <= doc.Anime[i-1].AniDBID {
			return invalid("anime", i, "anidb_id %d is not after %d", a.AniDBID, doc.Anime[i-1].AniDBID)
		}
		if err := checkRow(table, a, tvdb, tmdb); err != nil {
			return invalid("anime", i, "%v", err)
		}
		var ok bool
		if movies, ok = addMovieEpisodes(movies, a, lim.MaxEpisodes); !ok {
			return fmt.Errorf("%w: the runs' tmdb_movies name more than %d AniDB episodes", ErrTooLarge, lim.MaxEpisodes)
		}
		byID[a.AniDBID] = a
	}
	if table != nil {
		if err := checkNamedSeries(doc); err != nil {
			return err
		}
	}
	return validateEntries(doc.Entries, byID, lim)
}

// checkRow holds row a to its runs and, on version 3, to the table,
// table being nil on version 2: it fills each record-form target's slot
// from the table before the run checks and holds the order-only records
// to it after them. It then adds the row's TVDB and TMDB TV episode ids
// to the sets that span the rows.
func checkRow(table *orderTable, a *Anime, tvdb bijection[TVDBEpisode], tmdb bijection[TMDBEpisode]) error {
	if table != nil {
		if err := table.fillRecords(a); err != nil {
			return err
		}
	}
	if err := validateRuns(a); err != nil {
		return err
	}
	if table != nil {
		if err := table.orderOnly(a); err != nil {
			return err
		}
	}
	if err := tvdb.add(tvdbEpisodeIDs(a)); err != nil {
		return err
	}
	return tmdb.add(tmdbEpisodeIDs(a))
}

// addMovieEpisodes adds to named each episode of a's runs once per movie
// it states, what Index.AtTMDBMovie expands over every movie, false when
// that is over limit.
func addMovieEpisodes(named int, a *Anime, limit int) (int, bool) {
	for i := range a.Episodes {
		r := &a.Episodes[i]
		for range r.TMDBMovies {
			var ok bool
			if named, ok = addEpisodes(named, r.End-r.Start+1, limit); !ok {
				return named, false
			}
		}
	}
	return named, true
}

// validateEntries checks the entries' order and parts, and the episodes
// the parts name against lim.MaxEpisodes.
func validateEntries(entries []Entry, byID map[int]*Anime, lim Limits) error {
	named := 0
	for i := range entries {
		if err := entryOrder(entries, i); err != nil {
			return invalid("entries", i, "%v", err)
		}
		for j, p := range entries[i].Parts {
			if err := validatePart(p, byID[p.AniDBID]); err != nil {
				return invalid("entries", i, "parts[%d]: %v", j, err)
			}
			var ok bool
			if named, ok = addEpisodes(named, partEpisodes(p, byID[p.AniDBID]), lim.MaxEpisodes); !ok {
				return fmt.Errorf("%w: the entries name more than %d AniDB episodes", ErrTooLarge, lim.MaxEpisodes)
			}
		}
	}
	return nil
}

// addEpisodes is named+n, false when that is over limit. It compares
// before adding: on a 32-bit int the sum itself can wrap.
func addEpisodes(named, n, limit int) (int, bool) {
	if n > limit-named {
		return named, false
	}
	return named + n, true
}

// partEpisodes is how many AniDB episodes p names, as Index.Episodes
// expands it.
func partEpisodes(p Part, a *Anime) int {
	_, from, to := partRange(a, p)
	return to - from + 1
}

func invalid(table string, i int, format string, args ...any) error {
	return fmt.Errorf("%w: %s[%d]: %s", ErrInvalid, table, i, fmt.Sprintf(format, args...))
}

// entryOrder holds the entries ascending by AniList id.
func entryOrder(entries []Entry, i int) error {
	if i > 0 && entries[i].AniListID <= entries[i-1].AniListID {
		return fmt.Errorf("AniList %d is not after %d", entries[i].AniListID, entries[i-1].AniListID)
	}
	return nil
}

// validateRuns holds a's runs to their row.
func validateRuns(a *Anime) error {
	for i := range a.Episodes {
		r := &a.Episodes[i]
		if err := validateRun(a, i); err != nil {
			return fmt.Errorf("episodes[%d] (%s %d-%d): %w", i, r.Kind, r.Start, r.End, err)
		}
	}
	return nil
}

func validateRun(a *Anime, i int) error {
	r := &a.Episodes[i]
	if err := runRange(a, r); err != nil {
		return err
	}
	if i > 0 {
		if err := r.follows(&a.Episodes[i-1]); err != nil {
			return err
		}
	}
	if r.TVDB != nil && len(*r.TVDB) == 0 && a.TVDBID == 0 {
		return errors.New("states tvdb [] on a row with no tvdb_id")
	}
	if err := checkRefs(&tvdbRefs, a.TVDBID, r.targets()); err != nil {
		return err
	}
	if err := checkRefs(&tmdbRefs, a.TMDBTVID, r.tmdbTargets()); err != nil {
		return err
	}
	if err := checkRefs(&orderOnlyRefs, a.TVDBID, r.TVDBOrderOnly); err != nil {
		return err
	}
	if saysNothing(a, r) {
		return errors.New("lists no AniDB episode and states no landing, which no run says")
	}
	return nil
}

// saysNothing reports whether run r of row a lists no AniDB episode and
// states no landing: its tvdb is [], or absent on a row with no tvdb_id,
// it has no tmdb_movies, and its tmdb_tv is [] or absent.
func saysNothing(a *Anime, r *Run) bool {
	noTVDB := r.TVDB == nil && a.TVDBID == 0 || r.TVDB != nil && len(*r.TVDB) == 0
	return r.AniDBEpisodeIDs == nil && r.TMDBMovies == nil && noTVDB && noTMDBTV(r)
}

// follows holds run r after p, the run before it: later in kind and
// number order, with no overlap, and not continuing it.
func (r *Run) follows(p *Run) error {
	if pk, k := p.Kind.order(), r.Kind.order(); pk > k || pk == k && r.Start <= p.End {
		return fmt.Errorf("is not after %s %d-%d", p.Kind, p.Start, p.End)
	}
	if p.ExtendedBy(r) {
		return fmt.Errorf("continues %s %d-%d, so the two are one run", p.Kind, p.Start, p.End)
	}
	return nil
}

// rowRef is an element of a run list: own is the series or show it names,
// 0 for none; on(row) is the one it is on, own or else row, the row's id;
// and key orders the elements on one series or show.
type rowRef interface {
	own() int
	on(row int) int
	key() (int, int)
}

func (t Target) own() int                       { return t.Series }
func (t Target) key() (season, episode int)     { return t.Season, t.Episode }
func (t TMDBTarget) own() int                   { return t.Show }
func (t TMDBTarget) key() (season, episode int) { return t.Season, t.Episode }
func (o OrderOnly) own() int                    { return o.Series }
func (o OrderOnly) key() (first, second int)    { return o.EpisodeIDs[0], 0 }

// refNames names one run list in a refusal: its member, what an element
// names, the row's id of that, what an element is, and the service of its
// episode ids.
type refNames struct{ member, noun, rowID, item, service string }

var (
	tvdbRefs      = refNames{member: keyTVDB, noun: keySeries, rowID: keyTVDBID, item: "target", service: "TVDB"}
	tmdbRefs      = refNames{member: "tmdb_tv", noun: "show", rowID: "tmdb_tv_id", item: "target", service: "TMDB"}
	orderOnlyRefs = refNames{member: "tvdb_order_only", noun: keySeries, rowID: keyTVDBID, item: "object", service: "TVDB"}
)

// checkRefs holds one run list to its row, whose id of that service is
// row: an element names an id other than row, names one when row is 0, and
// the elements ascend strictly by resolved id, then key, the order v2
// writes targets in.
func checkRefs[T rowRef](n *refNames, row int, list []T) error {
	for j, t := range list {
		switch {
		case t.own() == 0 && row == 0:
			return fmt.Errorf("%s[%d] names no %s on a row with no %s", n.member, j, n.noun, n.rowID)
		case t.own() > 0 && t.own() == row:
			return fmt.Errorf("%s[%d] names %s %d, the row's %s", n.member, j, n.noun, t.own(), n.rowID)
		case j > 0 && !orderOf(list[j-1], row).before(orderOf(t, row)):
			return fmt.Errorf("%s[%d] is not after the %s before it", n.member, j, n.item)
		}
	}
	return nil
}

// refOrder is where an element of a run list sorts: by the id it is on,
// then by its key.
type refOrder struct{ on, first, second int }

func orderOf[T rowRef](t T, row int) refOrder {
	first, second := t.key()
	return refOrder{on: t.on(row), first: first, second: second}
}

func (o refOrder) before(next refOrder) bool {
	return cmp.Or(cmp.Compare(o.on, next.on), cmp.Compare(o.first, next.first), cmp.Compare(o.second, next.second)) < 0
}

// runRange holds r's ids and end to its row: ids only with AniDB's list,
// and an end past last only on regular episodes AniDB lists past the
// count, which state nothing on TVDB, TMDB TV or TMDB movies and name no
// order-only record.
func runRange(a *Anime, r *Run) error {
	listed := r.AniDBEpisodeIDs != nil
	pastCount := r.Kind == Regular && listed && r.TVDB == nil && r.TMDBMovies == nil && r.TMDBTV == nil && r.TVDBOrderOnly == nil
	switch last := a.Last.Of(r.Kind); {
	case listed && !a.EpisodesListed:
		return errors.New("lists AniDB episode ids on a row without episodes_listed")
	case r.End > last && !pastCount:
		return fmt.Errorf("ends past last.%s %d, which only a regular run of listed episodes stating no landing may", r.Kind, last)
	}
	return nil
}

// validatePart holds p to the anime it names. A part with no range may
// name a kind the anime has no last of yet, and then names no episodes.
func validatePart(p Part, a *Anime) error {
	switch {
	case a == nil:
		return fmt.Errorf("names AniDB %d, which has no anime row", p.AniDBID)
	case p.Start > 0 && p.End > a.Last.Of(p.Kind):
		return fmt.Errorf("ends at %s %d, past AniDB %d's last %d", p.Kind, p.End, p.AniDBID, a.Last.Of(p.Kind))
	}
	return nil
}
