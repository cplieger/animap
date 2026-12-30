package mapread

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Limits bound one Decode. A zero field takes DefaultLimits' value.
type Limits struct {
	// MaxDocumentBytes caps the whole document.
	MaxDocumentBytes int64 `json:"max_document_bytes"`
	// MaxRows caps each table's rows.
	MaxRows int `json:"max_rows"`
	// MaxRowBytes caps one encoded row, and the sources and attribution
	// members.
	MaxRowBytes int `json:"max_row_bytes"`
	// MaxEpisodes caps the AniDB episodes all entries' parts name, summed,
	// what Index.Episodes expands over every entry; and apart from them
	// the episodes the runs' tmdb_movies name, once per movie, what
	// Index.AtTMDBMovie expands over every movie.
	MaxEpisodes int `json:"max_episodes"`
}

// The default limits are about 2.5 times the 2026-10 document (13.4 MB),
// 3.4 times its larger table (38,323 entries), 10 times its largest row
// and 8 times the episodes its entries name.
const (
	defaultDocumentBytes = 32 << 20
	defaultRows          = 1 << 17
	defaultRowBytes      = 256 << 10
	defaultEpisodes      = 1 << 21
)

// DefaultLimits are the limits a zero Limits takes.
func DefaultLimits() Limits {
	return Limits{MaxDocumentBytes: defaultDocumentBytes, MaxRows: defaultRows, MaxRowBytes: defaultRowBytes, MaxEpisodes: defaultEpisodes}
}

// maxNumber bounds every episode number, count and season, so the
// arithmetic within one run or part (a target plus an offset into the run,
// End-Start+1) stays far inside a 32-bit int; episodeBudget guards the
// sums over parts and over movies.
const maxNumber = 1 << 20

func (l Limits) orDefault() Limits {
	if l.MaxDocumentBytes <= 0 {
		l.MaxDocumentBytes = defaultDocumentBytes
	}
	if l.MaxRows <= 0 {
		l.MaxRows = defaultRows
	}
	if l.MaxRowBytes <= 0 {
		l.MaxRowBytes = defaultRowBytes
	}
	if l.MaxEpisodes <= 0 {
		l.MaxEpisodes = defaultEpisodes
	}
	return l
}

// Errors Decode, Source.Latest and Release.Fetch return, matched with
// errors.Is. Each refuses the release or its document; Refusal reports
// which. An empty or truncated body, a failed read and a failed HTTP status
// match none of them.
var (
	ErrVersion     = errors.New("mapread: unsupported version")
	ErrNotDocument = errors.New("mapread: not an animap document")
	ErrTooLarge    = errors.New("mapread: over a decode limit")
	ErrInvalid     = errors.New("mapread: invalid document")
	ErrChecksum    = errors.New("mapread: checksum mismatch")
	ErrRelease     = errors.New("mapread: unexpected release answer")
	ErrRedirect    = errors.New("mapread: redirect refused")
	ErrProvenance  = errors.New("mapread: release not made by the publish workflow")
)

// VersionError is a document of another version; it matches ErrVersion.
type VersionError struct{ Found int }

func (e *VersionError) Error() string {
	return fmt.Sprintf("mapread: document is version %d, this reader reads versions %d to %d", e.Found, versions[0], versions[len(versions)-1])
}

// Unwrap makes errors.Is(err, ErrVersion) hold.
func (*VersionError) Unwrap() error { return ErrVersion }

// errOverCap is what capReader returns past its cap.
var errOverCap = errors.New("mapread: document over the byte cap")

