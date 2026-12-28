package main

import (
	"strings"
	"testing"
)

func TestInvalidArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"reset"}, {"down", "all"}, {"up", "down"}} {
		if err := run(args); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("run(%q) = %v, want usage error", args, err)
		}
	}
}
