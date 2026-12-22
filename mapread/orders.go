package mapread

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// seriesOrders reads one row of a version 3 document's TVDB table and
// holds it to the rules one row can check alone.
func (w *walker) seriesOrders(s *SeriesOrders) error {
	_, err := w.object("tvdb row", func(key string) (bool, error) {
		switch key {
		case keySeries:
			return true, w.integer(key, &s.Series, 1)
		case "dead":
			return true, w.isTrue(key, &s.Dead)
		case "merged_into":
			return true, w.integer(key, &s.MergedInto, 1)
		case "orders_incomplete":
			return true, w.isTrue(key, &s.OrdersIncomplete)
		case "orders":
			return true, w.orders(&s.Orders)
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	return checkSeriesRow(s)
}

func (w *walker) orders(dst *[]Order) error {
	n, err := w.array("orders", func(i int) error {
		at := fmt.Sprintf("orders[%d]", i)
		var o Order
		if err := w.order(at, &o); err != nil {
			return err
		}
		*dst = append(*dst, o)
		return nil
	})
	if err == nil && n == 0 {
		err = errors.New("orders is empty")
	}
	return err
}

func (w *walker) order(at string, o *Order) error {
	o.ID = -1
	_, err := w.object(at, func(key string) (bool, error) {
		switch key {
		case keyType:
			return true, w.nonEmpty(at+".type", &o.Type)
		case "id":
			return true, w.integer(at+".id", &o.ID, 1)
		case "name":
			return true, w.nonEmpty(at+".name", &o.Name)
		case "alternate_name":
			return true, w.nonEmpty(at+".alternate_name", &o.AlternateName)
		case "records":
			return true, w.records(at+".records", &o.Records)
		case "seasons":
			return true, w.seasonCounts(at+".seasons", &o.Seasons)
		case keyEpisodes:
			return true, w.orderRuns(at+".episodes", &o.Episodes)
		}
		return false, nil
	})
	switch {
	case err != nil:
		return err
	case o.Type == "" || o.ID < 0:
		return fmt.Errorf("%s needs type and id", at)
	case o.Type == Absolute:
		return fmt.Errorf("%s is the absolute order, which is never published", at)
	}
	return nil
}

// nonEmpty reads a string member that, when present, is not empty.
func (w *walker) nonEmpty(what string, dst *string) error {
	if err := w.str(what, dst); err != nil {
		return err
	}
	if *dst == "" {
		return fmt.Errorf("%s is empty", what)
	}
	return nil
}

func (w *walker) records(what string, dst *string) error {
	if err := w.str(what, dst); err != nil {
		return err
	}
	switch *dst {
	case RecordsAired, RecordsOwn, RecordsMixed:
		return nil
	}
	return fmt.Errorf("%s %.32q is not aired, own or mixed", what, *dst)
}

func (w *walker) seasonCounts(what string, dst *[]SeasonCount) error {
	n, err := w.array(what, func(i int) error {
		at := fmt.Sprintf("%s[%d]", what, i)
		c := SeasonCount{Season: -1, Episodes: -1}
		_, err := w.object(at, func(key string) (bool, error) {
			switch key {
			case keySeason:
				return true, w.number(at+".season", &c.Season, 0)
			case "ids":
				return true, w.ascendingInts(at+".ids", &c.IDs)
			case keyEpisodes:
				return true, w.number(at+".episodes", &c.Episodes, 0)
			}
			return false, nil
		})
		switch {
		case err != nil:
			return err
		case c.Season < 0 || c.Episodes < 0:
			return fmt.Errorf("%s needs season and episodes", at)
		}
		*dst = append(*dst, c)
		return nil
	})
	if err == nil && n == 0 {
		err = fmt.Errorf("%s is empty", what)
	}
	return err
}

func (w *walker) orderRuns(what string, dst *[]OrderRun) error {
	n, err := w.array(what, func(i int) error {
		at := fmt.Sprintf("%s[%d]", what, i)
		r := OrderRun{Season: -1}
		_, err := w.object(at, func(key string) (bool, error) {
			switch key {
			case keySeason:
				return true, w.number(at+".season", &r.Season, 0)
			case keyEpisode:
				return true, w.number(at+".episode", &r.Episode, 1)
			case keyEpisodeIDs:
				return true, w.episodeIDs(at+".episode_ids", &r.EpisodeIDs)
			}
			return false, nil
		})
		switch {
		case err != nil:
			return err
		case r.Season < 0 || r.Episode == 0 || r.EpisodeIDs == nil:
			return fmt.Errorf("%s needs season, episode and episode_ids", at)
		case len(r.EpisodeIDs) == 0:
			return fmt.Errorf("%s.episode_ids is empty", at)
		case r.Episode+len(r.EpisodeIDs)-1 > maxNumber:
			return fmt.Errorf("%s ends at episode %d, above %d", at, r.Episode+len(r.EpisodeIDs)-1, maxNumber)
		}
		*dst = append(*dst, r)
		return nil
	})
	if err == nil && n == 0 {
		err = fmt.Errorf("%s is empty", what)
	}
	return err
}

// checkSeriesRow holds a table row to the rules it can check alone: its
// form, live or dead; its orders, official first, then ascending by type
// id, each type once; Records against its own ids; and each order's
// seasons and runs.
func checkSeriesRow(s *SeriesOrders) error {
	if err := checkRowForm(s); err != nil || s.Dead {
		return err
	}
	if s.Orders[0].Type != Official {
		return fmt.Errorf("orders[0] is %.32q, not the official order", s.Orders[0].Type)
	}
	aired, err := airedIDs(&s.Orders[0])
	if err != nil {
		return fmt.Errorf("orders[0]: %w", err)
	}
	types, ids := map[string]bool{}, map[int]bool{}
	for i := range s.Orders {
		o := &s.Orders[i]
		switch {
		case types[o.Type]:
			return fmt.Errorf("orders[%d]: type %.32q appears twice", i, o.Type)
		case ids[o.ID]:
			return fmt.Errorf("orders[%d]: type id %d appears twice", i, o.ID)
		case i > 1 && o.ID < s.Orders[i-1].ID:
			return fmt.Errorf("orders[%d]: type id %d is not after %d", i, o.ID, s.Orders[i-1].ID)
		}
		types[o.Type], ids[o.ID] = true, true
		if err := checkOrder(o, aired); err != nil {
			return fmt.Errorf("orders[%d] (%.32q): %w", i, o.Type, err)
		}
	}
	return nil
}

// checkRowForm holds a row to one of its two forms: live (orders, no
// dead, no merged_into) or dead (dead, no orders, no orders_incomplete,
// and a merged_into, when present, other than its own series).
func checkRowForm(s *SeriesOrders) error {
	switch {
	case s.Series == 0:
		return errors.New("series is missing")
	case s.Dead && (s.Orders != nil || s.OrdersIncomplete):
		return errors.New("a dead row has orders or orders_incomplete")
	case s.Dead && s.MergedInto == s.Series:
		return fmt.Errorf("merged_into is the row's own series %d", s.Series)
	case !s.Dead && s.MergedInto > 0:
		return errors.New("a live row has merged_into")
	case !s.Dead && s.Orders == nil:
		return errors.New("a live row has no orders")
	}
	return nil
}

// airedIDs is the set of records the official order places, each once.
func airedIDs(o *Order) (map[int]bool, error) {
	ids := map[int]bool{}
	for j, r := range o.Episodes {
		for _, id := range r.EpisodeIDs {
			if ids[id] {
				return nil, fmt.Errorf("episodes[%d]: record %d sits twice in the official order", j, id)
			}
			ids[id] = true
		}
	}
	return ids, nil
}

// checkOrder holds one order to Records, its seasons and its runs.
func checkOrder(o *Order, aired map[int]bool) error {
	if err := checkRecords(o, aired); err != nil {
		return err
	}
	if err := checkSeasons(o); err != nil {
		return err
	}
	return checkOrderRuns(o.Episodes)
}

// checkRecords holds Records to what the order's ids compute: none on the
// official order, and on any other exactly when it has runs.
func checkRecords(o *Order, aired map[int]bool) error {
	switch {
	case o.Type == Official && o.Records != "":
		return errors.New("the official order has records")
	case o.Type == Official:
		return nil
	case (o.Records != "") != (o.Episodes != nil):
		return errors.New("has records without episodes, or episodes without records")
	case o.Episodes == nil:
		return nil
	}
	in, out := false, false
	for _, r := range o.Episodes {
		for _, id := range r.EpisodeIDs {
			in, out = in || aired[id], out || !aired[id]
		}
	}
	want := RecordsMixed
	switch {
	case !out:
		want = RecordsAired
	case !in:
		want = RecordsOwn
	}
	if o.Records != want {
		return fmt.Errorf("records is %q, but its ids are %q", o.Records, want)
	}
	return nil
}

// checkSeasons holds the seasons ascending, each count to the placements
// the order's runs make in that season, every placed season listed, and a
// season with no placements to its season records.
func checkSeasons(o *Order) error {
	placed := map[int]int{}
	for _, r := range o.Episodes {
		placed[r.Season] += len(r.EpisodeIDs)
	}
	for i, c := range o.Seasons {
		switch {
		case i > 0 && c.Season <= o.Seasons[i-1].Season:
			return fmt.Errorf("seasons[%d]: season %d is not after %d", i, c.Season, o.Seasons[i-1].Season)
		case c.Episodes != placed[c.Season]:
			return fmt.Errorf("seasons[%d]: season %d counts %d episodes, its runs place %d", i, c.Season, c.Episodes, placed[c.Season])
		case c.Episodes == 0 && c.IDs == nil:
			return fmt.Errorf("seasons[%d]: season %d has no placements and no ids", i, c.Season)
		}
		delete(placed, c.Season)
	}
	if len(placed) > 0 {
		return fmt.Errorf("its runs place episodes in season %d, which seasons does not list", slices.Min(slices.Collect(maps.Keys(placed))))
	}
	return nil
}

// orderSlot is one slot of an order.
type orderSlot struct{ season, episode int }

// checkOrderRuns holds an order's runs canonical: sorted by season,
// episode and first id; a slot holding several records written as one run
// per record; every other run maximal.
func checkOrderRuns(runs []OrderRun) error {
	held := heldSlots{}
	for _, r := range runs {
		for i := range r.EpisodeIDs {
			held[orderSlot{r.Season, r.Episode + i}]++
		}
	}
	for j := range runs {
		var prev *OrderRun
		if j > 0 {
			prev = &runs[j-1]
		}
		if err := runs[j].follows(prev, held); err != nil {
			return fmt.Errorf("episodes[%d] %w", j, err)
		}
	}
	return nil
}

// heldSlots is how many records an order places at each slot.
type heldSlots map[orderSlot]int

// shared reports whether r's episode i is on a slot holding several
// records.
func (h heldSlots) shared(r *OrderRun, i int) bool { return h[orderSlot{r.Season, r.Episode + i}] > 1 }

// follows holds run r, after prev or first when prev is nil, to the
// canonical form under held h: a run of several records covers no slot
// that holds several, and r sorts after prev and does not continue it.
func (r *OrderRun) follows(prev *OrderRun, h heldSlots) error {
	if len(r.EpisodeIDs) > 1 {
		for i := range r.EpisodeIDs {
			if h.shared(r, i) {
				return fmt.Errorf("covers S%dE%d, which holds several records, so each is its own run", r.Season, r.Episode+i)
			}
		}
	}
	switch {
	case prev == nil:
		return nil
	case cmp.Or(cmp.Compare(prev.Season, r.Season), cmp.Compare(prev.Episode, r.Episode), cmp.Compare(prev.EpisodeIDs[0], r.EpisodeIDs[0])) >= 0:
		return errors.New("is not after the run before it")
	case prev.Season == r.Season && prev.Episode+len(prev.EpisodeIDs) == r.Episode && !h.shared(prev, len(prev.EpisodeIDs)-1) && !h.shared(r, 0):
		return errors.New("continues the run before it, so the two are one run")
	}
	return nil
}
