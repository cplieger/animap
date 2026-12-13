package mapread

import "errors"

// refusals are the errors that judge the release or its document, in
// Refusal's order.
var refusals = []error{ErrProvenance, ErrRedirect, ErrRelease, ErrChecksum, ErrVersion, ErrTooLarge, ErrNotDocument, ErrInvalid}

// Refusal returns the sentinel err refuses its release with, or nil when err
// says nothing about the release: a *StatusError alone, a failed or cut
// transfer, a truncated body, a canceled call. An err matching several
// returns the first of ErrProvenance, ErrRedirect, ErrRelease, ErrChecksum,
// ErrVersion, ErrTooLarge, ErrNotDocument and ErrInvalid.
func Refusal(err error) error {
	for _, s := range refusals {
		if errors.Is(err, s) {
			return s
		}
	}
	return nil
}
