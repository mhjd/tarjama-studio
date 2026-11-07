package main

import "testing"

func TestQualificationWorkerRequiresIsolatedDatabase(t *testing.T) {
	valid := "test_0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		mode, database, schema string
		want                   bool
	}{
		{"test", "qualification", valid, true},
		{"production", "qualification", valid, false},
		{"test", "production", valid, false},
		{"test", "qualification", "public", false},
		{"test", "qualification", valid + "0", false},
		{"test", "qualification", "test_0123456789abcdef0123456789abcdeg", false},
	} {
		if got := validQualificationDatabase(tc.mode, tc.database, tc.schema); got != tc.want {
			t.Errorf("validQualificationDatabase(%q, %q, %q) = %v", tc.mode, tc.database, tc.schema, got)
		}
	}
}
