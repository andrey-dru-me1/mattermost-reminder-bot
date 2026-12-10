package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseDeliveryInterval(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want time.Duration
	}{
		{name: "unset", raw: "", want: time.Minute},
		{name: "default explicit", raw: "1m", want: time.Minute},
		{name: "disabled", raw: "0", want: 0},
		{name: "seconds", raw: "30s", want: 30 * time.Second},
		{name: "with spaces", raw: " 2m ", want: 2 * time.Minute},
		{name: "invalid falls back", raw: "bogus", want: time.Minute},
		{name: "negative falls back", raw: "-5s", want: time.Minute},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DELIVERY_INTERVAL", tc.raw)
			require.Equal(t, tc.want, parseDeliveryInterval())
		})
	}
}
