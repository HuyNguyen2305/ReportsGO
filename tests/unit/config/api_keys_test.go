package config_test

import (
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"reportsgo/internal/config"
)

func TestLoadAPIKeys(t *testing.T) {
	a, b := strings.Repeat("ab", 32), strings.Repeat("CD", 32)
	tests := []struct {
		name, value string
		want        []string // names, when valid
		wantErr     string
	}{
		{"two callers", " dashboard:" + a + " , ops-1:" + b + ",", []string{"dashboard", "ops-1"}, ""},
		{"empty", "", nil, "API_KEYS: is required"},
		{"only commas", " , ,", nil, "API_KEYS: is required"},
		{"no hash", "dashboard", nil, "API_KEYS: entry 1 must be name:hash"},
		{"a key instead of its hash", "dashboard:s3cret-key", nil, "API_KEYS: entry 1 must be name:hash"},
		{"short hash", "x:" + a + ",dashboard:abcd", nil, "API_KEYS: entry 2 must be name:hash"},
		{"no name", ":" + a, nil, "API_KEYS: entry 1 must be name:hash"},
		{"bad name", "my dash:" + a, nil, "API_KEYS: entry 1 must be name:hash"},
		{"hash of an empty key", "x:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", nil, "API_KEYS: entry 1 was made from an empty key"},
		{"repeated name", "x:" + a + ",x:" + b, nil, "API_KEYS: entry 2 repeats"},
		{"repeated key", "x:" + a + ",y:" + strings.ToUpper(a), nil, "API_KEYS: entry 2 repeats"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := config.Load(lookupFrom(map[string]string{"DATABASE_URL": validURL, "API_KEYS": tt.value}))
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.NotContains(t, err.Error(), "s3cret-key")
				return
			}
			require.NoError(t, err)
			var names []string
			for _, n := range cfg.APIKeys {
				names = append(names, n)
			}
			require.ElementsMatch(t, tt.want, names)
			require.Equal(t, "dashboard", cfg.APIKeys[[sha256.Size]byte([]byte(strings.Repeat("\xab", 32)))])
		})
	}
}
