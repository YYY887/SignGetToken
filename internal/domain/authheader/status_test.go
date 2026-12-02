package authheader

import "testing"

func TestBearer(t *testing.T) {
	for _, values := range [][]string{nil, {"Bearer"}, {"Basic value"}, {"Bearer first", "Bearer second"}, {"Bearer one two"}} {
		if _, _, ok := Bearer(values); ok {
			t.Fatalf("ambiguous header accepted: %v", values)
		}
	}
	authorization, token, ok := Bearer([]string{"bearer test-only"})
	if !ok || authorization != "bearer test-only" || token != "test-only" {
		t.Fatal("valid bearer was not extracted")
	}
}

func TestInspect(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   Status
	}{
		{name: "missing"},
		{name: "empty", values: []string{"  \t"}, want: Status{Present: true}},
		{
			name:   "bearer with value",
			values: []string{"bEaReR  local-demo-value"},
			want:   Status{Present: true, Scheme: "Bearer", ValuePresent: true},
		},
		{
			name:   "bearer without value",
			values: []string{"Bearer"},
			want:   Status{Present: true, Scheme: "Bearer"},
		},
		{
			name:   "unknown scheme",
			values: []string{"private-string example-value"},
			want:   Status{Present: true, Scheme: "other", ValuePresent: true},
		},
		{
			name:   "duplicate",
			values: []string{"Bearer test-one", "Bearer test-two"},
			want:   Status{Present: true, Multiple: true},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Inspect(test.values); got != test.want {
				t.Fatalf("Inspect() = %+v, want %+v", got, test.want)
			}
		})
	}
}
