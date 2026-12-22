package mapread

import (
	"crypto/sha256"
	"encoding/hex"
)

// ContentHash is the SHA-256, in hex, of what doc publishes as data: its
// version, attribution, anime, entries and TVDB table, a version 3 target
// with ids in the record form Encode writes. GeneratedAt and Sources do not
// change it, so a rebuild that changes only those keeps its hash.
func ContentHash(doc *Document) (string, error) {
	b, err := marshal(struct {
		Anime       []Anime        `json:"anime"`
		Attribution Attribution    `json:"attribution"`
		Entries     []Entry        `json:"entries"`
		TVDB        []SeriesOrders `json:"tvdb,omitzero"`
		Version     int            `json:"version"`
	}{doc.Anime, doc.Attribution, doc.Entries, doc.TVDB, doc.Version}, doc.Version)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
