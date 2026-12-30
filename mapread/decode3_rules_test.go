package mapread

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Runs and table parts of testdata/example-v3.json the cases below
// rewrite.
const (
	ex3Regular1 = `{"kind":"regular","start":1,"end":1,"anidb_episode_ids":[1001],"tvdb":[{"season":1,"episode":1,"episode_ids":[9001]}],"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001]}]}`
	ex3Regular2 = `{"kind":"regular","start":2,"end":2,"anidb_episode_ids":[1002],"tvdb":[{"season":1,"episode":2,"episode_ids":[9002]}],"tvdb_order_only":[{"episode_ids":[9101]}],"tmdb_tv":[{"season":1,"episode":2,"episode_ids":[50002]}]}`
	ex3Run200   = `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1}]}`
	ex3TVDB1    = `"tvdb":[{"season":1,"episode":1,"episode_ids":[9001]}]`
	ex3TMDB1    = `"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001]}]`
	ex3TMDB2    = `"tmdb_tv":[{"season":1,"episode":2,"episode_ids":[50002]}]`
	ex3Only     = `"tvdb_order_only":[{"episode_ids":[9101]}]`
	ex3AfterR3  = `"episode_ids":[50003]}]}`
	ex3Row600   = `{"series":600,"dead":true,"merged_into":500}`
	ex3OffRuns  = `"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":1,"episode":1,"episode_ids":[9001,9002,9003]}]`
	ex3DVDSeas  = `"seasons":[{"season":1,"ids":[7002,7005],"episodes":2},{"season":2,"ids":[7003],"episodes":2}]`
	ex3AltRuns  = `"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9101,9003]}]`
	ex3Regional = `{"type":"regional","id":5,"name":"Regional Order","seasons":[{"season":1,"ids":[7004],"episodes":0}]}`
	ex3AltOrder = `{"season":1,"ids":[7010],"episodes":3}],` + ex3AltRuns
	// ex3AltMore is the alternate order with the own records 9102 to 9105
	// after its three.
	ex3AltMore = `{"season":1,"ids":[7010],"episodes":7}],"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9101,9003,9102,9103,9104,9105]}]`
	// ex3Row450 is a live row of series 450 whose alternate order holds the
	// own record 9301.
	ex3Row450 = `{"series":450,"orders":[{"type":"official","id":1,"name":"Aired Order","seasons":[{"season":1,"ids":[7450],"episodes":1}],"episodes":[{"season":1,"episode":1,"episode_ids":[9300]}]},` +
		`{"type":"alternate","id":4,"name":"Alternate Order","records":"own","seasons":[{"season":1,"ids":[7451],"episodes":1}],"episodes":[{"season":1,"episode":1,"episode_ids":[9301]}]}]}`
	ex3Table500 = `"tvdb":[{"series":500`
)

// ex3TwoObjects is regular 1 and 2 as one run with the order-only objects
// objs; its records are 9001 and 9002 in aired order.
func ex3TwoObjects(objs string) string {
	return `{"kind":"regular","start":1,"end":2,"anidb_episode_ids":[1001,1002],"tvdb":[{"season":1,"episode":1,"episode_ids":[9001,9002]}],"tvdb_order_only":[` + objs +
		`],"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001,50002]}]}`
}

