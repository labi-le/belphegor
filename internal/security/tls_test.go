package security_test

import (
	"crypto/tls"
	"net"
	"testing"

	"github.com/labi-le/belphegor/internal/security"
	"github.com/rs/zerolog"
)

func TestMakeTLSConfigNegotiatesHybridKeyExchange(t *testing.T) {
	t.Parallel()

	clientConfig, err := security.MakeTLSConfig("test-secret", zerolog.Nop())
	if err != nil {
		t.Fatalf("MakeTLSConfig(client) error = %v", err)
	}
	serverConfig, err := security.MakeTLSConfig("test-secret", zerolog.Nop())
	if err != nil {
		t.Fatalf("MakeTLSConfig(server) error = %v", err)
	}

	rawClient, rawServer := net.Pipe()
	client := tls.Client(rawClient, clientConfig)
	server := tls.Server(rawServer, serverConfig)
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Close()
	})

	errs := make(chan error, 2)
	go func() { errs <- client.Handshake() }()
	go func() { errs <- server.Handshake() }()

	for range 2 {
		if handshakeErr := <-errs; handshakeErr != nil {
			t.Fatalf("handshake error = %v", handshakeErr)
		}
	}

	if got := client.ConnectionState().CurveID; got != tls.X25519MLKEM768 {
		t.Errorf("client negotiated curve = %v, want %v", got, tls.X25519MLKEM768)
	}
	if got := server.ConnectionState().CurveID; got != tls.X25519MLKEM768 {
		t.Errorf("server negotiated curve = %v, want %v", got, tls.X25519MLKEM768)
	}
}
