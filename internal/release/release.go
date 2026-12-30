// Package release holds what verify adds to mapread's checks before an
// export is published: the census floors for a first release, and the
// export's freshness.
package release

import (
	"fmt"
	"strings"
	"time"

	"github.com/cplieger/animap/mapread"
)

// Floors apply when there is no comparable previous release: about half
// of the census of the 2026-10-20 export, and for TMDB TV, which version 3
// alone states, of the first count on 2026-12-29.
var Floors = mapread.Census{
	Entries: 10000, EntriesWithParts: 6500, RowsOnTVDB: 3500,
	EpisodesOnTVDB: 70000, EpisodesWithMovies: 1400, AniDBEpisodeIDs: 145000, TVDBEpisodeIDs: 70000, EpisodesOnTMDBTV: 70000,
}

const (
	// maxExportAge bounds generated_at: the export is built once a week,
	// so a week plus a day for a late build.
	maxExportAge = 8 * 24 * time.Hour
	// maxDumpAge bounds sources.anidb.titles_dump: the private build
	// refuses a dump over 14 days old, and its export stands for up to
	// maxExportAge until the next weekly build, so only a build that let
	// a stale dump through goes past this.
	maxDumpAge = 22 * 24 * time.Hour
)

// Stale lists why doc is too old to publish at now, nil when it is fresh:
// generated_at more than maxExportAge before now, titles_dump more than
// maxDumpAge before now's UTC date. doc must be one mapread decoded. An
// error is a date it does not hold or one in the future, which would keep
// an old export fresh; a dump may be dated a day ahead.
func Stale(doc *mapread.Document, now time.Time) ([]string, error) {
	built, err := instant(doc.GeneratedAt)
	if err != nil {
		return nil, fmt.Errorf("release: generated_at: %w", err)
	}
	dump, err := time.Parse(time.DateOnly, doc.Sources.AniDB.TitlesDump)
	if err != nil {
		return nil, fmt.Errorf("release: sources.anidb.titles_dump: %w", err)
	}
	y, m, d := now.UTC().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	switch {
	case built.After(now):
		return nil, fmt.Errorf("release: generated_at %s is in the future", doc.GeneratedAt)
	case dump.After(today.AddDate(0, 0, 1)):
		return nil, fmt.Errorf("release: sources.anidb.titles_dump %s is in the future", doc.Sources.AniDB.TitlesDump)
	}
	var out []string
	if age := now.Sub(built); age > maxExportAge {
		out = append(out, fmt.Sprintf("generated_at %s is %s old, over %s", doc.GeneratedAt, days(age), days(maxExportAge)))
	}
	if age := today.Sub(dump); age > maxDumpAge {
		out = append(out, fmt.Sprintf("sources.anidb.titles_dump %s is %s old, over %s", doc.Sources.AniDB.TitlesDump, days(age), days(maxDumpAge)))
	}
	return out, nil
}

// instant reads an RFC 3339 time as mapread accepts it. RFC 3339 §5.6
// allows a lower-case t and z, and a leap second (§5.7), which time.Parse
// refuses; a leap second is read as the second before it.
func instant(s string) (time.Time, error) {
	s = strings.ToUpper(s)
	t, err := time.Parse(time.RFC3339, s)
	if err != nil && len(s) > 19 && s[17:19] == "60" {
		return time.Parse(time.RFC3339, s[:17]+"59"+s[19:])
	}
	return t, err
}

// days writes d in days, to one decimal.
func days(d time.Duration) string {
	return fmt.Sprintf("%.1f days", d.Hours()/24)
}
