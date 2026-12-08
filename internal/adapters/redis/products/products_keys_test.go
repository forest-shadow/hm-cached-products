package products

import (
	"reflect"
	"testing"
)

func TestInvalidationKeysCoverEveryReadableEntry(t *testing.T) {
	keys, err := newProductKeys("study")
	if err != nil {
		t.Fatalf("newProductKeys() error = %v", err)
	}
	want := []string{
		"study:product:v2:3",
		"study:product-stats:v1:3:1h",
		"study:product-stats:v1:3:24h",
		"study:product-stats:v1:3:7d",
		"study:product-stats:v1:3:30d",
		"study:product-stats:v1:3:all",
	}
	if got := keys.invalidationKeys(3); !reflect.DeepEqual(got, want) {
		t.Errorf("invalidationKeys(3) = %v, want %v", got, want)
	}
	for _, window := range []string{"1h", "24h", "7d", "30d", "all"} {
		if !validStatsWindow(window) {
			t.Errorf("window %q is invalid", window)
		}
	}
	if validStatsWindow("invalid") {
		t.Error("unexpectedly accepted unsupported stats window")
	}
}
