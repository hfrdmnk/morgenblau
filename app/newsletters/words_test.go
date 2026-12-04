package newsletters

import (
	"regexp"
	"strings"
	"testing"
)

func TestRandomLocalPartHasThreeMemorableWords(t *testing.T) {
	pattern := regexp.MustCompile(`^[a-z]+-[a-z]+-[a-z]+$`)
	seen := make(map[string]bool)
	for range 64 {
		localPart, err := randomLocalPart()
		if err != nil {
			t.Fatal(err)
		}
		if !pattern.MatchString(localPart) || len(localPart) > 64 {
			t.Fatalf("local part %q must be three lowercase words within SMTP's 64-byte limit", localPart)
		}
		for i, word := range strings.Split(localPart, "-") {
			pool := [][]string{addressAdjectives, addressAnimals, addressPlaces}[i]
			found := false
			for _, candidate := range pool {
				found = found || candidate == word
			}
			if !found {
				t.Fatalf("%q is in the wrong word category at position %d", localPart, i)
			}
		}
		seen[localPart] = true
	}
	if len(seen) < 60 {
		t.Fatalf("only %d distinct addresses from 64 generations", len(seen))
	}
}

func TestAddressWordPoolsAreDistinctAndEmailSafe(t *testing.T) {
	pattern := regexp.MustCompile(`^[a-z]+$`)
	namespace, longest := 1, 2
	for i, pool := range [][]string{addressAdjectives, addressAnimals, addressPlaces} {
		seen := make(map[string]bool)
		maxLength := 0
		for _, word := range pool {
			if seen[word] || !pattern.MatchString(word) {
				t.Errorf("pool %d has a duplicate or unsafe word: %q", i, word)
			}
			seen[word] = true
			maxLength = max(maxLength, len(word))
		}
		if len(seen) < 256 {
			t.Errorf("pool %d has only %d distinct words", i, len(seen))
		}
		namespace *= len(seen)
		longest += maxLength
		t.Logf("pool %d: %d distinct words", i, len(seen))
	}
	if longest > 64 {
		t.Fatalf("longest local part is %d bytes, SMTP allows 64", longest)
	}
	t.Logf("%d possible addresses; longest local part is %d bytes", namespace, longest)
}
