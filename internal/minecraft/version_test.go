package minecraft

import "testing"

// covers the version predicates Fabric mods actually use
func TestSatisfies(t *testing.T) {
	t.Parallel()

	tests := []struct {
		predicate string
		version   string
		want      bool
	}{
		{"*", "26.3", true},
		{"", "26.3", true},
		{"1.21.x", "1.21.1", true},
		{"1.21.x", "1.22", false},
		{"~1.21.1", "1.21.4", true},
		{"~1.21.1", "1.22", false},
		{">=1.20 <1.22", "1.21.1", true},
		{">=1.20 <1.22", "1.22", false},
		{"1.20", "1.20.4", true},
		{"1.20", "1.21", false},
		{"26.3", "26.3", true},
		{"26.3", "26.3.1", true},
		{"26.3", "26.4", false},
		{"1.21.1", "1.21.2", false},
		{"^0.16", "0.20.1", true},
		{"^1.2.3", "2.0", false},
		{">=21", "25", true},
		{">=25", "21", false},
		{"~0.20.1", "0.20.5", true},
	}
	for _, tt := range tests {
		if got := satisfies(tt.predicate, tt.version); got != tt.want {
			t.Errorf("satisfies(%q, %q) = %v, want %v", tt.predicate, tt.version, got, tt.want)
		}
	}
}
