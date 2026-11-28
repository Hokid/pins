package store

import "testing"

func TestRoot_PrefersPinsHomeThenXDGStateThenHome(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"PINS_HOME wins", map[string]string{"PINS_HOME": "/p", "XDG_STATE_HOME": "/x", "HOME": "/h"}, "/p"},
		{"XDG_STATE_HOME next", map[string]string{"XDG_STATE_HOME": "/x", "HOME": "/h"}, "/x/pins"},
		{"HOME fallback", map[string]string{"HOME": "/h"}, "/h/.local/state/pins"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Root(func(k string) string { return tt.env[k] })
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("Root() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRoot_FailsWithoutAnyHome(t *testing.T) {
	if _, err := Root(func(string) string { return "" }); err == nil {
		t.Error("Root() succeeded with no PINS_HOME, XDG_STATE_HOME or HOME")
	}
}
