package mapread

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
)

// Encode returns doc's canonical encoding, doc being non-nil: minified,
// with no HTML escaping, no trailing newline and the members in declared
// order. It does not validate; Decode does.
// A document Decode read may hold an anime row or an ids object filled only
// by members this package does not know: Encode writes the row as its
// anidb_id alone and the ids object empty, and Decode refuses both.
func Encode(doc *Document) ([]byte, error) {
	return jsonv2.Marshal(doc, json.DefaultOptionsV1(), jsontext.EscapeForHTML(false))
}
