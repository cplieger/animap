package mapread

import (
	"fmt"
	"iter"
)

// orderTable is a version 3 document's TVDB table, read for the checks
// that join a run to it.
type orderTable struct {
	rows map[int]*tableRow
}

// tableRow is one row's facts: each record's slot in the official order,
// how many records each official slot holds, and every record a
// non-official order places, aired ones included.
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
	ids := tableIDs{seasons: map[int]seasonPlace{}, records: map[int]int{}}
	for i := range rows {
		s := &rows[i]
		if i > 0 && s.Series <= rows[i-1].Series {
			return nil, invalid(keyTVDB, i, "series %d is not after %d", s.Series, rows[i-1].Series)
		}
		tr := &tableRow{row: s, aired: map[int]orderSlot{}, held: map[orderSlot]int{}, others: map[int]bool{}}
		for j := range s.Orders {
			if err := ids.addOrder(tr, orderPlace{row: i, order: j}); err != nil {
				return nil, invalid(keyTVDB, i, "orders[%d].%v", j, err)
			}
		}
		t.rows[s.Series] = tr
	}
	return t, nil
}

// tableIDs is where each season record id read so far is, and the
// series each episode record read so far is in.
type tableIDs struct {
	seasons map[int]seasonPlace
	records map[int]int
}

// orderPlace is tvdb[row].orders[order].
type orderPlace struct{ row, order int }

// seasonPlace is tvdb[row].orders[order].seasons[season].
type seasonPlace struct {
	orderPlace
	season int
}

// addOrder adds order at.order of tr's row, tvdb[at.row], to ids and tr:
// its season records, each once in the document, and its episode records,
// each in one row only, the official order's at their slots.
func (ids tableIDs) addOrder(tr *tableRow, at orderPlace) error {
	series, o := tr.row.Series, &tr.row.Orders[at.order]
	for k, c := range o.Seasons {
		for m, id := range c.IDs {
			if had, ok := ids.seasons[id]; ok {
				return fmt.Errorf("seasons[%d].ids[%d]: season %d's record %d is also at tvdb[%d].orders[%d].seasons[%d]", k, m, c.Season, id, had.row, had.order, had.season)
			}
			ids.seasons[id] = seasonPlace{at, k}
		}
	}
	for n, r := range o.Episodes {
		for k, id := range r.EpisodeIDs {
			if had, ok := ids.records[id]; ok && had != series {
				return fmt.Errorf("episodes[%d].episode_ids[%d]: record %d is also in series %d", n, k, id, had)
			}
			ids.records[id] = series
			tr.add(at.order == 0, id, orderSlot{r.Season, r.Episode + k})
		}
	}
	return nil
}

// add records that an order places record id at slot at: on the
// official order, the record's slot and the slot's count; on another,
// only that some non-official order places it.
func (tr *tableRow) add(official bool, id int, at orderSlot) {
	if official {
		tr.aired[id] = at
		tr.held[at]++
		return
	}
	tr.others[id] = true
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

// orderOnly holds a's order-only records, whose runs validateRuns already
// checked, to the table: each on a live row of its series, in a
// non-official order and not in the official one.
func (t *orderTable) orderOnly(a *Anime) error {
	for i := range a.Episodes {
		r := &a.Episodes[i]
		for j, o := range r.TVDBOrderOnly {
			series := o.on(a.TVDBID)
			at := fmt.Sprintf("episodes[%d].tvdb_order_only[%d]", i, j)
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

// checkNamedSeries holds each row of doc's table to a series some
// anime's tvdb_id, target or order-only object names.
func checkNamedSeries(doc *Document) error {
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
				names[o.on(a.TVDBID)] = true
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

func (e TMDBEpisode) label() string {
	return fmt.Sprintf("TMDB TV %d S%dE%d", e.Show, e.Season, e.Episode)
}

func (e TVDBEpisode) label() string {
	return fmt.Sprintf("TVDB %d S%dE%d", e.Series, e.Season, e.Episode)
}

type episodeKey interface {
	comparable
	label() string
}

// bijection holds a document to one id per episode and one episode per
// id, so a lookup by id finds one episode; several AniDB episodes may name
// the same pair. A refusal names the run list from names.
type bijection[E episodeKey] struct {
	byEpisode map[E]int
	byID      map[int]E
	names     *refNames
}

func newBijection[E episodeKey](names *refNames) bijection[E] {
	return bijection[E]{byEpisode: map[E]int{}, byID: map[int]E{}, names: names}
}

func (m bijection[E]) add(ids iter.Seq[givenID[E]]) error {
	for g := range ids {
		if had, ok := m.byEpisode[g.ep]; ok && had != g.id {
			return fmt.Errorf("episodes[%d].%s[%d]: %s has the episode ids %d and %d", g.i, m.names.member, g.j, g.ep.label(), had, g.id)
		}
		if had, ok := m.byID[g.id]; ok && had != g.ep {
			return fmt.Errorf("episodes[%d].%s[%d]: %s episode id %d names %s and %s", g.i, m.names.member, g.j, m.names.service, g.id, had.label(), g.ep.label())
		}
		m.byEpisode[g.ep], m.byID[g.id] = g.id, g.ep
	}
	return nil
}

// noTMDBTV reports whether r states no TMDB TV landing: tmdb_tv absent or
// empty.
func noTMDBTV(r *Run) bool { return r.TMDBTV == nil || len(*r.TMDBTV) == 0 }