// capReader reads at most left bytes and fails, rather than truncating,
// when r holds more. It records a failed read, which is what tells it from
// a malformed document.
type capReader struct {
	r       io.Reader
	readErr error
	left    int64
	over    bool
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.readErr != nil {
		// jsontext drops an error that came with bytes.
		return 0, c.readErr
	}
	if c.left <= 0 {
		var probe [1]byte
		n, err := c.r.Read(probe[:])
		if n > 0 {
			c.over = true
			return 0, errOverCap
		}
		return 0, c.note(err)
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, c.note(err)
}

// note records err unless it is io.EOF itself: jsontext takes only that for
// the end, and an error that wraps it for a failed read.
func (c *capReader) note(err error) error {
	if err != nil && err != io.EOF { //nolint:errorlint // see above
		c.readErr = err
	}
	return err
}

// errRepeated is a name that repeats another of its object, by foldKey.
var errRepeated = errors.New("a member name is repeated")

// reader reads JSON of UTF-8 alone, a stream that ends too early as
// io.ErrUnexpectedEOF. It leaves repeated names to skip and members, which
// refuse them by foldKey.
type reader struct{ *jsontext.Decoder }

func newReader(r io.Reader) reader {
	return reader{jsontext.NewDecoder(r, jsontext.AllowDuplicateNames(true))}
}

// open reads the start of an object or an array, or a null as false.
func (r reader) open(kind jsontext.Kind) (bool, error) {
	tok, err := r.ReadToken()
	switch {
	case err != nil:
		return false, err
	case tok.Kind() == 'n':
		return false, nil
	case tok.Kind() != kind:
		return false, fmt.Errorf("starts with %s, not %s", tok.Kind(), kind)
	}
	return true, nil
}

// more reports whether something else than the closing token follows; a
// stream that ends or fails there is an error of the next read.
func (r reader) more() bool {
	kind := r.PeekKind()
	return kind != '}' && kind != ']'
}

// pending is the error the next read fails with, nil when a token follows.
// It invalidates the value read last.
func (r reader) pending() error {
	if r.PeekKind() != jsontext.KindInvalid {
		return nil
	}
	_, err := r.ReadToken()
	return err
}

func (r reader) key() (string, error) {
	tok, err := r.ReadToken()
	if err != nil {
		return "", err
	}
	return tok.String(), nil
}

func (r reader) closing() error {
	_, err := r.ReadToken()
	return err
}

// end checks that nothing follows the value read.
func (r reader) end() error {
	switch _, err := r.ReadToken(); {
	case err == nil:
		return errors.New("trailing data after the value")
	case err != io.EOF: //nolint:errorlint // capReader.note says why
		return err
	}
	return nil
}

// skip reads one value and refuses a repeated name in any of its objects.
func (r reader) skip() error {
	var open []map[string]bool
	for {
		tok, err := r.ReadToken()
		if err != nil {
			return err
		}
		switch tok.Kind() {
		case '{':
			open = append(open, map[string]bool{})
		case '[':
			open = append(open, nil)
		case '}', ']':
			open = open[:len(open)-1]
		case '"':
			// The stack counts names and values, so a name makes it odd.
			if _, n := r.StackIndex(r.StackDepth()); len(open) > 0 && open[len(open)-1] != nil && n%2 == 1 {
				f := foldKey(tok.String())
				if open[len(open)-1][f] {
					return errRepeated
				}
				open[len(open)-1][f] = true
			}
		}
		if len(open) == 0 {
			return nil
		}
	}
}

// Decode reads one document from r, streaming it, under lim. A version
// Versions does not list is ErrVersion before any other member is decoded,
// as is the earlier version 2 shape once sources is decoded. It refuses a document
// that is not UTF-8 or breaks a rule the README lists under "Decode rules"
// for its version; it does not check an entry's parts against its
// ids.anidb. Unknown members are ignored at every level, also one matching
// a known key only case-insensitively; a key repeated case-insensitively in
// one object is invalid.
func Decode(r io.Reader, lim Limits) (*Document, error) {
	lim = lim.orDefault()
	cr := &capReader{r: r, left: lim.MaxDocumentBytes}
	d := &decoder{dec: newReader(cr), cr: cr, lim: lim}
	doc, err := d.document()
	if err != nil {
		return nil, err
	}
	if err := validate(doc, lim); err != nil {
		return nil, err
	}
	return doc, nil
}

type decoder struct {
	dec reader
	cr  *capReader
	lim Limits
	v3  bool
}

// stream classifies a failure of the document stream: past the byte cap;
// a failed read, or a stream that ended mid-document, which stays plain;
// else malformed JSON or not UTF-8. It words jsontext's errors itself, since
// their text quotes the document.
func (d *decoder) stream(what string, err error) error {
	switch {
	case d.cr.over || errors.Is(err, errOverCap):
		return fmt.Errorf("%w: document over %d bytes", ErrTooLarge, d.lim.MaxDocumentBytes)
	case d.cr.readErr != nil:
		return fmt.Errorf("mapread: %s: %w", what, d.cr.readErr)
	case errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("mapread: %s: document truncated: %w", what, io.ErrUnexpectedEOF)
	}
	if bad, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		return fmt.Errorf("%w: %s: not JSON in UTF-8 at byte %d", ErrNotDocument, what, bad.ByteOffset)
	}
	return fmt.Errorf("%w: %s: %w", ErrNotDocument, what, err)
}

// value classifies a failure inside the value what: a repeated name is a
// broken rule of the format, everything else the stream's.
func (d *decoder) value(what string, err error) error {
	if errors.Is(err, errRepeated) {
		return fmt.Errorf("%w: %s: %w", ErrInvalid, what, err)
	}
	return d.stream(what, err)
}

// documentMembers are the known top-level members after version, in the
// order a document carries them; version 2 has all but the last, the TVDB
// table.
var documentMembers = [...]string{"generated_at", "sources", "attribution", "anime", "entries", keyTVDB}

// Member names the decoder reads in more than one place.
const (
	keyTVDB       = "tvdb"
	keyTVDBID     = "tvdb_id"
	keyType       = "type"
	keyEpisodes   = "episodes"
	keySeries     = "series"
	keySeason     = "season"
	keyEpisode    = "episode"
	keyEpisodeIDs = "episode_ids"
)

// reserved is the error for a member only version 3 defines, in a version
// 2 document.
func reserved(what string) error {
	return fmt.Errorf("%s is a version 3 member, which a version 2 document may not carry", what)
}

