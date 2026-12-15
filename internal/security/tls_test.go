package security_test

import (
	"crypto/tls"
	"testing"

	"github.com/labi-le/belphegor/internal/security"
	"github.com/rs/zerolog"
)

func TestMakeTLSConfigCurvePreferences(t *testing.T) {
	t.Parallel()

	for _, secret := range []string{"", "test-secret"} {
		t.Run(secretName(secret), func(t *testing.T) {
			t.Parallel()

			config, err := security.MakeTLSConfig(secret, zerolog.Nop())
			if err != nil {
				t.Fatalf("MakeTLSConfig() error = %v", err)
			}

			want := []tls.CurveID{
				tls.X25519MLKEM768,
				tls.X25519,
				tls.CurveP256,
			}
			if len(config.CurvePreferences) != len(want) {
				t.Fatalf("CurvePreferences length = %d, want %d", len(config.CurvePreferences), len(want))
			}
			for i := range want {
				if config.CurvePreferences[i] != want[i] {
					t.Errorf("CurvePreferences[%d] = %v, want %v", i, config.CurvePreferences[i], want[i])
				}
			}
		})
	}
}

func secretName(secret string) string {
	if secret == "" {
		return "empty_secret"
	}
	return "shared_secret"
}
