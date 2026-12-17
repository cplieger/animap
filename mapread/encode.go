package mapread

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
)

// Encode returns doc's canonical encoding, doc being non-nil: minified,
// with no HTML escaping, no trailing newline, the members in declared order,
// and on version 3 each target with EpisodeIDs in record form. It does not
// validate; Decode does.
// A document Decode read may hold an anime row or an ids object filled only
// by members this package does not know: Encode writes the row as its
// anidb_id alone and the ids object empty, and Decode refuses both.
func Encode(doc *Document) ([]byte, error) {
	return marshal(doc, doc.Version, jsontext.EscapeForHTML(false))
}

// marshal encodes v, all or part of a document of version, as
// encoding/json.Marshal does with opts applied, and on version 3 writes
// each target with EpisodeIDs in record form.
func marshal(v any, version int, opts ...jsonv2.Options) ([]byte, error) {
	all := append([]jsonv2.Options{json.DefaultOptionsV1()}, opts...)
	if version == version3 {
		all = append(all, jsonv2.WithMarshalers(recordForm))
	}
	return jsonv2.Marshal(v, all...)
}

// recordForm writes a version 3 target that names its records: its series,
// ids and default, never its season and episode, which the TVDB table owns.
// A target with no ids takes the default encoding, its slot form.
var recordForm = jsonv2.MarshalToFunc(func(enc *jsontext.Encoder, t Target) error {
	if t.EpisodeIDs == nil {
		return errors.ErrUnsupported
	}
	return jsonv2.MarshalEncode(enc, struct { //nolint:govet // fieldalignment: member order is the record form's JSON order
		Series     int   `json:"series,omitzero"`
		EpisodeIDs []int `json:"episode_ids"`
		Default    bool  `json:"default,omitzero"`
	}{t.Series, t.EpisodeIDs, t.Default})
})