func (d *decoder) memberList() []string {
	if d.v3 {
		return documentMembers[:]
	}
	return documentMembers[:len(documentMembers)-1]
}

func (d *decoder) document() (*Document, error) {
	ok, err := d.dec.open('{')
	switch {
	case errors.Is(err, io.EOF) && !d.cr.over:
		return nil, fmt.Errorf("mapread: body is empty: %w", err)
	case err != nil:
		return nil, d.stream("document", err)
	case !ok:
		return nil, fmt.Errorf("%w: document is null", ErrNotDocument)
	}
	doc := &Document{}
	if err := d.version(doc); err != nil {
		return nil, err
	}
	if err := d.members(doc); err != nil {
		return nil, err
	}
	if err := d.dec.end(); err != nil {
		return nil, d.stream("after the document", err)
	}
	return doc, nil
}

// members reads the members after version: each known one once, in
// order, every other skipped; a key repeating another case-insensitively,
// version included, is refused.
func (d *decoder) members(doc *Document) error {
	seen, got, list := -1, 0, d.memberList()
	keys := map[string]bool{foldKey("version"): true}
	for d.dec.more() {
		key, err := d.dec.key()
		if err != nil {
			return d.stream("document key", err)
		}
		f := foldKey(key)
		if keys[f] {
			return fmt.Errorf("%w: %w", ErrNotDocument, errRepeated)
		}
		keys[f] = true
		i := indexOf(list, key)
		if i < 0 {
			if err := d.unknown(key); err != nil {
				return err
			}
			continue
		}
		if i <= seen {
			return fmt.Errorf("%w: %s is out of order", ErrNotDocument, key)
		}
		seen, got = i, got+1
		if err := d.member(doc, key); err != nil {
			return err
		}
	}
	return d.finish(got, list)
}

// unknown skips a member this document's version does not have, and
// refuses tvdb, version 3's, on a version 2 document.
func (d *decoder) unknown(key string) error {
	if key == keyTVDB {
		return fmt.Errorf("%w: %w", ErrInvalid, reserved(key))
	}
	if err := d.dec.skip(); err != nil {
		return d.value("an unknown member", err)
	}
	return nil
}

// finish reads the closing brace, then refuses a document holding got of
// the members list when that is not all of them.
func (d *decoder) finish(got int, list []string) error {
	if err := d.close(); err != nil {
		return err
	}
	if got < len(list) {
		return fmt.Errorf("%w: a member of %v is missing", ErrNotDocument, list)
	}
	return nil
}

// foldKey maps each rune to the smallest of its simple case folds, so two
// keys fold equal exactly when strings.EqualFold holds, as encoding/json
// matches a member.
func foldKey(key string) string {
	var b strings.Builder
	b.Grow(len(key))
	for _, r := range key {
		c := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			c = min(c, f)
		}
		b.WriteRune(c)
	}
	return b.String()
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

// close reads the document's closing brace. A caller runs it before
// judging the members it read, so a cut or failed stream is reported as
// such whatever more answered there.
func (d *decoder) close() error {
	if err := d.dec.closing(); err != nil {
		return d.stream("document end", err)
	}
	return nil
}

// version reads the first member, which must be version.
func (d *decoder) version(doc *Document) error {
	if !d.dec.more() {
		if err := d.close(); err != nil {
			return err
		}
		return fmt.Errorf("%w: document is empty", ErrNotDocument)
	}
	key, err := d.dec.key()
	if err != nil {
		return d.stream("document key", err)
	}
	if key != "version" {
		return fmt.Errorf("%w: the first member is not version", ErrNotDocument)
	}
	raw, err := d.dec.ReadValue()
	if err != nil {
		return d.stream("version", err)
	}
	v, null, bad := intOf(raw)
	if err := d.dec.pending(); err != nil {
		return d.stream("version", err)
	}
	switch {
	case bad != nil:
		return fmt.Errorf("%w: version: %w", ErrNotDocument, bad)
	case null:
		return fmt.Errorf("%w: version is null", ErrNotDocument)
	case !slices.Contains(versions[:], v):
		return &VersionError{Found: v}
	}
	doc.Version, d.v3 = v, v == version3
	return nil
}

func (d *decoder) member(doc *Document, key string) error {
	switch key {
	case "generated_at":
		raw, err := d.raw(key)
		if err != nil {
			return err
		}
		return d.row(key, raw, func(w *walker) error { return w.instant("generated_at", &doc.GeneratedAt) })
	case "sources":
		raw, err := d.raw(key)
		if err != nil {
			return err
		}
		return d.row(key, raw, func(w *walker) error { return w.sources(&doc.Sources) })
	case "attribution":
		raw, err := d.raw(key)
		if err != nil {
			return err
		}
		return d.row(key, raw, func(w *walker) error { return w.attribution(&doc.Attribution) })
	case "anime":
		rows, err := table(d, key, (*walker).anime)
		doc.Anime = rows
		return err
	case keyTVDB:
		rows, err := table(d, key, (*walker).seriesOrders)
		doc.TVDB = rows
		return err
	}
	rows, err := table(d, key, (*walker).entry)
	doc.Entries = rows
	return err
}

