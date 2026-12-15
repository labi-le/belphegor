package security_test

import (
	"crypto/tls"
	"errors"
	"net"
	"testing"

	"github.com/labi-le/belphegor/internal/security"
	"github.com/rs/zerolog"
)

type handshakeResult struct {
	state tls.ConnectionState
	err   error
}

func TestMakeTLSConfigNegotiatesHybridKeyExchange(t *testing.T) {
	t.Parallel()

	clientConfig := makeTLSConfig(t)
	serverConfig := makeTLSConfig(t)

	clientState, serverState := handshake(t, clientConfig, serverConfig)
	if got := clientState.CurveID; got != tls.X25519MLKEM768 {
		t.Errorf("client negotiated curve = %v, want %v", got, tls.X25519MLKEM768)
	}
	if got := serverState.CurveID; got != tls.X25519MLKEM768 {
		t.Errorf("server negotiated curve = %v, want %v", got, tls.X25519MLKEM768)
	}
}

func TestMakeTLSConfigEmptySecretHandshake(t *testing.T) {
	t.Parallel()

	clientConfig := makeTLSConfigForSecret(t, "")
	serverConfig := makeTLSConfigForSecret(t, "")

	clientState, serverState := handshake(t, clientConfig, serverConfig)
	assertNegotiatedCurve(t, clientState, serverState, tls.X25519MLKEM768)
}

func TestMakeTLSConfigBackwardCompatibleKeyExchange(t *testing.T) {
	t.Parallel()

	for _, curve := range []tls.CurveID{
		tls.X25519,
		tls.CurveP256,
		tls.CurveP384,
		tls.CurveP521,
	} {
		t.Run(curve.String()+"/legacy_client", func(t *testing.T) {
			t.Parallel()

			defaultConfig := makeTLSConfig(t)
			legacyConfig := makeTLSConfig(t)
			legacyConfig.CurvePreferences = []tls.CurveID{curve}

			clientState, serverState := handshake(t, legacyConfig, defaultConfig)
			assertNegotiatedCurve(t, clientState, serverState, curve)
		})

		t.Run(curve.String()+"/legacy_server", func(t *testing.T) {
			t.Parallel()

			defaultConfig := makeTLSConfig(t)
			legacyConfig := makeTLSConfig(t)
			legacyConfig.CurvePreferences = []tls.CurveID{curve}

			clientState, serverState := handshake(t, defaultConfig, legacyConfig)
			assertNegotiatedCurve(t, clientState, serverState, curve)
		})
	}
}

func TestMakeTLSConfigRejectsMismatchedSecret(t *testing.T) {
	t.Parallel()

	t.Run("client", func(t *testing.T) {
		t.Parallel()

		clientRes, serverRes := handshakeResultPair(t, makeTLSConfig(t), makeTLSConfigForSecret(t, "other-secret"))
		if !errors.Is(clientRes.err, security.ErrSecretMismatch) {
			t.Errorf("client handshake error = %v, want %v", clientRes.err, security.ErrSecretMismatch)
		}
		if serverRes.err == nil {
			t.Error("server handshake unexpectedly succeeded")
		}
	})

	t.Run("server", func(t *testing.T) {
		t.Parallel()

		clientConfig := makeTLSConfigForSecret(t, "other-secret")
		clientConfig.VerifyPeerCertificate = nil

		_, serverRes := handshakeResultPair(t, clientConfig, makeTLSConfig(t))
		if !errors.Is(serverRes.err, security.ErrSecretMismatch) {
			t.Errorf("server handshake error = %v, want %v", serverRes.err, security.ErrSecretMismatch)
		}
	})
}

func makeTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	return makeTLSConfigForSecret(t, "test-secret")
}

func makeTLSConfigForSecret(t *testing.T, secret string) *tls.Config {
	t.Helper()

	config, err := security.MakeTLSConfig(secret, zerolog.Nop())
	if err != nil {
		t.Fatalf("MakeTLSConfig() error = %v", err)
	}
	return config
}

func handshake(t *testing.T, clientConfig, serverConfig *tls.Config) (tls.ConnectionState, tls.ConnectionState) {
	t.Helper()

	clientRes, serverRes := handshakeResultPair(t, clientConfig, serverConfig)
	if clientRes.err != nil {
		t.Fatalf("client handshake error = %v", clientRes.err)
	}
	if serverRes.err != nil {
		t.Fatalf("server handshake error = %v", serverRes.err)
	}

	return clientRes.state, serverRes.state
}

func handshakeResultPair(t *testing.T, clientConfig, serverConfig *tls.Config) (handshakeResult, handshakeResult) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() error = %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	serverCh := make(chan handshakeResult, 1)
	go func() {
		rawServer, acceptErr := ln.Accept()
		if acceptErr != nil {
			serverCh <- handshakeResult{err: acceptErr}
			return
		}
		server := tls.Server(rawServer, serverConfig)
		handshakeErr := server.Handshake()
		state := server.ConnectionState()
		_ = rawServer.Close()
		serverCh <- handshakeResult{state: state, err: handshakeErr}
	}()

	rawClient, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("net.Dial() error = %v", err)
	}
	t.Cleanup(func() { _ = rawClient.Close() })

	client := tls.Client(rawClient, clientConfig)
	clientErr := client.Handshake()
	if clientErr != nil {
		_ = rawClient.Close()
	}
	clientRes := handshakeResult{state: client.ConnectionState(), err: clientErr}
	serverRes := <-serverCh

	return clientRes, serverRes
}

func assertNegotiatedCurve(t *testing.T, clientState, serverState tls.ConnectionState, want tls.CurveID) {
	t.Helper()

	if got := clientState.CurveID; got != want {
		t.Errorf("client negotiated curve = %v, want %v", got, want)
	}
	if got := serverState.CurveID; got != want {
		t.Errorf("server negotiated curve = %v, want %v", got, want)
	}
}