// example3 is testdata/example-v3.json.
func example3(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/example-v3.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// decodeEdit decodes good with each edit's old replaced by its new once,
// in turn; an edit whose old is empty is none.
func decodeEdit(t *testing.T, good string, edits ...[2]string) (*Document, error) {
	t.Helper()
	for _, e := range edits {
		if e[0] == "" {
			continue
		}
		if !strings.Contains(good, e[0]) {
			t.Fatalf("Setup: the example lacks %q", e[0])
		}
		good = strings.Replace(good, e[0], e[1], 1)
	}
	return Decode(strings.NewReader(good), DefaultLimits())
}

// Each edit of the version 3 example breaks one rule of design part 2.5,
// named by its number, and Decode refuses it with the class and the words
// that name the rule. A "precedence" case breaks two rules and pins which
// refusal comes first.
func TestDecodeVersion3Refuses(t *testing.T) {
	good := example3(t)
	table := good[strings.LastIndex(good, `,"tvdb":[`) : len(good)-1]
	official500 := table[strings.Index(table, `{"type":"official"`):strings.Index(table, `,{"type":"dvd"`)]
	dvd500 := table[strings.Index(table, `{"type":"dvd"`):strings.Index(table, `,{"type":"alternate"`)]
	row500 := strings.TrimSuffix(strings.TrimPrefix(table, `,"tvdb":[`), `,`+ex3Row600+`]`)
	tmdb := func(ts string) string { return `"tmdb_tv":[` + ts + `]` }
	only := func(objs string) string { return `"tvdb_order_only":[` + objs + `]` }
	past := func(member string) string {
		return ex3AfterR3 + `,{"kind":"regular","start":4,"end":4,"anidb_episode_ids":[1004],` + member + `}`
	}
	const live600 = `{"series":600,"orders":[{"type":"official","id":1,"name":"Aired Order","seasons":[{"season":1,"ids":[7600],"episodes":2}],"episodes":[{"season":1,"episode":1,"episode_ids":[9600,9001]}]}]}`
	for _, tc := range []struct {
		name, old, new string
		want           error
		says           string
	}{
		{"precedence: version 1, the version before the version 3 members", `"version":3`, `"version":1`, ErrVersion, "document is version 1"},
		{"precedence: version 4, the version before the version 3 members", `"version":3`, `"version":4`, ErrVersion, "document is version 4"},
		{"precedence: version 2 with the version 3 members, a member before a target", `"version":3`, `"version":2`, ErrInvalid, "anime[0]: tmdb_tv_id is a version 3 member, which a version 2 document may not carry"},

		{"1: tmdb_tv_id 0", `"tvdb_id":600,`, `"tvdb_id":600,"tmdb_tv_id":0,`, ErrInvalid, "anime[1]: tmdb_tv_id is 0, below 1"},
		{"1: show 0", ex3TMDB1, tmdb(`{"show":0,"season":1,"episode":1,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[0].show is 0, below 1"},
		{"1: a show the row's own", ex3TMDB1, tmdb(`{"show":800,"season":1,"episode":1,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[0] names show 800, the row's tmdb_tv_id"},
		{"1: no show on a row with no tmdb_tv_id", `"tmdb_tv_id":800,`, ``, ErrInvalid, "tmdb_tv[0] names no show on a row with no tmdb_tv_id"},

		{"2 precedence: a TMDB season below 0, below 0 before no season", ex3TMDB1, tmdb(`{"season":-1,"episode":1,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[0].season is -1, below 0"},
		{"2: a TMDB season above the largest number", ex3TMDB1, tmdb(`{"season":1048577,"episode":1,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[0].season is 1048577, above 1048576"},
		{"2 precedence: TMDB episode 0, below 1 before no episode", ex3TMDB1, tmdb(`{"season":1,"episode":0,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[0].episode is 0, below 1"},
		{"2: a TMDB episode below 1", ex3TMDB1, tmdb(`{"season":1,"episode":-1,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[0].episode is -1, below 1"},
		{"2: a TMDB target with no season", ex3TMDB1, tmdb(`{"episode":1,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[0] needs season, episode and episode_ids"},
		{"2: a TMDB target with no episode", ex3TMDB1, tmdb(`{"season":1,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[0] needs season, episode and episode_ids"},
		{
			"2: a TMDB target ending above the largest number",
			`"last":{"regular":1},"episodes":[` + ex3Run200 + `]`,
			`"last":{"regular":2},"episodes":[{"kind":"regular","start":1,"end":2,"tmdb_tv":[{"show":900,"season":1,"episode":1048576,"episode_ids":[60001,60002]}]}]`,
			ErrInvalid, "tmdb_tv[0] lands episode 2 on target episode 1048577, above 1048576",
		},

		{"3: more TMDB ids than episodes", ex3TMDB1, tmdb(`{"season":1,"episode":1,"episode_ids":[50001,50002]}`), ErrInvalid, "tmdb_tv[0] has 2 TMDB episode ids for 1 episodes"},
		{"3: a TMDB id of 0", ex3TMDB1, tmdb(`{"season":1,"episode":1,"episode_ids":[0]}`), ErrInvalid, "tmdb_tv[0].episode_ids[0] is 0, below 1"},
		{"3 precedence: a TMDB target with no ids, no ids before 0 ids for 1 episode", ex3TMDB1, tmdb(`{"season":1,"episode":1}`), ErrInvalid, "tmdb_tv[0] needs season, episode and episode_ids"},

		{"4: TMDB targets out of order", ex3TMDB1, tmdb(`{"season":1,"episode":1,"episode_ids":[50001]},{"season":0,"episode":5,"episode_ids":[50009]}`), ErrInvalid, "tmdb_tv[1] is not after the target before it"},
		{"4: a repeated TMDB target", ex3TMDB1, tmdb(`{"season":1,"episode":1,"episode_ids":[50001]},{"season":1,"episode":1,"episode_ids":[50001]}`), ErrInvalid, "tmdb_tv[1] is not after the target before it"},
		{"4: a show below the row's after a target on the row's", ex3TMDB1, tmdb(`{"season":1,"episode":1,"episode_ids":[50001]},{"show":799,"season":1,"episode":1,"episode_ids":[60001]}`), ErrInvalid, "tmdb_tv[1] is not after the target before it"},

		{"5: a TMDB episode with two ids", ex3TMDB2, tmdb(`{"season":1,"episode":1,"episode_ids":[50009]}`), ErrInvalid, "episodes[1].tmdb_tv[0]: TMDB TV 800 S1E1 has the episode ids 50001 and 50009"},
		{"5: a TMDB id on two episodes", ex3TMDB2, tmdb(`{"season":1,"episode":2,"episode_ids":[50001]}`), ErrInvalid, "episodes[1].tmdb_tv[0]: TMDB episode id 50001 names TMDB TV 800 S1E1 and TMDB TV 800 S1E2"},

		{"6: two runs that are one", `,` + ex3Only, ``, ErrInvalid, "episodes[1] (regular 2-2): continues regular 1-1, so the two are one run"},

		{"7: tmdb_tv null", `"tmdb_tv":[]`, `"tmdb_tv":null`, ErrInvalid, "episodes[3].tmdb_tv is null"},

		{"8: an unlisted run stating only tmdb_tv []", ex3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[],"tmdb_tv":[]}`, ErrInvalid, "lists no AniDB episode and states no landing"},
		{"8: an unlisted run stating only an order-only record", ex3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[],"tvdb_order_only":[{"series":500,"episode_ids":[9101]}]}`, ErrInvalid, "lists no AniDB episode and states no landing"},

		{"9: a listed run past last stating a TMDB target", ex3AfterR3, past(tmdb(`{"season":1,"episode":4,"episode_ids":[50004]}`)), ErrInvalid, "episodes[3] (regular 4-4): ends past last.regular 3"},
		{"9: a listed run past last stating tmdb_tv []", ex3AfterR3, past(`"tmdb_tv":[]`), ErrInvalid, "episodes[3] (regular 4-4): ends past last.regular 3"},
		{"9: a listed run past last stating an order-only record", ex3AfterR3, past(ex3Only), ErrInvalid, "episodes[3] (regular 4-4): ends past last.regular 3"},

		{"10: a target with ids and no season or episode", ex3TVDB1, `"tvdb":[{"episode_ids":[9001]}]`, ErrInvalid, "tvdb[0] needs season and episode"},
		{"10: a target with ids and no season", ex3TVDB1, `"tvdb":[{"episode":1,"episode_ids":[9001]}]`, ErrInvalid, "tvdb[0] needs season and episode"},
		{"10: a target with no ids, season or episode", ex3TVDB1, `"tvdb":[{"default":true}]`, ErrInvalid, "tvdb[0] needs season and episode"},
		{"10: more records than episodes", ex3TVDB1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[9001,9002]}]`, ErrInvalid, "tvdb[0] has 2 TVDB episode ids for 1 episodes"},
		{"10 precedence: a record id of 0, below 1 before not in the official order", ex3TVDB1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[0]}]`, ErrInvalid, "tvdb[0].episode_ids[0] is 0, below 1"},
		{"10: targets out of aired order", ex3TVDB1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[9001]},{"season":0,"episode":5}]`, ErrInvalid, "tvdb[1] is not after the target before it"},
		{"10: a repeated target with ids", ex3TVDB1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[9001]},{"season":1,"episode":1,"episode_ids":[9001]}]`, ErrInvalid, "tvdb[1] is not after the target before it"},
		{"10: a series below the row's after a target on the row's", ex3TVDB1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[9001]},{"series":499,"season":1,"episode":1}]`, ErrInvalid, "tvdb[1] is not after the target before it"},
		{"10: a target naming the row's own series", ex3TVDB1, `"tvdb":[{"series":500,"season":1,"episode":1,"episode_ids":[9001]}]`, ErrInvalid, "tvdb[0] names series 500, the row's tvdb_id"},
		{
			"10: a target with no ids ending above the largest number",
			`"last":{"regular":1},"episodes":[` + ex3Run200 + `]`,
			`"last":{"regular":2},"episodes":[{"kind":"regular","start":1,"end":2,"tvdb":[{"season":1,"episode":1048576}]}]`,
			ErrInvalid, "tvdb[0] lands episode 2 on target episode 1048577, above 1048576",
		},

		{"11 precedence: no table, a missing member before records on no row", table, ``, ErrNotDocument, "a member of [generated_at sources attribution anime entries tvdb] is missing"},
		{"11: no table on a document with no records", good, good[:strings.Index(good, `"anime":[`)] + `"anime":[],"entries":[]}`, ErrNotDocument, "a member of [generated_at sources attribution anime entries tvdb] is missing"},
		{"11: a null table", table, `,"tvdb":null`, ErrNotDocument, "tvdb is null"},
		{"11: rows out of order", table, `,"tvdb":[` + ex3Row600 + `,` + row500 + `]`, ErrInvalid, "tvdb[1]: series 500 is not after 600"},
		{"11: a repeated row", ex3Row600, ex3Row600 + `,{"series":600,"dead":true}`, ErrInvalid, "tvdb[2]: series 600 is not after 600"},
		{"11: a row nothing names", ex3Row600, ex3Row600 + `,{"series":700,"dead":true}`, ErrInvalid, "tvdb[2]: series 700 is named by no anime row, target or order-only record"},
		{"11: a dead row with orders", ex3Row600, `{"series":600,"dead":true,"orders":[{"type":"regional","id":5,"name":"Regional Order","seasons":[{"season":1,"ids":[7604],"episodes":0}]}]}`, ErrInvalid, "tvdb[1]: a dead row has orders or orders_incomplete"},
		{"11: a dead row with orders_incomplete", ex3Row600, `{"series":600,"dead":true,"orders_incomplete":true}`, ErrInvalid, "a dead row has orders or orders_incomplete"},
		{"11: merged_into the row's own series", ex3Row600, `{"series":600,"dead":true,"merged_into":600}`, ErrInvalid, "merged_into is the row's own series 600"},
		{"11: merged_into 0", ex3Row600, `{"series":600,"dead":true,"merged_into":0}`, ErrInvalid, "tvdb[1]: merged_into is 0, below 1"},
		{"11: a live row with merged_into", `{"series":500,"orders"`, `{"series":500,"merged_into":600,"orders"`, ErrInvalid, "a live row has merged_into"},
		{"11: a live row with no orders", ex3Row600, `{"series":600}`, ErrInvalid, "a live row has no orders"},

		{"12: an order with no type", `"type":"regional","id":5`, `"id":5`, ErrInvalid, "orders[3] needs type and id"},
		{"12: an order with no id", `"type":"dvd","id":2,`, `"type":"dvd",`, ErrInvalid, "orders[1] needs type and id"},
		{"12: no official order", `{"type":"official","id":1,"name":"Aired Order",`, `{"type":"altdvd","id":1,"name":"Aired Order","records":"aired",`, ErrInvalid, "orders[0] is not the official order"},
		{"12: an official order after another", official500 + "," + dvd500, dvd500 + "," + official500, ErrInvalid, "orders[0] is not the official order"},
		{"12: a type twice", `"type":"alternate","id":4`, `"type":"dvd","id":4`, ErrInvalid, "orders[2]: its type appears twice"},
		{"12: a type id twice", `"type":"alternate","id":4`, `"type":"alternate","id":2`, ErrInvalid, "orders[2]: type id 2 appears twice"},
		{"12: type ids out of order", `"type":"regional","id":5`, `"type":"regional","id":3`, ErrInvalid, "orders[3]: type id 3 is not after 4"},
		{"12: the absolute order", `"type":"regional","id":5`, `"type":"absolute","id":5`, ErrInvalid, "is the absolute order, which is never published"},
		{"12: an empty name", `"name":"Regional Order"`, `"name":""`, ErrInvalid, "orders[3].name is empty"},
		{"12: records on the official order", `"name":"Aired Order",`, `"name":"Aired Order","records":"aired",`, ErrInvalid, "the official order has records"},
		{"12 precedence: episodes with no records, before records the ids do not compute", `"records":"mixed",`, ``, ErrInvalid, "orders[2]: has records without episodes, or episodes without records"},
		{"12: records with no episodes", `"name":"Regional Order",`, `"name":"Regional Order","records":"own",`, ErrInvalid, "has records without episodes, or episodes without records"},
		{"12: records the ids do not compute", `"records":"aired"`, `"records":"own"`, ErrInvalid, `records is "own", but its ids are "aired"`},
		{"12 precedence: an unknown records value, before records the ids do not compute", `"records":"aired"`, `"records":"some"`, ErrInvalid, `orders[1].records is not aired, own or mixed`},
		{"12 precedence: an empty orders list, before a live row with none", ex3Row600, `{"series":600,"orders":[]}`, ErrInvalid, "tvdb[1]: orders is empty"},
		{"12: no seasons", `"seasons":[{"season":1,"ids":[7004],"episodes":0}]`, `"seasons":[]`, ErrInvalid, "orders[3].seasons is empty"},
		{"12: an empty run list", `"name":"Regional Order",`, `"name":"Regional Order","episodes":[],`, ErrInvalid, "orders[3].episodes is empty"},
		{"12: an order run with no records", `"episodes":[{"season":0,"episode":1,"episode_ids":[9000]}`, `"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":0,"episode":5,"episode_ids":[]}`, ErrInvalid, "orders[0].episodes[1].episode_ids is empty"},

		{"13: a season count with no season", `{"season":1,"ids":[7004],"episodes":0}`, `{"ids":[7004],"episodes":0}`, ErrInvalid, "orders[3].seasons[0] needs season and episodes"},
		{"13: an order run with no episode", `"episodes":[{"season":0,"episode":1,"episode_ids":[9000]}`, `"episodes":[{"season":0,"episode_ids":[9000]}`, ErrInvalid, "orders[0].episodes[0] needs season, episode and episode_ids"},
		{"13: seasons out of order", ex3DVDSeas, `"seasons":[{"season":2,"ids":[7003],"episodes":2},{"season":1,"ids":[7002,7005],"episodes":2}]`, ErrInvalid, "seasons[1]: season 1 is not after 2"},
		{"13: season ids out of order", `"ids":[7002,7005]`, `"ids":[7005,7002]`, ErrInvalid, "orders[1].seasons[0].ids is not ascending and unique at 1"},
		{"13: a season id twice in the document", `"ids":[7010]`, `"ids":[6999,7001]`, ErrInvalid, "orders[2].seasons[0].ids[1]: season 1's record 7001 is also at tvdb[0].orders[0].seasons[1]"},
		{"13: a count its runs do not place", `{"season":1,"ids":[7002,7005],"episodes":2}`, `{"season":1,"ids":[7002,7005],"episodes":3}`, ErrInvalid, "season 1 counts 3 episodes, its runs place 2"},
		{"13: runs in a season seasons does not list", ex3DVDSeas, `"seasons":[{"season":1,"ids":[7002,7005],"episodes":2}]`, ErrInvalid, "its runs place episodes in season 2, which seasons does not list"},
		{"13: a season with no placements and no ids", `{"season":1,"ids":[7004],"episodes":0}`, `{"season":1,"episodes":0}`, ErrInvalid, "season 1 has no placements and no ids"},
		{"13 precedence: an order run at episode 0, below 1 before no episode", `"episodes":[{"season":0,"episode":1,"episode_ids":[9000]}`, `"episodes":[{"season":0,"episode":0,"episode_ids":[9000]}`, ErrInvalid, "orders[0].episodes[0].episode is 0, below 1"},
		{"13: an order run below episode 1", `"episodes":[{"season":0,"episode":1,"episode_ids":[9000]}`, `"episodes":[{"season":0,"episode":-1,"episode_ids":[9000]}`, ErrInvalid, "orders[0].episodes[0].episode is -1, below 1"},
		{"13: an order run ending above the largest number", `{"season":0,"ids":[7000],"episodes":1},{"season":1,"ids":[7001],"episodes":3}],"episodes":[{"season":0,"episode":1,"episode_ids":[9000]}`, `{"season":0,"ids":[7000],"episodes":2},{"season":1,"ids":[7001],"episodes":3}],"episodes":[{"season":0,"episode":1048576,"episode_ids":[9000,9004]}`, ErrInvalid, "orders[0].episodes[0] ends at episode 1048577, above 1048576"},
		{"13: order runs out of order", ex3OffRuns, `"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9002,9003]},{"season":0,"episode":1,"episode_ids":[9000]}]`, ErrInvalid, "episodes[1] is not after the run before it"},
		{"13: a run written in two", `{"season":1,"episode":1,"episode_ids":[9001,9002,9003]}`, `{"season":1,"episode":1,"episode_ids":[9001]},{"season":1,"episode":2,"episode_ids":[9002,9003]}`, ErrInvalid, "episodes[2] continues the run before it, so the two are one run"},
		{"13: a slot of several records inside a run", ex3AltRuns, `"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9101]},{"season":1,"episode":2,"episode_ids":[9003]}]`, ErrInvalid, "episodes[0] covers S1E2, which holds several records, so each is its own run"},
		{"13: a placement twice", `{"season":2,"episode":1,"episode_ids":[9003,9000]}`, `{"season":2,"episode":1,"episode_ids":[9003]},{"season":2,"episode":1,"episode_ids":[9003]}`, ErrInvalid, "episodes[2] is not after the run before it"},

		{"14: a record twice in the official order", `{"season":1,"ids":[7001],"episodes":3}],"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":1,"episode":1,"episode_ids":[9001,9002,9003]}`, `{"season":1,"ids":[7001],"episodes":4}],"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":1,"episode":1,"episode_ids":[9001,9002,9003,9001]}`, ErrInvalid, "orders[0]: episodes[1]: record 9001 sits twice in the official order"},
		{"14: a record in two rows", ex3Row600, live600, ErrInvalid, "tvdb[1]: orders[0].episodes[0].episode_ids[1]: record 9001 is also in series 500"},

		{"17: a share of another word", ex3TVDB1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[9001],"share":"half"}]`, ErrInvalid, "episodes[0].tvdb[0].share is not part or repeat"},
		{"17: an empty share", ex3TVDB1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[9001],"share":""}]`, ErrInvalid, "episodes[0].tvdb[0].share is not part or repeat"},
		{"17: a share of a TMDB TV episode of another word", ex3TMDB1, `"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001],"share":"whole"}]`, ErrInvalid, "episodes[0].tmdb_tv[0].share is not part or repeat"},
		{"17: a share of a movie of another word", ex3TMDB1, `"tmdb_movies":[30],"tmdb_movies_share":"whole"`, ErrInvalid, "episodes[0].tmdb_movies_share is not part or repeat"},
		{"17: a share of a movie and no movie", ex3TMDB1, `"tmdb_movies_share":"part"`, ErrInvalid, "episodes[0] has tmdb_movies_share and no tmdb_movies"},
		{"15: a record not in the official order", ex3TVDB1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[9101]}]`, ErrInvalid, "episodes[0].tvdb[0]: record 9101 is not in series 500's official order"},
		{"15: a record at another slot than the target's", ex3TVDB1, `"tvdb":[{"season":1,"episode":2,"episode_ids":[9001]}]`, ErrInvalid, "episodes[0].tvdb[0]: record 9001 is at the official slot S1E1, not S1E2"},
		{"15: a record in another season than the target's", ex3TVDB1, `"tvdb":[{"season":2,"episode":1,"episode_ids":[9001]}]`, ErrInvalid, "episodes[0].tvdb[0]: record 9001 is at the official slot S1E1, not S2E1"},
		{"15: records on a dead row", ex3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1,"episode_ids":[9001]}]}`, ErrInvalid, "anime[1]: episodes[0].tvdb[0]: names its records on series 600, which has no live row in tvdb"},
		{"15: records on a series with no row", ex3TVDB1, `"tvdb":[{"series":499,"season":1,"episode":1,"episode_ids":[9001]}]`, ErrInvalid, "names its records on series 499, which has no live row in tvdb"},
		{
			"15: a record sharing its official slot",
			`{"season":1,"ids":[7001],"episodes":3}],` + ex3OffRuns,
			`{"season":1,"ids":[7001],"episodes":4}],"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":1,"episode":1,"episode_ids":[9001]},{"season":1,"episode":1,"episode_ids":[9201]},{"season":1,"episode":2,"episode_ids":[9002,9003]}]`,
			ErrInvalid, "record 9001 shares its official slot S1E1 with another record",
		},
		{
			"15: the second record not at the slot after the first",
			ex3Regular1 + "," + ex3Regular2 + `,{"kind":"regular","start":3,"end":3,"anidb_episode_ids":[1003],"tvdb":[{"season":1,"episode":3,"episode_ids":[9003]}]`,
			`{"kind":"regular","start":1,"end":2,"anidb_episode_ids":[1001,1002],"tvdb":[{"season":1,"episode":1,"episode_ids":[9001,9003]}],"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001,50002]}]},` +
				`{"kind":"regular","start":3,"end":3,"anidb_episode_ids":[1003],"tvdb":[]`,
			ErrInvalid, "record 9003 is at the official slot S1E3, not S1E2",
		},

		{"16: an order-only record in the official order", ex3Only, only(`{"episode_ids":[9001]}`), ErrInvalid, "tvdb_order_only[0]: record 9001 is not only in a non-official order of series 500"},
		{"16: an order-only record in no order", ex3Only, only(`{"episode_ids":[9999]}`), ErrInvalid, "tvdb_order_only[0]: record 9999 is not only in a non-official order of series 500"},
		{"16: an order-only record on a dead row", ex3Only, only(`{"series":600,"episode_ids":[9101]}`), ErrInvalid, "tvdb_order_only[0] names series 600, which has no live row in tvdb"},
		{"16 precedence: two objects with one first id, a repeat before the order", ex3Only, only(`{"episode_ids":[9101]},{"episode_ids":[9101]}`), ErrInvalid, "tvdb_order_only[1] names record 9101 for episode 2, as tvdb_order_only[0] does"},
		{"16: an object naming the row's own series", ex3Only, only(`{"series":500,"episode_ids":[9101]}`), ErrInvalid, "tvdb_order_only[0] names series 500, the row's tvdb_id"},
		{"16: more order-only records than episodes", ex3Only, only(`{"episode_ids":[9101,9101]}`), ErrInvalid, "tvdb_order_only[0] has 2 TVDB records for 1 episodes"},
		{"16 precedence: an object with no records, no ids before 0 records for 1 episode", ex3Only, only(`{}`), ErrInvalid, "tvdb_order_only[0] needs episode_ids"},
		{"16: an empty order-only list", ex3TVDB1, ex3TVDB1 + `,"tvdb_order_only":[]`, ErrInvalid, "episodes[0].tvdb_order_only is empty, which is written absent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := decodeEdit(t, good, [2]string{tc.old, tc.new})
			if !errors.Is(err, tc.want) || doc != nil || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("Decode = %v, %v; want %v saying %q", doc, err, tc.want, tc.says)
			}
		})
	}
}

// Each edit of the version 3 example, on an example that also holds what
// the edit needs (the alternate order's own records 9102 to 9105, series
// 450's row, or an anime row with no tvdb_id), breaks one rule of design
// part 2.5.
func TestDecodeVersion3RefusesOnMoreRecords(t *testing.T) {
	good := example3(t)
	more, row450 := [2]string{ex3AltOrder, ex3AltMore}, [2]string{ex3Table500, `"tvdb":[` + ex3Row450 + `,{"series":500`}
	noTVDB := [2]string{`{"anidb_id":200,`, `{"anidb_id":150,"type":"OVA"},{"anidb_id":200,`}
	const twoRuns = ex3Regular1 + "," + ex3Regular2
	for _, tc := range []struct {
		table          [2]string
		name, old, new string
		says           string
	}{
		{noTVDB, "11: a row with no series", ex3Table500, `"tvdb":[{"dead":true,"merged_into":500},{"series":500`, "tvdb[0]: series is missing"},
		{
			more, "16: two order-only objects naming one record for a later episode", twoRuns,
			ex3TwoObjects(`{"episode_ids":[9101,9103]},{"episode_ids":[9102,9103]}`),
			"episodes[0].tvdb_order_only[1] names record 9103 for episode 2, as tvdb_order_only[0] does",
		},
		{
			more, "16: a third order-only object naming the first one's record", twoRuns,
			ex3TwoObjects(`{"episode_ids":[9101,9103]},{"episode_ids":[9102,9101]},{"episode_ids":[9103,9103]}`),
			"episodes[0].tvdb_order_only[2] names record 9103 for episode 2, as tvdb_order_only[0] does",
		},
		{
			more, "16: a third order-only object naming the second one's record", twoRuns,
			ex3TwoObjects(`{"episode_ids":[9101,9103]},{"episode_ids":[9102,9104]},{"episode_ids":[9105,9104]}`),
			"episodes[0].tvdb_order_only[2] names record 9104 for episode 2, as tvdb_order_only[1] does",
		},
		{
			row450, "16: a series below the row's after an object on the row's", ex3Only,
			`"tvdb_order_only":[{"episode_ids":[9101]},{"series":450,"episode_ids":[9301]}]`,
			"tvdb_order_only[1] is not after the object before it",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := decodeEdit(t, good, tc.table, [2]string{tc.old, tc.new})
			if !errors.Is(err, ErrInvalid) || doc != nil || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("Decode = %v, %v; want %v saying %q", doc, err, ErrInvalid, tc.says)
			}
		})
	}
}

// Each edit of the version 3 example is valid, and the lookups read it.
func TestDecodeVersion3Accepts(t *testing.T) {
	good := example3(t)
	regular := func(n, id int) Landing { return landing(100, Regular, n, id, false) }
	for _, tc := range []struct {
		check          func(*testing.T, *Index)
		name, old, new string
		also           [2]string
	}{
		{
			name: "a table row only an order-only object names, its series below the row's",
			old:  ex3Table500, new: `"tvdb":[` + ex3Row450 + `,{"series":500`,
			also: [2]string{ex3Only, `"tvdb_order_only":[{"series":450,"episode_ids":[9301]},{"episode_ids":[9101]}]`},
			check: func(t *testing.T, x *Index) {
				if _, ok := x.Orders(450); !ok {
					t.Error("Orders(450) = false, want its row")
				}
				if got, want := x.OrderOnly(Ref{AniDB: 100, Kind: Regular, Number: 2}), []TVDBRecord{{450, 9301}, {500, 9101}}; !reflect.DeepEqual(got, want) {
					t.Errorf("OrderOnly(regular 2) = %+v, want %+v", got, want)
				}
				if got, want := x.AtTVDBEpisodeID(9301), []Landing{{AniDBEpisode: anidbEpisode(100, Regular, 2, 1002), OrderOnly: true}}; !reflect.DeepEqual(got, want) {
					t.Errorf("AtTVDBEpisodeID(9301) = %+v, want %+v", got, want)
				}
			},
		},
		{
			name: "two order-only objects sharing a record at different episodes",
			old:  ex3Regular1 + "," + ex3Regular2, new: ex3TwoObjects(`{"episode_ids":[9101,9102]},{"episode_ids":[9102,9103]}`),
			also: [2]string{ex3AltOrder, ex3AltMore},
			check: func(t *testing.T, x *Index) {
				oo := func(n, id int) Landing {
					return Landing{AniDBEpisode: anidbEpisode(100, Regular, n, id), OrderOnly: true}
				}
				if got, want := x.AtTVDBEpisodeID(9102), []Landing{oo(1, 1001), oo(2, 1002)}; !reflect.DeepEqual(got, want) {
					t.Errorf("AtTVDBEpisodeID(9102) = %+v, want %+v", got, want)
				}
				if got, want := x.AtOrderSlot("alternate", TVDBEpisode{500, 1, 4}), []OrderLanding{{oo(1, 1001), 9102}, {oo(2, 1002), 9102}}; !reflect.DeepEqual(got, want) {
					t.Errorf("AtOrderSlot(alternate S1E4) = %+v, want %+v", got, want)
				}
				for n, want := range map[int][]TVDBRecord{1: {{500, 9101}, {500, 9102}}, 2: {{500, 9102}, {500, 9103}}} {
					if got := x.OrderOnly(Ref{AniDB: 100, Kind: Regular, Number: n}); !reflect.DeepEqual(got, want) {
						t.Errorf("OrderOnly(regular %d) = %+v, want %+v", n, got, want)
					}
				}
			},
		},
		{
			name: "two order-only objects whose records reverse at a later episode",
			old:  ex3Regular1 + "," + ex3Regular2, new: ex3TwoObjects(`{"episode_ids":[9101,9103]},{"episode_ids":[9102,9101]}`),
			also: [2]string{ex3AltOrder, ex3AltMore},
			check: func(t *testing.T, x *Index) {
				for n, want := range map[int][]TVDBRecord{1: {{500, 9101}, {500, 9102}}, 2: {{500, 9101}, {500, 9103}}} {
					if got := x.OrderOnly(Ref{AniDB: 100, Kind: Regular, Number: n}); !reflect.DeepEqual(got, want) {
						t.Errorf("OrderOnly(regular %d) = %+v, want %+v", n, got, want)
					}
				}
				oo := func(n, id int) Landing {
					return Landing{AniDBEpisode: anidbEpisode(100, Regular, n, id), OrderOnly: true}
				}
				if got, want := x.AtTVDBEpisodeID(9101), []Landing{oo(1, 1001), oo(2, 1002)}; !reflect.DeepEqual(got, want) {
					t.Errorf("AtTVDBEpisodeID(9101) = %+v, want %+v", got, want)
				}
			},
		},
		{
			name: "a run stating tmdb_tv [] on a row with no tmdb_tv_id",
			old:  ex3Run200, new: `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1}],"tmdb_tv":[]}`,
			check: func(t *testing.T, x *Index) {
				ep, _ := x.Episode(Ref{AniDB: 200, Kind: Regular, Number: 1})
				if ep.TMDBTV == nil || ep.TMDBTV.State != Nowhere || ep.TMDBTV.Placements != nil {
					t.Errorf("Episode(AniDB 200 regular 1).TMDBTV = %+v, want Nowhere", ep.TMDBTV)
				}
			},
		},
		{
			name: "a target on a series below the row's, before one on the row's",
			old:  ex3TVDB1, new: `"tvdb":[{"series":499,"season":1,"episode":1},{"season":1,"episode":1,"episode_ids":[9001]}]`,
			check: func(t *testing.T, x *Index) {
				if got := x.AtTVDB(TVDBEpisode{499, 1, 1}); !reflect.DeepEqual(got, []Landing{regular(1, 1001)}) {
					t.Errorf("AtTVDB(499 S1E1) = %+v", got)
				}
			},
		},
		{
			name: "a TMDB target on a show below the row's, before one on the row's",
			old:  ex3TMDB1, new: `"tmdb_tv":[{"show":799,"season":1,"episode":1,"episode_ids":[60001]},{"season":1,"episode":1,"episode_ids":[50001]}]`,
			check: func(t *testing.T, x *Index) {
				if got := x.AtTMDBTVEpisodeID(60001); !reflect.DeepEqual(got, []Landing{regular(1, 1001)}) {
					t.Errorf("AtTMDBTVEpisodeID(60001) = %+v", got)
				}
			},
		},
		{
			name: "two AniDB episodes on one TMDB episode",
			old:  ex3TMDB2, new: ex3TMDB1,
			check: func(t *testing.T, x *Index) {
				if got := x.AtTMDBTVEpisodeID(50001); !reflect.DeepEqual(got, []Landing{regular(1, 1001), regular(2, 1002)}) {
					t.Errorf("AtTMDBTVEpisodeID(50001) = %+v", got)
				}
			},
		},
		{
			name: "an unlisted run landing only on TMDB TV",
			old:  ex3Run200, new: `{"kind":"regular","start":1,"end":1,"tvdb":[],"tmdb_tv":[{"show":900,"season":1,"episode":1,"episode_ids":[60001]}]}`,
			check: func(t *testing.T, x *Index) {
				ep, _ := x.Episode(Ref{AniDB: 200, Kind: Regular, Number: 1})
				want := &TMDBStatement{Placements: []TMDBPlacement{{TMDBEpisode: TMDBEpisode{900, 1, 1}, ID: 60001}}, State: Lands}
				if !reflect.DeepEqual(ep.TMDBTV, want) || ep.TVDB.State != Nowhere {
					t.Errorf("Episode(AniDB 200 regular 1) = TMDB TV %+v, TVDB %+v", ep.TMDBTV, ep.TVDB)
				}
			},
		},
		{
			name: "a listed run past last stating nothing",
			old:  ex3AfterR3, new: ex3AfterR3 + `,{"kind":"regular","start":4,"end":4,"anidb_episode_ids":[1004]}`,
			check: func(t *testing.T, x *Index) {
				if ep, _ := x.Episode(Ref{AniDB: 100, Kind: Regular, Number: 4}); ep.TMDBTV == nil || ep.TMDBTV.State != Unstated {
					t.Errorf("Episode(regular 4).TMDBTV = %+v, want Unstated", ep.TMDBTV)
				}
			},
		},
		{
			name: "a target with no ids on an aired slot several records share",
			old:  `{"season":1,"ids":[7001],"episodes":3}],` + ex3OffRuns,
			new: `{"season":1,"ids":[7001],"episodes":4}],"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":1,"episode":1,"episode_ids":[9001]},` +
				`{"season":1,"episode":1,"episode_ids":[9201]},{"season":1,"episode":2,"episode_ids":[9002,9003]}]`,
			also: [2]string{ex3TVDB1, `"tvdb":[{"season":1,"episode":1}]`},
			check: func(t *testing.T, x *Index) {
				for _, id := range []int{9001, 9201} {
					if got := x.AtTVDBEpisodeID(id); got != nil {
						t.Errorf("AtTVDBEpisodeID(%d) = %+v, want nil: the slot is ambiguous", id, got)
					}
				}
				if got := x.AtOrderSlot(Official, TVDBEpisode{500, 1, 1}); got != nil {
					t.Errorf("AtOrderSlot(official S1E1) = %+v, want nil", got)
				}
				if got := x.AtTVDB(TVDBEpisode{500, 1, 1}); !reflect.DeepEqual(got, []Landing{regular(1, 1001)}) {
					t.Errorf("AtTVDB(500 S1E1) = %+v", got)
				}
			},
		},
		{
			name: "a target with no ids on a slot of one record",
			old:  `"tvdb":[{"season":1,"episode":3,"episode_ids":[9003]}]`, new: `"tvdb":[{"season":1,"episode":3}]`,
			check: func(t *testing.T, x *Index) {
				if got := x.AtTVDBEpisodeID(9003); got != nil {
					t.Errorf("AtTVDBEpisodeID(9003) = %+v, want nil: no target holds the record", got)
				}
				if got := x.AtTVDB(TVDBEpisode{500, 1, 3}); !reflect.DeepEqual(got, []Landing{regular(3, 1003)}) {
					t.Errorf("AtTVDB(500 S1E3) = %+v", got)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := decodeEdit(t, good, tc.also, [2]string{tc.old, tc.new})
			if err != nil {
				t.Fatalf("Decode = %v", err)
			}
			tc.check(t, NewIndex(doc))
		})
	}
}

// A version 3 document with no TVDB record states its table as [], and
// Encode writes it back.
func TestDecodeVersion3EmptyTable(t *testing.T) {
	good := example3(t)
	body := good[:strings.Index(good, `"anime":[`)] + `"anime":[],"entries":[],"tvdb":[]}`
	doc, err := Decode(strings.NewReader(body), DefaultLimits())
	if err != nil || doc.TVDB == nil || len(doc.TVDB) != 0 {
		t.Fatalf("Decode = %+v, %v; want a version 3 document with the table []", doc, err)
	}
	if got, err := Encode(doc); err != nil || !bytes.Equal(got, []byte(body)) {
		t.Errorf("Encode = %s, %v; want %s", got, err, body)
	}
}

// A target with ids that names its series and rests on a default keeps both
// through Decode and Encode.
func TestEncodeVersion3TargetMembers(t *testing.T) {
	good := example3(t)
	const row450 = `{"series":450,"orders":[{"type":"official","id":1,"name":"Aired Order","seasons":[{"season":1,"ids":[7450],"episodes":1}],"episodes":[{"season":1,"episode":1,"episode_ids":[9300]}]}]}`
	body := good
	for _, e := range [][2]string{
		{ex3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"series":450,"season":1,"episode":1,"episode_ids":[9300],"default":true}]}`},
		{`"tvdb":[{"series":500`, `"tvdb":[` + row450 + `,{"series":500`},
	} {
		if strings.Count(body, e[0]) != 1 {
			t.Fatalf("Setup: the example holds %q other than once", e[0])
		}
		body = strings.Replace(body, e[0], e[1], 1)
	}
	doc, err := Decode(strings.NewReader(body), DefaultLimits())
	if err != nil {
		t.Fatalf("Decode = %v", err)
	}
	want := Target{Series: 450, Season: 1, Episode: 1, EpisodeIDs: []int{9300}, Default: true}
	if got := (*doc.Anime[1].Episodes[0].TVDB)[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("anime[1].episodes[0].tvdb[0] = %+v, want %+v", got, want)
	}
	if got, err := Encode(doc); err != nil || !bytes.Equal(got, []byte(body)) {
		t.Errorf("Encode = %s, %v; want %s", got, err, body)
	}
}