// raw reads the next value whole, under MaxRowBytes, and refuses a key
// repeated in any of its objects.
func (d *decoder) raw(what string) (jsontext.Value, error) {
	raw, err := d.dec.ReadValue()
	if err != nil {
		return nil, d.value(what, err)
	}
	if len(raw) > d.lim.MaxRowBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes, over %d", ErrTooLarge, what, len(raw), d.lim.MaxRowBytes)
	}
	if err := newReader(bytes.NewReader(raw)).skip(); err != nil {
		return nil, d.value(what, err)
	}
	return raw, nil
}

func table[T any](d *decoder, name string, row func(*walker, *T) error) ([]T, error) {
	ok, err := d.dec.open('[')
	if err != nil {
		return nil, d.stream(name, err)
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s is null", ErrNotDocument, name)
	}
	out := []T{}
	for i := 0; d.dec.more(); i++ {
		if i == d.lim.MaxRows {
			if err := d.dec.SkipValue(); err != nil {
				return nil, d.stream(name, err)
			}
			return nil, fmt.Errorf("%w: %s has more than %d rows", ErrTooLarge, name, d.lim.MaxRows)
		}
		where := fmt.Sprintf("%s[%d]", name, i)
		raw, err := d.raw(where)
		if err != nil {
			return nil, err
		}
		var v T
		if err := d.row(where, raw, func(w *walker) error { return row(w, &v) }); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := d.dec.closing(); err != nil {
		return nil, d.stream(name, err)
	}
	return out, nil
}

// row walks one complete row under the document's version; any failure
// is ErrInvalid at where, except that a document of the earlier shape
// stays ErrVersion alone.
func (d *decoder) row(where string, raw jsontext.Value, fn func(*walker) error) error {
	w := &walker{dec: newReader(bytes.NewReader(raw)), v3: d.v3}
	err := fn(w)
	if err == nil {
		err = w.dec.end()
	}
	switch {
	case errors.Is(err, ErrVersion):
		return err
	case err != nil:
		return fmt.Errorf("%w: %s: %w", ErrInvalid, where, err)
	}
	return nil
}

// walker reads one row with exact key matching and strict types: a null,
// or a value of the wrong JSON type, is refused for every known member.
// v3 reads the row under version 3's rules, else version 2's.
type walker struct {
	dec reader
	v3  bool
}

// only3 reads a version 3 member with read, and refuses it in a version 2
// document.
func (w *walker) only3(what string, read func() error) (bool, error) {
	if !w.v3 {
		return true, reserved(what)
	}
	return true, read()
}

// object walks an object; field reports whether it consumed key's value,
// and any key it does not is skipped. n is the number of members.
func (w *walker) object(what string, field func(key string) (bool, error)) (n int, err error) {
	ok, err := w.dec.open('{')
	if err != nil {
		return 0, fmt.Errorf("%s: %w", what, err)
	}
	if !ok {
		return 0, fmt.Errorf("%s is null", what)
	}
	for ; w.dec.more(); n++ {
		key, err := w.dec.key()
		if err != nil {
			return 0, err
		}
		known, err := field(key)
		if err != nil {
			return 0, err
		}
		if !known {
			if err := w.dec.SkipValue(); err != nil {
				return 0, err
			}
		}
	}
	return n, w.dec.closing()
}

func (w *walker) array(what string, elem func(i int) error) (n int, err error) {
	ok, err := w.dec.open('[')
	if err != nil {
		return 0, fmt.Errorf("%s: %w", what, err)
	}
	if !ok {
		return 0, fmt.Errorf("%s is null", what)
	}
	for ; w.dec.more(); n++ {
		if err := elem(n); err != nil {
			return 0, err
		}
	}
	return n, w.dec.closing()
}

// intOf reads one JSON value as an integer written with digits alone, as
// Encode writes one: JSON Schema's integer type also admits 2.0 and 2e0.
// null reports true with no error.
func intOf(raw jsontext.Value) (v int, null bool, err error) {
	s := string(raw)
	switch {
	case s == "null":
		return 0, true, nil
	case s == "" || s[0] != '-' && (s[0] < '0' || s[0] > '9'):
		return 0, false, errors.New("not an integer")
	case strings.ContainsAny(s, ".eE"):
		return 0, false, errors.New("not written as an integer")
	}
	n, err := strconv.ParseInt(s, 10, strconv.IntSize)
	if err != nil {
		return 0, false, errors.New("outside this platform's int")
	}
	return int(n), false, nil
}

// integer reads an integer of at least minimum.
func (w *walker) integer(what string, dst *int, minimum int) error {
	raw, err := w.dec.ReadValue()
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	v, null, err := intOf(raw)
	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", what, err)
	case null:
		return fmt.Errorf("%s is null", what)
	case v < minimum:
		return fmt.Errorf("%s is %d, below %d", what, v, minimum)
	}
	*dst = v
	return nil
}

