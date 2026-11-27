package resourcekit

import "fmt"

// UniqueMatch is the re-home rule for surfaces keyed by a natural key: the
// one listed object the key matches, nil when none does, and an error when
// several do. Guessing between two candidates would point state at the wrong
// object, so an ambiguous key stops the refresh instead.
func UniqueMatch[S any](objects []S, key string, match func(*S) bool) (*S, error) {
	var found *S
	for i := range objects {
		if !match(&objects[i]) {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("more than one object matches %s, so the provider "+
				"cannot tell which one this resource was; re-import it by its new id", key)
		}
		found = &objects[i]
	}
	return found, nil
}
