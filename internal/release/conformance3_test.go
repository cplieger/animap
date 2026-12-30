package release

import (
	"regexp"
	"slices"
)

var version3 = format{
	page: "schema-3.md", schema: "animap.schema-3.json", intro: "- The JSON Schema cannot state these rules of version 3, ",
	goldens: []string{"../../mapread/testdata/example-v3.json"}, rules: version3Rules, refusals: slices.Concat(version3Rules, schemaRules),
}

// Parts of the version 3 golden the rules below edit.
const (
	v3TV1      = `"tvdb":[{"season":1,"episode":1,"episode_ids":[9001]}]`
	v3TMDB1    = `"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001]}]`
	v3TMDB2    = `"tmdb_tv":[{"season":1,"episode":2,"episode_ids":[50002]}]`
	v3Run4     = `{"kind":"regular","start":4,"end":4,"anidb_episode_ids":[1004]`
	v3Special1 = `{"kind":"special","start":1,"end":1,"anidb_episode_ids":[1011],`
	v3Only     = `"tvdb_order_only":[{"episode_ids":[9101]}]`
	v3Run200   = `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1}]}`
	v3Row600   = `{"series":600,"dead":true,"merged_into":500}`
	v3Seasons  = `"seasons":[{"season":1,"ids":[7002,7005],"episodes":2},{"season":2,"ids":[7003],"episodes":2}]`
	v3Runs     = `"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":1,"episode":1,"episode_ids":[9001,9002,9003]}]`
	v3AltRuns  = `"seasons":[{"season":1,"ids":[7010],"episodes":3}],"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9101,9003]}]`
	v3Series7  = `{"series":700,"orders":[{"type":"official","id":1,"seasons":[{"season":1,"ids":[7700],"episodes":1}],"episodes":[{"season":1,"episode":1,"episode_ids":[9700]}]}]}`
)