// number reads an episode number, count or season: an integer of at least
// minimum and at most maxNumber.
func (w *walker) number(what string, dst *int, minimum int) error {
	if err := w.integer(what, dst, minimum); err != nil {
		return err
	}
	if *dst > maxNumber {
		return fmt.Errorf("%s is %d, above %d", what, *dst, maxNumber)
	}
	return nil
}

func (w *walker) str(what string, dst *string) error {
	tok, err := w.dec.ReadToken()
	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", what, err)
	case tok.Kind() == 'n':
		return fmt.Errorf("%s is null", what)
	case tok.Kind() != '"':
		return fmt.Errorf("%s starts with %s, not a string", what, tok.Kind())
	}
	*dst = tok.String()
	return nil
}

// instantRE is RFC 3339's date-time (§5.6) in UTC: Z, or the offset
// +00:00, but not -00:00, which says the local offset is unknown (§4.3).
var instantRE = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})[Tt](\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(?:[Zz]|\+00:00)$`)

// instant reads an RFC 3339 time in UTC.
func (w *walker) instant(what string, dst *string) error {
	if err := w.str(what, dst); err != nil {
		return err
	}
	if !utcInstant(*dst) {
		return fmt.Errorf("%s is not an RFC 3339 time in UTC", what)
	}
	return nil
}

// utcInstant reports whether s is an RFC 3339 date-time in UTC. A leap
// second is 23:59:60 UTC (§5.7); time.Parse refuses every second 60.
func utcInstant(s string) bool {
	m := instantRE.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	if _, err := time.Parse(time.DateOnly, m[1]); err != nil {
		return false
	}
	h, _ := strconv.Atoi(m[2])
	mi, _ := strconv.Atoi(m[3])
	sec, _ := strconv.Atoi(m[4])
	return h <= 23 && mi <= 59 && (sec <= 59 || sec == 60 && h == 23 && mi == 59)
}

// isTrue reads a member whose only value is true.
func (w *walker) isTrue(what string, dst *bool) error {
	tok, err := w.dec.ReadToken()
	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", what, err)
	case tok.Kind() != 't':
		return fmt.Errorf("%s is present and not true", what)
	}
	*dst = true
	return nil
}

func (w *walker) kind(what string, dst *Kind) error {
	var s string
	if err := w.str(what, &s); err != nil {
		return err
	}
	if Kind(s).order() < 0 {
		return fmt.Errorf("%s is not a kind", what)
	}
	*dst = Kind(s)
	return nil
}

func (w *walker) share(what string, dst *Share) error {
	var s string
	if err := w.str(what, &s); err != nil {
		return err
	}
	*dst = Share(s)
	if *dst != SharePart && *dst != ShareRepeat {
		return fmt.Errorf("%s is not part or repeat", what)
	}
	return nil
}

func (w *walker) typ(what string, dst *string) error {
	if err := w.str(what, dst); err != nil {
		return err
	}
	if *dst == "" || !ValidType(*dst) {
		return fmt.Errorf("%s is not a type", what)
	}
	return nil
}

// ascendingInts reads a non-empty, strictly ascending list of ids.
func (w *walker) ascendingInts(what string, dst *[]int) error {
	var out []int
	n, err := w.array(what, func(i int) error {
		var v int
		if err := w.integer(fmt.Sprintf("%s[%d]", what, i), &v, 1); err != nil {
			return err
		}
		if i > 0 && v <= out[i-1] {
			return fmt.Errorf("%s is not ascending and unique at %d", what, i)
		}
		out = append(out, v)
		return nil
	})
	if err == nil && n == 0 {
		err = fmt.Errorf("%s is empty", what)
	}
	*dst = out
	return err
}

func (w *walker) anime(a *Anime) error {
	n, err := w.object("anime", func(key string) (bool, error) {
		switch key {
		case "anidb_id":
			return true, w.integer(key, &a.AniDBID, 1)
		case keyType:
			return true, w.typ(key, &a.Type)
		case keyTVDBID:
			return true, w.integer(key, &a.TVDBID, 1)
		case "tmdb_tv_id":
			return w.only3(key, func() error { return w.integer(key, &a.TMDBTVID, 1) })
		case "mal_ids":
			return true, w.ascendingInts(key, &a.MALIDs)
		case "last":
			return true, w.last(&a.Last)
		case "episodes_listed":
			return true, w.isTrue(key, &a.EpisodesListed)
		case keyEpisodes:
			return true, w.runs(&a.Episodes)
		}
		return false, nil
	})
	switch {
	case err != nil:
		return err
	case a.AniDBID == 0:
		return errors.New("anidb_id is missing")
	case n < 2:
		return errors.New("the row carries nothing besides anidb_id")
	}
	return nil
}

func (w *walker) last(l *Last) error {
	n, err := w.object("last", func(key string) (bool, error) {
		p := l.field(Kind(key))
		if p == nil {
			return false, nil
		}
		return true, w.number("last."+key, p, 1)
	})
	if err == nil && n == 0 {
		err = errors.New("last is empty")
	}
	return err
}

func (w *walker) runs(dst *[]Run) error {
	n, err := w.array(keyEpisodes, func(i int) error {
		var r Run
		if err := w.run(fmt.Sprintf("episodes[%d]", i), &r); err != nil {
			return err
		}
		*dst = append(*dst, r)
		return nil
	})
	if err == nil && n == 0 {
		err = errors.New("episodes is empty")
	}
	return err
}

func (w *walker) run(what string, r *Run) error {
	_, err := w.object(what, func(key string) (bool, error) { return w.runMember(what, r, key) })
	switch {
	case err != nil:
		return err
	case r.Kind == "" || r.Start == 0 || r.End == 0:
		return fmt.Errorf("%s needs kind, start and end", what)
	case r.Start > r.End:
		return fmt.Errorf("%s starts at %d after its end %d", what, r.Start, r.End)
	case r.AniDBEpisodeIDs != nil && len(r.AniDBEpisodeIDs) != r.End-r.Start+1:
		return fmt.Errorf("%s has %d AniDB episode ids for %d episodes", what, len(r.AniDBEpisodeIDs), r.End-r.Start+1)
	case r.TMDBMoviesShare != "" && r.TMDBMovies == nil:
		return fmt.Errorf("%s has tmdb_movies_share and no tmdb_movies", what)
	}
	return targetSpans(what, r)
}

// runMember reads member key of run what into r, false for a member it
// does not know.
func (w *walker) runMember(what string, r *Run, key string) (bool, error) {
	switch key {
	case "kind":
		return true, w.kind(what+".kind", &r.Kind)
	case "start":
		return true, w.number(what+".start", &r.Start, 1)
	case "end":
		return true, w.number(what+".end", &r.End, 1)
	case "anidb_episode_ids":
		return true, w.episodeIDs(what+".anidb_episode_ids", &r.AniDBEpisodeIDs)
	case keyTVDB:
		r.TVDB = &[]Target{}
		return true, w.targets(what+".tvdb", r.TVDB)
	case "tvdb_order_only":
		return w.only3(what+".tvdb_order_only", func() error { return w.orderOnly(what+".tvdb_order_only", &r.TVDBOrderOnly) })
	case "tmdb_tv":
		return w.only3(what+".tmdb_tv", func() error {
			r.TMDBTV = &[]TMDBTarget{}
			return w.tmdbTargets(what+".tmdb_tv", r.TMDBTV)
		})
	case "tmdb_movies":
		return true, w.ascendingInts(what+".tmdb_movies", &r.TMDBMovies)
	case "tmdb_movies_share":
		return w.only3(what+".tmdb_movies_share", func() error { return w.share(what+".tmdb_movies_share", &r.TMDBMoviesShare) })
	}
	return false, nil
}

// targetSpans holds each of r's targets to the run's span: one TVDB
// episode id per episode when it has them, and its last landing, its
// episode plus the span less one, at most maxNumber; one TMDB episode id
// per episode, and its last landing the same; and one TVDB record per
// episode in each order-only object, an episode naming a record once.
func targetSpans(what string, r *Run) error {
	span := r.End - r.Start + 1
	if r.TVDB != nil {
		for j, t := range *r.TVDB {
			switch {
			case t.EpisodeIDs != nil && len(t.EpisodeIDs) != span:
				return fmt.Errorf("%s.tvdb[%d] has %d TVDB episode ids for %d episodes", what, j, len(t.EpisodeIDs), span)
			case t.Episode+span-1 > maxNumber:
				return fmt.Errorf("%s.tvdb[%d] lands episode %d on target episode %d, above %d", what, j, r.End, t.Episode+span-1, maxNumber)
			}
		}
	}
	if r.TMDBTV != nil {
		for j, t := range *r.TMDBTV {
			switch {
			case len(t.EpisodeIDs) != span:
				return fmt.Errorf("%s.tmdb_tv[%d] has %d TMDB episode ids for %d episodes", what, j, len(t.EpisodeIDs), span)
			case t.Episode+span-1 > maxNumber:
				return fmt.Errorf("%s.tmdb_tv[%d] lands episode %d on target episode %d, above %d", what, j, r.End, t.Episode+span-1, maxNumber)
			}
		}
	}
	return orderOnlySpans(what, span, r)
}

// orderOnlySpans holds each order-only object of r to one record per
// episode, span of them, and refuses an episode for which two objects
// name one record. It walks each episode's records once, with a map from
// each record to the first object naming it, so the work is the records
// r holds.
func orderOnlySpans(what string, span int, r *Run) error {
	for j, o := range r.TVDBOrderOnly {
		if len(o.EpisodeIDs) != span {
			return fmt.Errorf("%s.tvdb_order_only[%d] has %d TVDB records for %d episodes", what, j, len(o.EpisodeIDs), span)
		}
	}
	if len(r.TVDBOrderOnly) < 2 {
		return nil
	}
	first := make(map[int]int, len(r.TVDBOrderOnly))
	for off := range span {
		clear(first)
		for j, o := range r.TVDBOrderOnly {
			id := o.EpisodeIDs[off]
			if k, ok := first[id]; ok {
				return fmt.Errorf("%s.tvdb_order_only[%d] names record %d for episode %d, as tvdb_order_only[%d] does", what, j, id, r.Start+off, k)
			}
			first[id] = j
		}
	}
	return nil
}

// episodeIDs reads a list of episode ids, one per episode of a run in
// number order, so not sorted; its caller checks its length.
func (w *walker) episodeIDs(what string, dst *[]int) error {
	out := []int{}
	_, err := w.array(what, func(i int) error {
		var v int
		if err := w.integer(fmt.Sprintf("%s[%d]", what, i), &v, 1); err != nil {
			return err
		}
		out = append(out, v)
		return nil
	})
	*dst = out
	return err
}

// targets reads a run's TVDB targets, each with its season and episode, and
// an optional series, episode_ids, default and share.
func (w *walker) targets(what string, dst *[]Target) error {
	_, err := w.array(what, func(i int) error {
		at := fmt.Sprintf("%s[%d]", what, i)
		t := Target{Season: -1}
		_, err := w.object(at, func(key string) (bool, error) {
			switch key {
			case keySeries:
				return true, w.integer(at+".series", &t.Series, 1)
			case keySeason:
				return true, w.number(at+".season", &t.Season, 0)
			case keyEpisode:
				return true, w.number(at+".episode", &t.Episode, 1)
			case keyEpisodeIDs:
				return true, w.episodeIDs(at+".episode_ids", &t.EpisodeIDs)
			case "default":
				return true, w.isTrue(at+".default", &t.Default)
			case "share":
				return w.only3(at+".share", func() error { return w.share(at+".share", &t.Share) })
			}
			return false, nil
		})
		switch {
		case err != nil:
			return err
		case t.Season < 0 || t.Episode == 0:
			return fmt.Errorf("%s needs season and episode", at)
		}
		*dst = append(*dst, t)
		return nil
	})
	return err
}

// tmdbTargets reads a run's TMDB TV targets, each with its season, episode
// and episode ids.
func (w *walker) tmdbTargets(what string, dst *[]TMDBTarget) error {
	_, err := w.array(what, func(i int) error {
		at := fmt.Sprintf("%s[%d]", what, i)
		t := TMDBTarget{Season: -1}
		_, err := w.object(at, func(key string) (bool, error) {
			switch key {
			case "show":
				return true, w.integer(at+".show", &t.Show, 1)
			case keySeason:
				return true, w.number(at+".season", &t.Season, 0)
			case keyEpisode:
				return true, w.number(at+".episode", &t.Episode, 1)
			case keyEpisodeIDs:
				return true, w.episodeIDs(at+".episode_ids", &t.EpisodeIDs)
			case "share":
				return true, w.share(at+".share", &t.Share)
			}
			return false, nil
		})
		switch {
		case err != nil:
			return err
		case t.Season < 0 || t.Episode == 0 || t.EpisodeIDs == nil:
			return fmt.Errorf("%s needs season, episode and episode_ids", at)
		}
		*dst = append(*dst, t)
		return nil
	})
	return err
}

// orderOnly reads a run's TVDB order-only records: a non-empty list, each
// object with its episode ids.
func (w *walker) orderOnly(what string, dst *[]OrderOnly) error {
	n, err := w.array(what, func(i int) error {
		at := fmt.Sprintf("%s[%d]", what, i)
		var o OrderOnly
		_, err := w.object(at, func(key string) (bool, error) {
			switch key {
			case keySeries:
				return true, w.integer(at+".series", &o.Series, 1)
			case keyEpisodeIDs:
				return true, w.episodeIDs(at+".episode_ids", &o.EpisodeIDs)
			}
			return false, nil
		})
		switch {
		case err != nil:
			return err
		case o.EpisodeIDs == nil:
			return fmt.Errorf("%s needs episode_ids", at)
		}
		*dst = append(*dst, o)
		return nil
	})
	if err == nil && n == 0 {
		err = fmt.Errorf("%s is empty, which is written absent", what)
	}
	return err
}

func (w *walker) entry(e *Entry) error {
	_, err := w.object("entry", func(key string) (bool, error) {
		switch key {
		case "anilist_id":
			return true, w.integer(key, &e.AniListID, 1)
		case keyType:
			return true, w.typ(key, &e.Type)
		case "ids":
			e.IDs = &IDs{}
			return true, w.serviceIDs(e.IDs)
		case "parts":
			return true, w.parts(&e.Parts)
		}
		return false, nil
	})
	if err == nil && e.AniListID == 0 {
		err = errors.New("anilist_id is missing")
	}
	return err
}

func (w *walker) serviceIDs(ids *IDs) error {
	n, err := w.object("ids", func(key string) (bool, error) {
		switch key {
		case keyAniDB:
			return true, w.ascendingInts("ids.anidb", &ids.AniDB)
		case "mal":
			return true, w.ascendingInts("ids.mal", &ids.MAL)
		}
		return false, nil
	})
	if err == nil && n == 0 {
		err = errors.New("ids is empty")
	}
	return err
}

func (w *walker) parts(dst *[]Part) error {
	n, err := w.array("parts", func(i int) error {
		at := fmt.Sprintf("parts[%d]", i)
		var p Part
		_, err := w.object(at, func(key string) (bool, error) {
			switch key {
			case "anidb_id":
				return true, w.integer(at+".anidb_id", &p.AniDBID, 1)
			case "kind":
				return true, w.kind(at+".kind", &p.Kind)
			case "start":
				return true, w.number(at+".start", &p.Start, 1)
			case "end":
				return true, w.number(at+".end", &p.End, 1)
			case "combined":
				return true, w.isTrue(at+".combined", &p.Combined)
			}
			return false, nil
		})
		if err == nil {
			err = checkPart(at, &p)
		}
		if err != nil {
			return err
		}
		*dst = append(*dst, p)
		return nil
	})
	if err == nil && n == 0 {
		err = errors.New("parts is empty")
	}
	return err
}

// checkPart holds one part to its own rules.
func checkPart(at string, p *Part) error {
	switch {
	case p.AniDBID == 0 || p.Kind == "":
		return fmt.Errorf("%s needs anidb_id and kind", at)
	case (p.Start == 0) != (p.End == 0):
		return fmt.Errorf("%s has one of start and end", at)
	case p.Start > p.End:
		return fmt.Errorf("%s starts at %d after its end %d", at, p.Start, p.End)
	case p.Combined && (p.Kind != Regular || p.Start != 0):
		return fmt.Errorf("%s is combined, so it is regular with no range", at)
	}
	return nil
}

// fields reads an object of required string members.
func (w *walker) fields(what string, strs map[string]*string) error {
	seen := map[string]bool{}
	_, err := w.object(what, func(key string) (bool, error) {
		p, ok := strs[key]
		if !ok {
			return false, nil
		}
		seen[key] = true
		return true, w.str(what+"."+key, p)
	})
	if err != nil {
		return err
	}
	for k := range strs {
		if !seen[k] {
			return fmt.Errorf("%s.%s is missing", what, k)
		}
	}
	return nil
}

// maxRevision bounds sources.mapping.revision, in bytes.
const maxRevision = 100

const keyAniDB = "anidb"

// earlierSources are the sources members of the earlier version 2 shape;
// its every document carries all four, so any one names that shape.
var earlierSources = []string{"anime_offline_database", "anime_lists", "anidb_mirror", "overlay"}

func (w *walker) sources(s *Sources) error {
	seen := map[string]bool{}
	_, err := w.object("sources", func(key string) (bool, error) {
		known, err := w.source(key, s)
		seen[key] = known
		return known, err
	})
	if err != nil {
		return err
	}
	for _, k := range []string{"mapping", keyAniDB} {
		if !seen[k] {
			return fmt.Errorf("sources.%s is missing", k)
		}
	}
	return nil
}

// source reads sources member key into s, reporting whether it knows key.
func (w *walker) source(key string, s *Sources) (bool, error) {
	switch key {
	case "mapping":
		err := w.fields("sources.mapping", map[string]*string{"revision": &s.Mapping.Revision})
		if r := s.Mapping.Revision; err == nil && (r == "" || len(r) > maxRevision) {
			err = fmt.Errorf("sources.mapping.revision is empty or over %d bytes", maxRevision)
		}
		return true, err
	case keyAniDB:
		err := w.fields("sources.anidb", map[string]*string{"titles_dump": &s.AniDB.TitlesDump})
		if _, perr := time.Parse(time.DateOnly, s.AniDB.TitlesDump); err == nil && perr != nil {
			err = errors.New("sources.anidb.titles_dump is not a yyyy-mm-dd date")
		}
		return true, err
	}
	if indexOf(earlierSources, key) >= 0 {
		return false, fmt.Errorf("%w: sources.%s is a member of the earlier version 2 shape, which this reader does not read", ErrVersion, key)
	}
	return false, nil
}

func (w *walker) attribution(a *Attribution) error {
	err := w.fields("attribution", map[string]*string{
		"license": &a.License, "license_url": &a.LicenseURL, "contents_license": &a.ContentsLicense,
		"contents_license_url": &a.ContentsLicenseURL, "notice": &a.Notice,
	})
	switch {
	case err != nil:
		return err
	case a.License != "ODbL-1.0" || a.ContentsLicense != "DbCL-1.0":
		return errors.New("attribution licenses are not ODbL-1.0 and DbCL-1.0")
	}
	return nil
}
