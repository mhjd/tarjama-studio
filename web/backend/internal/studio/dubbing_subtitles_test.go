package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestDubbingASSUsesWebS1WithoutMutatingSegments(t *testing.T) {
	rows := []Segment{
		{ID: "one", Start: 1200, End: 3200, Arabic: "نص", French: "La température"},
		{ID: "two", Start: 3200, End: 5200, Arabic: "نص", French: "augmente."},
	}
	before, _ := json.Marshal(rows)
	ass, err := DubbingASS(context.Background(), rows, 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ass, "La température augmente.") || !strings.Contains(ass, "0:00:01.20") || !strings.Contains(ass, "0:00:05.20") {
		t.Fatal("S1 output lost the merged text or aligned boundaries")
	}
	after, _ := json.Marshal(rows)
	if string(before) != string(after) {
		t.Fatal("input was modified")
	}
	rows[1].French = ""
	if _, err := DubbingASS(context.Background(), rows, 640, 360); err == nil {
		t.Fatal("incomplete translation accepted")
	}
}