var version3Rules = []schemaRule{
	{
		name:     "`tvdb` last of the top-level members, after `entries`",
		refused:  regexp.MustCompile(`(entries|tvdb) is out of order`),
		accepted: [][2]string{{`],"tvdb":[{"series":500,`, `],"future":1,"tvdb":[{"series":500,`}},
		broken:   [][2]string{{`"entries":[`, `"tvdb":[],"entries":[`}},
	},
	{
		name:     "a run of regular episodes past `last` with none of `tvdb`, `tvdb_order_only`, `tmdb_tv` and `tmdb_movies`",
		refused:  regexp.MustCompile(`ends past last\.`),
		accepted: [][2]string{{v3Special1, v3Run4 + `},` + v3Special1}},
		broken: [][2]string{
			{v3Special1, v3Run4 + `,"tvdb":[]},` + v3Special1},
			{v3Special1, v3Run4 + `,` + v3Only + `},` + v3Special1},
			{v3Special1, v3Run4 + `,"tmdb_tv":[]},` + v3Special1},
			{v3Special1, v3Run4 + `,"tmdb_movies":[30]},` + v3Special1},
		},
	},
	{
		name:    "every run maximal, where two runs are one only if their TMDB targets also keep show, season and `share` and move on by one episode, their order-only objects keep the series, and their other marks are equal",
		refused: regexp.MustCompile(`so the two are one run`),
		accepted: [][2]string{
			{v3Only + `,` + v3TMDB2, `"tmdb_tv":[{"season":1,"episode":2,"episode_ids":[50002],"share":"repeat"}]`},
			{v3Only + `,` + v3TMDB2, `"tmdb_tv":[{"season":2,"episode":2,"episode_ids":[50002]}]`},
		},
		broken: [][2]string{{v3Only + `,` + v3TMDB2, v3TMDB2}},
	},
	{
		name:     "a TMDB target's `show` other than its row's `tmdb_tv_id`, and on a row with no `tmdb_tv_id`, a `show` on every TMDB target",
		refused:  regexp.MustCompile(`names show \d+, the row's tmdb_tv_id|names no show on a row with no tmdb_tv_id`),
		accepted: [][2]string{{v3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1}],"tmdb_tv":[{"show":801,"season":1,"episode":1,"episode_ids":[60001]}]}`}},
		broken: [][2]string{
			{v3TMDB1, `"tmdb_tv":[{"show":800,"season":1,"episode":1,"episode_ids":[50001]}]`},
			{v3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1}],"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[60001]}]}`},
		},
	},
	{
		name:     "an order-only object's `series` other than its row's `tvdb_id`, and on a row with no `tvdb_id`, a `series` on every object",
		refused:  regexp.MustCompile(`tvdb_order_only\[\d+\] names (series \d+, the row's tvdb_id|no series on a row with no tvdb_id)`),
		accepted: [][2]string{{v3Only, `"tvdb_order_only":[{"future":1,"episode_ids":[9101]}]`}},
		broken: [][2]string{
			{v3Only, `"tvdb_order_only":[{"series":500,"episode_ids":[9101]}]`},
			{`{"anidb_id":200,"tvdb_id":600,"last":{"regular":1},"episodes":[` + v3Run200 + `]}`, `{"anidb_id":200,"tvdb_id":600,"last":{"regular":1},"episodes":[` + v3Run200 + `]},{"anidb_id":201,"last":{"regular":1},"episodes":[{"kind":"regular","start":1,"end":1,"tvdb_order_only":[{"episode_ids":[9101]}],"tmdb_movies":[30]}]}`},
		},
	},
	{
		name:     "one id per episode of its run in a TMDB target and in an order-only object",
		refused:  regexp.MustCompile(`(TMDB episode ids|TVDB records) for \d+ episodes`),
		accepted: [][2]string{{v3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1}],"tmdb_tv":[{"show":801,"season":1,"episode":1,"episode_ids":[60001]}]}`}},
		broken: [][2]string{
			{v3TMDB1, `"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001,50009]}]`},
			{v3Only, `"tvdb_order_only":[{"episode_ids":[9101,9102]}]`},
		},
	},
	{
		name:     "one TMDB episode id per TMDB episode, and one TMDB episode per id, across the rows",
		refused:  regexp.MustCompile(`TMDB TV \d+ S\d+E\d+ has the episode ids|TMDB episode id \d+ names`),
		accepted: [][2]string{{`"tmdb_tv":[]`, `"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001]}]`}},
		broken: [][2]string{
			{`"tmdb_tv":[]`, `"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50009]}]`},
			{`"tmdb_tv":[]`, `"tmdb_tv":[{"season":0,"episode":1,"episode_ids":[50001]}]`},
		},
	},
	{
		name:     "the order of the TMDB targets, by show, season and episode, of the order-only objects, by series and first id, and in `tvdb` of the rows, of the orders after the first, of the seasons and of the runs",
		refused:  regexp.MustCompile(`is not after`),
		accepted: [][2]string{{v3TMDB1, `"tmdb_tv":[{"show":799,"season":3,"episode":1,"episode_ids":[60001]},{"season":1,"episode":1,"episode_ids":[50001]},{"season":1,"episode":7,"episode_ids":[50007]}]`}},
		broken: [][2]string{
			{v3TMDB1, `"tmdb_tv":[{"season":1,"episode":1,"episode_ids":[50001]},{"show":799,"season":3,"episode":1,"episode_ids":[60001]}]`},
			{v3TMDB1, `"tmdb_tv":[{"season":1,"episode":7,"episode_ids":[50007]},{"season":1,"episode":1,"episode_ids":[50001]}]`},
			{v3Row600, v3Row600 + `,{"series":599,"dead":true}`},
			{`"type":"regional","id":5`, `"type":"regional","id":3`},
			{v3Seasons, `"seasons":[{"season":2,"ids":[7003],"episodes":2},{"season":1,"ids":[7002,7005],"episodes":2}]`},
			{v3Runs, `"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9002,9003]},{"season":0,"episode":1,"episode_ids":[9000]}]`},
		},
	},
	{
		name:     "every TMDB target and every run of an order at most 1,048,576 at its last episode",
		refused:  regexp.MustCompile(`tmdb_tv\[\d+\] lands episode \d+ on target episode \d+, above|ends at episode \d+, above`),
		accepted: [][2]string{{`"last":{"regular":1},"episodes":[` + v3Run200, `"last":{"regular":2},"episodes":[{"kind":"regular","start":1,"end":2,"tmdb_tv":[{"show":801,"season":1,"episode":1048575,"episode_ids":[60001,60002]}]}`}},
		broken: [][2]string{
			{`"last":{"regular":1},"episodes":[` + v3Run200, `"last":{"regular":2},"episodes":[{"kind":"regular","start":1,"end":2,"tmdb_tv":[{"show":801,"season":1,"episode":1048576,"episode_ids":[60001,60002]}]}`},
			{`{"season":2,"episode":1,"episode_ids":[9003,9000]}`, `{"season":2,"episode":1048576,"episode_ids":[9003,9000]}`},
		},
	},
	{
		name:     "every id of a target's `episode_ids` in the official order of its series, at the target's place and alone there",
		refused:  regexp.MustCompile(`tvdb\[\d+\]: (names its records on series \d+, which has no live row|record \d+ (is not in series \d+'s official order|shares its official slot|is at the official slot))`),
		accepted: [][2]string{{v3TV1, `"tvdb":[{"season":1,"episode":1}]`}},
		broken: [][2]string{
			{v3TV1, `"tvdb":[{"season":1,"episode":1,"episode_ids":[9101]}]`},
			{v3TV1, `"tvdb":[{"season":1,"episode":2,"episode_ids":[9001]}]`},
			{v3Run200, `{"kind":"regular","start":1,"end":1,"tvdb":[{"season":1,"episode":1,"episode_ids":[9601]}]}`},
			{`{"season":1,"ids":[7001],"episodes":3}],` + v3Runs, `{"season":1,"ids":[7001],"episodes":4}],"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":1,"episode":1,"episode_ids":[9001]},{"season":1,"episode":1,"episode_ids":[9201]},{"season":1,"episode":2,"episode_ids":[9002,9003]}]`},
		},
	},
	{
		name:     "every order-only id in another order of its series and not in the official one, and no id twice for one episode",
		refused:  regexp.MustCompile(`tvdb_order_only\[\d+\](: record \d+ is not only in a non-official order| names series \d+, which has no live row| names record \d+ for episode \d+, as)`),
		accepted: [][2]string{{v3AltRuns, `"seasons":[{"season":1,"ids":[7010],"episodes":4}],"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9101,9003,9102]}]`}},
		broken: [][2]string{
			{v3Only, `"tvdb_order_only":[{"episode_ids":[9001]}]`},
			{v3Only, `"tvdb_order_only":[{"episode_ids":[9999]}]`},
			{v3Only, `"tvdb_order_only":[{"series":600,"episode_ids":[9101]}]`},
			{v3Only, `"tvdb_order_only":[{"episode_ids":[9101]},{"episode_ids":[9101]}]`},
		},
	},
	{
		name:     "every row of `tvdb` for a series that an anime row, a target or an order-only object names",
		refused:  regexp.MustCompile(`is named by no anime row, target or order-only record`),
		accepted: [][2]string{{v3Row600, `{"series":600,"dead":true}`}},
		broken:   [][2]string{{v3Row600, v3Row600 + `,{"series":700,"dead":true}`}, {v3Row600, v3Row600 + `,` + v3Series7}},
	},
	{
		name:     "`merged_into` other than the row's own series",
		refused:  regexp.MustCompile(`merged_into is the row's own series`),
		accepted: [][2]string{{`"merged_into":500`, `"merged_into":601`}},
		broken:   [][2]string{{`"merged_into":500`, `"merged_into":600`}},
	},
	{
		name:     "each `type` and each `id` of an order once in a row",
		refused:  regexp.MustCompile(`appears twice`),
		accepted: [][2]string{{`"type":"regional","id":5`, `"type":"altdvd","id":6`}},
		broken:   [][2]string{{`"type":"regional","id":5`, `"type":"dvd","id":5`}, {`"type":"regional","id":5`, `"type":"regional","id":4`}},
	},
	{
		name:     "`records` true to the order's episodes",
		refused:  regexp.MustCompile(`but its ids are`),
		accepted: [][2]string{{`"records":"mixed",` + v3AltRuns, `"records":"own","seasons":[{"season":1,"ids":[7010],"episodes":1}],"episodes":[{"season":1,"episode":1,"episode_ids":[9101]}]`}},
		broken:   [][2]string{{`"records":"aired"`, `"records":"own"`}, {`"records":"mixed"`, `"records":"aired"`}},
	},
	{
		name:     "a season's `episodes` equal to the number its runs place, and every run in a season that `seasons` lists",
		refused:  regexp.MustCompile(`its runs place`),
		accepted: [][2]string{{`{"season":1,"ids":[7004],"episodes":0}`, `{"season":1,"ids":[7004],"episodes":0},{"season":2,"ids":[7006],"episodes":0}`}},
		broken: [][2]string{
			{`{"season":1,"ids":[7002,7005],"episodes":2}`, `{"season":1,"ids":[7002,7005],"episodes":3}`},
			{v3Seasons, `"seasons":[{"season":1,"ids":[7002,7005],"episodes":2}]`},
		},
	},
	{
		name:     "every run of an order maximal, and at a place with several episodes, a run for each",
		refused:  regexp.MustCompile(`continues the run before it|holds several records, so each is its own run`),
		accepted: [][2]string{{v3AltRuns, `"seasons":[{"season":1,"ids":[7010],"episodes":3}],"episodes":[{"season":1,"episode":1,"episode_ids":[9001]},{"season":1,"episode":1,"episode_ids":[9101]},{"season":1,"episode":2,"episode_ids":[9003]}]`}},
		broken: [][2]string{
			{`{"season":2,"episode":1,"episode_ids":[9003,9000]}`, `{"season":2,"episode":1,"episode_ids":[9003]},{"season":2,"episode":2,"episode_ids":[9000]}`},
			{v3AltRuns, `"seasons":[{"season":1,"ids":[7010],"episodes":3}],"episodes":[{"season":1,"episode":1,"episode_ids":[9001,9101]},{"season":1,"episode":2,"episode_ids":[9003]}]`},
		},
	},
	{
		name:     "an episode id once in the official order and in one row only, and a season id once in the file",
		refused:  regexp.MustCompile(`sits twice in the official order|is also in series \d+|'s record \d+ is also at`),
		accepted: [][2]string{{`"ids":[7010]`, `"ids":[6999,7010]`}},
		broken: [][2]string{
			{`{"season":1,"ids":[7001],"episodes":3}],` + v3Runs, `{"season":1,"ids":[7001],"episodes":4}],"episodes":[{"season":0,"episode":1,"episode_ids":[9000]},{"season":1,"episode":1,"episode_ids":[9001,9002,9003,9001]}]`},
			{v3Row600, `{"series":600,"orders":[{"type":"official","id":1,"seasons":[{"season":1,"ids":[7600],"episodes":1}],"episodes":[{"season":1,"episode":1,"episode_ids":[9001]}]}]}`},
			{`"ids":[7010]`, `"ids":[6999,7001]`},
		},
	},
}
