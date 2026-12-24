package main

import (
	"io"
	"strings"
	"testing"
)

func TestConfirmLastGoodRequiresExplicitAnswer(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"", "\n", "n\n", "y", "y\n", "Y\n"} {
		want := input == "y\n" || input == "Y\n"
		if confirmLastGood(strings.NewReader(input), io.Discard, "example") != want {
			t.Errorf("unexpected result for %q", input)
		}
	}
}
