package diary

import (
	"database/sql"
	"testing"
	"time"
)

func TestNextDate(t *testing.T) {
	today := time.Date(2026, 1, 1, 0, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	for _, tc := range []struct{ latest, want string }{
		{"", "2026-01-01"}, {"2024-02-28", "2024-02-29"}, {"2030-12-31", "2031-01-01"}, {"broken", ""}, {"9999-12-31", ""},
	} {
		got, ok := nextDate(sql.NullString{String: tc.latest, Valid: tc.latest != ""}, today)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("after %q: %q, %v", tc.latest, got, ok)
		}
	}
}
