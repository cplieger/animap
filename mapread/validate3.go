package mapread

import (
	"cmp"
	"fmt"
)

// orderTable is a version 3 document's TVDB table as the validator and
// the index read it.
type orderTable struct {
	rows map[int]*tableRow
}

// tableRow is one row's facts: each record's slot in the official order
// and how many records each official slot holds, and the records only a
// non-official order places.
type tableRow struct {
	row    *SeriesOrders
	aired  map[int]orderSlot
	held   map[orderSlot]int
	others map[int]bool
}

// newOrderTable reads the table, holding it to the rules that compare its
// rows: rows ascending by series, each once; a season record id once in
// the document; a record in one row only.
func newOrderTable(rows []SeriesOrders) (*orderTable, error) {
	t := &orderTable{rows: make(map[int]*tableRow, len(rows))}
	seasonIDs, recordRow := map[int]int{}, map[int]int{}
	for i := range rows {
		s := &rows[i]
		if i > 0 && s.Series <= rows[i-1].Series {
			return nil, invalid(keyTVDB, i, "series %d is not after %d", s.Series, rows[i-1].Series)
		}
		tr := &tableRow{row: s, aired: map[int]orderSlot{}, held: map[orderSlot]int{}, others: map[int]bool{}}
		for j := range s.Orders {
			o := &s.Orders[j]
			for _, c := range o.Seasons {
				for _, id := range c.IDs {
					if had, ok := seasonIDs[id]; ok {
						return nil, invalid(keyTVDB, i, "season record %d is also in series %d", id, had)
					}
					seasonIDs[id] = s.Series
				}
			}
			for _, r := range o.Episodes {
				for k, id := range r.EpisodeIDs {
					if had, ok := recordRow[id]; ok && had != s.Series {
						return nil, invalid(keyTVDB, i, "record %d is also in series %d", id, had)
					}
					recordRow[id] = s.Series
					at := orderSlot{r.Season, r.Episode + k}
					if j == 0 {
						tr.aired[id] = at
						tr.held[at]++
					} else {
						tr.others[id] = true
					}
				}
			}
		}
		t.rows[s.Series] = tr
	}
	return t, nil
}

// live is the live row of series, nil for none or a dead one.
func (t *orderTable) live(series int) *tableRow {
	if r := t.rows[series]; r != nil && !r.row.Dead {
		return r
	}
	return nil
}

// fillRecords gives each record-form target of a's runs its official slot
// from the table: every record in its series' official order on a live
// row, the only record of its slot, consecutive records at consecutive
// episodes of one season.
func (t *orderTable) fillRecords(a *Anime) error {
	for i := range a.Episodes {
		r := &a.Episodes[i]
		if r.TVDB == nil {
			continue
		}
		for j := range *r.TVDB {
			tg := &(*r.TVDB)[j]
			if tg.EpisodeIDs == nil {
				continue
			}
			if err := t.fill(tg, tg.on(a.TVDBID)); err != nil {
				return fmt.Errorf("episodes[%d].tvdb[%d]: %w", i, j, err)
			}
		}
	}
	return nil
}

func (t *orderTable) fill(tg *Target, series int) error {
	row := t.live(series)
	if row == nil {
		return fmt.Errorf("names its records on series %d, which has no live row in tvdb", series)
	}
	first := orderSlot{}
	for i, id := range tg.EpisodeIDs {
		at, ok := row.aired[id]
		switch {
		case !ok:
			return fmt.Errorf("record %d is not in series %d's official order", id, series)
		case row.held[at] > 1:
			return fmt.Errorf("record %d shares its official slot S%dE%d with another record", id, at.season, at.episode)
		case i == 0:
			first = at
		case at != orderSlot{first.season, first.episode + i}:
			return fmt.Errorf("record %d is not at the official slot after record %d", id, tg.EpisodeIDs[i-1])
		}
	}
	tg.Season, tg.Episode = first.season, first.episode
	return nil
}

