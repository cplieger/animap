package mapread

import (
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
)

// emptySidecar is sha256sum's text-mode line for an empty animap.json.
const emptySidecar = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855  animap.json\n" // gitleaks:allow

func TestAssetNames(t *testing.T) {
	if AssetName != "animap.json" || SidecarName != AssetName+".sha256" {
		t.Errorf("AssetName, SidecarName = %q, %q; want animap.json and animap.json.sha256", AssetName, SidecarName)
	}
}

func TestSidecarIsSha256sumsLine(t *testing.T) {
	if got := string(Sidecar(sha256.Sum256(nil))); got != emptySidecar {
		t.Errorf("Sidecar(sha256 of nothing) = %q, want %q", got, emptySidecar)
	}
}

func TestSidecarRoundTrip(t *testing.T) {
	for _, body := range []string{"", "a", `{"version":2}`, strings.Repeat("x", 4096)} {
		sum := sha256.Sum256([]byte(body))
		side := Sidecar(sum)
		for name, b := range map[string][]byte{"with its newline": side, "without its newline": side[:len(side)-1]} {
			t.Run(name, func(t *testing.T) {
				got, err := ParseSidecar(b)
				if err != nil || got != sum {
					t.Errorf("ParseSidecar(%q) = %x, %v; want %x, nil", b, got, err, sum)
				}
			})
		}
	}
}

func TestParseSidecarRefuses(t *testing.T) {
	line := strings.TrimSuffix(emptySidecar, "\n")
	hexSum, _, _ := strings.Cut(line, " ")
	for name, in := range map[string]string{
		"empty":                       "",
		"only a newline":              "\n",
		"upper-case hex":              strings.ToUpper(hexSum) + "  animap.json\n",
		"63 digits":                   hexSum[1:] + "  animap.json\n",
		"65 digits":                   "0" + hexSum + "  animap.json\n",
		"a non-hex digit":             "g" + hexSum[1:] + "  animap.json\n",
		"binary mode":                 hexSum + " *animap.json\n",
		"one space":                   hexSum + " animap.json\n",
		"three spaces":                hexSum + "   animap.json\n",
		"a tab":                       hexSum + "\tanimap.json\n",
		"a path":                      hexSum + "  ./animap.json\n",
		"another name":                hexSum + "  other.json\n",
		"no file name":                hexSum + "\n",
		"CRLF":                        line + "\r\n",
		"a trailing space":            line + " \n",
		"two lines":                   emptySidecar + hexSum + "  other.json\n",
		"the line twice":              emptySidecar + emptySidecar,
		"a blank line after the line": emptySidecar + "\n",
		"a leading space":             " " + emptySidecar,
		"a byte order mark":           "\uFEFF" + emptySidecar,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ParseSidecar([]byte(in))
			if !errors.Is(err, ErrChecksum) || Refusal(err) != ErrChecksum || got != [32]byte{} {
				t.Errorf("ParseSidecar(%q) = %x, %v; want the zero sum and ErrChecksum", in, got, err)
			}
			if err != nil && (strings.Contains(err.Error(), hexSum[:16]) || strings.Contains(err.Error(), "other")) {
				t.Errorf("ParseSidecar(%q)'s error %q quotes its input", in, err)
			}
		})
	}
}
