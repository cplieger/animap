package mapread

import (
	"encoding/hex"
	"fmt"
	"regexp"
)

// The release assets a data release carries.
const (
	AssetName   = "animap.json"
	SidecarName = "animap.json.sha256"
)

// sidecarRE is the line Sidecar writes, its final newline optional.
var sidecarRE = regexp.MustCompile(`^([0-9a-f]{64}) {2}` + regexp.QuoteMeta(AssetName) + `\n?$`)

// Sidecar is sum's sidecar: sha256sum's text-mode line for AssetName,
// "<64 lower-case hex>  animap.json\n", which `sha256sum -c` checks.
func Sidecar(sum [32]byte) []byte {
	return []byte(hex.EncodeToString(sum[:]) + "  " + AssetName + "\n")
}

// ParseSidecar reads a sidecar: exactly the line Sidecar writes, the final
// newline optional. Anything else is an error matching ErrChecksum, which
// quotes none of b. It reads no size cap; the caller bounds b.
func ParseSidecar(b []byte) ([32]byte, error) {
	var sum [32]byte
	m := sidecarRE.FindSubmatch(b)
	if m == nil {
		return sum, fmt.Errorf("%w: not one sha256sum line for animap.json", ErrChecksum)
	}
	// Cannot fail: sidecarRE admits exactly 64 lower-case hex digits.
	_, _ = hex.Decode(sum[:], m[1])
	return sum, nil
}
