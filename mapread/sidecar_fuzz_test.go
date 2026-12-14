package mapread

import (
	"bytes"
	"crypto/sha256"
	"testing"
)

// FuzzParseSidecar_canonical holds ParseSidecar to its strictness: any input
// it accepts is exactly the line Sidecar writes for the sum it read, its
// final newline optional.
func FuzzParseSidecar_canonical(f *testing.F) {
	side := Sidecar(sha256.Sum256([]byte("animap")))
	f.Add(side)
	f.Add(side[:len(side)-1])
	f.Add(bytes.Replace(side, []byte("  "), []byte(" *"), 1))
	f.Add(bytes.ReplaceAll(side, []byte("\n"), []byte("\r\n")))
	f.Add(append(bytes.Clone(side), side...))
	f.Add(bytes.ToUpper(side))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		sum, err := ParseSidecar(b)
		if err != nil {
			return
		}
		want := Sidecar(sum)
		if !bytes.Equal(b, want) && !bytes.Equal(append(bytes.Clone(b), '\n'), want) {
			t.Errorf("ParseSidecar(%q) accepted a sum whose sidecar is %q", b, want)
		}
	})
}
