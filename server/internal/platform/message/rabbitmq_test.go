package message

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

// A deliberately silent TCP peer exercises cancellation during the AMQP
// handshake. It is a transport test, not a live RabbitMQ integration result.
func TestConnectCancellationClosesSilentHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	peerClosed := make(chan struct{})
	go func() {
		defer close(peerClosed)
		peer, err := listener.Accept()
		if err != nil {
			return
		}
		defer peer.Close()
		_, _ = io.Copy(io.Discard, peer)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	broker, err := Connect(ctx, "amqp://transport-test:transport-test@"+listener.Addr().String()+"/")
	if broker != nil {
		broker.Close()
		t.Fatal("silent peer unexpectedly completed AMQP handshake")
	}
	if err == nil {
		t.Fatal("silent handshake accepted")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("AMQP handshake ignored context deadline")
	}
	select {
	case <-peerClosed:
	case <-time.After(time.Second):
		t.Fatal("cancelled handshake leaked a TCP connection")
	}
}

func TestConnectRejectsUnsupportedProtocol(t *testing.T) {
	if _, err := Connect(context.Background(), "https://example.test"); err == nil {
		t.Fatal("non-AMQP broker URL accepted")
	}
}
