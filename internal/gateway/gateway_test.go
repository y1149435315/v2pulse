package gateway

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// startMockMuxSocks5 simulates the internal core multiplexed SOCKS5 server:
// whatever SOCKS5 username the gateway sends, it echoes "ROUTED:<username>" back to the tunnel!
func startMockMuxSocks5(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("mock socks5 listen: %v", err)
	}
	var wg sync.WaitGroup
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func(conn net.Conn) {
				defer wg.Done()
				defer conn.Close()

				var hdr [2]byte
				if _, err := io.ReadFull(conn, hdr[:]); err != nil {
					return
				}
				methods := make([]byte, hdr[1])
				if _, err := io.ReadFull(conn, methods); err != nil {
					return
				}
				// Require username/password auth (0x02)
				_, _ = conn.Write([]byte{0x05, 0x02})

				var authHdr [2]byte
				if _, err := io.ReadFull(conn, authHdr[:]); err != nil {
					return
				}
				u := make([]byte, authHdr[1])
				if _, err := io.ReadFull(conn, u); err != nil {
					return
				}
				var pLen [1]byte
				if _, err := io.ReadFull(conn, pLen[:]); err != nil {
					return
				}
				p := make([]byte, pLen[0])
				if _, err := io.ReadFull(conn, p); err != nil {
					return
				}
				_, _ = conn.Write([]byte{0x01, 0x00})

				// Read CONNECT request
				var req [4]byte
				if _, err := io.ReadFull(conn, req[:]); err != nil {
					return
				}
				switch req[3] {
				case 0x01:
					_, _ = io.CopyN(io.Discard, conn, 6)
				case 0x03:
					var l [1]byte
					_, _ = io.ReadFull(conn, l[:])
					_, _ = io.CopyN(io.Discard, conn, int64(l[0])+2)
				case 0x04:
					_, _ = io.CopyN(io.Discard, conn, 18)
				}
				// Reply OK
				reply := []byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0}
				binary.BigEndian.PutUint16(reply[8:], 80)
				_, _ = conn.Write(reply)

				// Send back the selected upstream tag
				_, _ = io.WriteString(conn, "ROUTED:"+string(u))
			}(c)
		}
	}()

	return ln.Addr().String(), func() {
		_ = ln.Close()
		wg.Wait()
	}
}

func TestGatewayAtomicSwitchingAndCountryHint(t *testing.T) {
	mockAddr, cleanup := startMockMuxSocks5(t)
	defer cleanup()

	gw := New(func() string { return mockAddr }, func(hint string) string {
		if hint == "country:JP" {
			return "n_japan_best"
		}
		return ""
	})
	gw.SetActiveTag("n_node_a")

	if err := gw.Start("127.0.0.1:0", "127.0.0.1:0"); err != nil {
		t.Fatalf("gateway start failed: %v", err)
	}
	defer gw.Stop()

	readThroughGateway := func(user string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		conn, err := DialSOCKS5(ctx, gw.SocksAddr(), user, "v2p", "example.com:80")
		if err != nil {
			t.Fatalf("dial gateway failed: %v", err)
		}
		defer conn.Close()
		b, err := io.ReadAll(conn)
		if err != nil {
			t.Fatalf("read failed: %v", err)
		}
		return string(b)
	}

	// 1. Routes to node A
	if got := readThroughGateway(""); got != "ROUTED:n_node_a" {
		t.Fatalf("expected ROUTED:n_node_a, got %q", got)
	}

	// 2. Instant atomic switch to node B without restarting gateway
	gw.SetActiveTag("n_node_b")
	if got := readThroughGateway(""); got != "ROUTED:n_node_b" {
		t.Fatalf("expected ROUTED:n_node_b after switch, got %q", got)
	}

	// 3. Per-connection country hint override via SOCKS5 username
	if got := readThroughGateway("country:JP"); got != "ROUTED:n_japan_best" {
		t.Fatalf("expected ROUTED:n_japan_best for country hint, got %q", got)
	}
}