// orderOnly holds a's order-only records to the table: each on a live row
// of its series, in a non-official order and not in the official one; the
// objects sorted by series, then first id.
func (t *orderTable) orderOnly(a *Anime) error {
	for i := range a.Episodes {
		r := &a.Episodes[i]
		for j, o := range r.TVDBOrderOnly {
			series := resolved(o.Series, a.TVDBID)
			at := fmt.Sprintf("episodes[%d].tvdb_order_only[%d]", i, j)
			switch {
			case series == 0:
				return fmt.Errorf("%s names no series on a row with no tvdb_id", at)
			case o.Series > 0 && o.Series == a.TVDBID:
				return fmt.Errorf("%s names series %d, the row's tvdb_id", at, o.Series)
			case j > 0 && !orderOnlyBefore(r.TVDBOrderOnly[j-1], o, a.TVDBID):
				return fmt.Errorf("%s is not after the object before it", at)
			}
			row := t.live(series)
			if row == nil {
				return fmt.Errorf("%s names series %d, which has no live row in tvdb", at, series)
			}
			for _, id := range o.EpisodeIDs {
				if _, aired := row.aired[id]; aired || !row.others[id] {
					return fmt.Errorf("%s: record %d is not only in a non-official order of series %d", at, id, series)
				}
			}
		}
	}
	return nil
}

func orderOnlyBefore(a, b OrderOnly, row int) bool {
	return cmp.Or(cmp.Compare(resolved(a.Series, row), resolved(b.Series, row)), cmp.Compare(a.EpisodeIDs[0], b.EpisodeIDs[0])) < 0
}

// named holds each table row to a series some anime's tvdb_id, target or
// order-only object names.
func (t *orderTable) named(doc *Document) error {
	names := map[int]bool{}
	for i := range doc.Anime {
		a := &doc.Anime[i]
		names[a.TVDBID] = true
		for j := range a.Episodes {
			r := &a.Episodes[j]
			for _, tg := range r.targets() {
				names[tg.on(a.TVDBID)] = true
			}
			for _, o := range r.TVDBOrderOnly {
				names[resolved(o.Series, a.TVDBID)] = true
			}
		}
	}
	for i := range doc.TVDB {
		if !names[doc.TVDB[i].Series] {
			return invalid(keyTVDB, i, "series %d is named by no anime row, target or order-only record", doc.TVDB[i].Series)
		}
	}
	return nil
}

// runTMDB holds a run's tmdb_tv to its row on show row: ascending by
// show, season and episode, each once; a show member names a show other
// than row's; and a target with no show needs the row's show.
func runTMDB(row int, tmdb *[]TMDBTarget) error {
	if tmdb == nil {
		return nil
	}
	for j, t := range *tmdb {
		switch {
		case t.Show == 0 && row == 0:
			return fmt.Errorf("tmdb_tv[%d] names no show on a row with no tmdb_tv_id", j)
		case t.Show > 0 && t.Show == row:
			return fmt.Errorf("tmdb_tv[%d] names show %d, the row's tmdb_tv_id", j, t.Show)
		case j > 0 && !tmdbBefore((*tmdb)[j-1], t, row):
			return fmt.Errorf("tmdb_tv[%d] is not after the target before it", j)
		}
	}
	return nil
}

func tmdbBefore(a, b TMDBTarget, row int) bool {
	return cmp.Or(cmp.Compare(a.on(row), b.on(row)), cmp.Compare(a.Season, b.Season), cmp.Compare(a.Episode, b.Episode)) < 0
}

// TMDBEpisode is an episode of a TMDB TV show in TMDB's default order.
type TMDBEpisode struct{ Show, Season, Episode int }

// tmdbIDs holds a document to one id per TMDB TV episode and one TMDB TV
// episode per id; several AniDB episodes may name the same pair.
type tmdbIDs struct {
	byEpisode map[TMDBEpisode]int
	byID      map[int]TMDBEpisode
}

func (m *tmdbIDs) add(a *Anime) error {
	for ep, id := range tmdbEpisodeIDs(a) {
		if had, ok := m.byEpisode[ep]; ok && had != id {
			return fmt.Errorf("TMDB TV %d S%dE%d has the episode ids %d and %d", ep.Show, ep.Season, ep.Episode, had, id)
		}
		if had, ok := m.byID[id]; ok && had != ep {
			return fmt.Errorf("TMDB episode id %d names %d S%dE%d and %d S%dE%d", id, had.Show, had.Season, had.Episode, ep.Show, ep.Season, ep.Episode)
		}
		m.byEpisode[ep], m.byID[id] = id, ep
	}
	return nil
}

// noTMDBTV reports whether r states no TMDB TV landing: tmdb_tv absent or
// empty.
func noTMDBTV(r *Run) bool { return r.TMDBTV == nil || len(*r.TMDBTV) == 0 }
