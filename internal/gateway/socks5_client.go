package gateway

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

// DialSOCKS5 connects to targetAddr through a SOCKS5 proxy at proxyAddr,
// optionally authenticating with RFC 1929 username/password.
func DialSOCKS5(ctx context.Context, proxyAddr, username, password, targetAddr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("dial socks5 proxy %s: %w", proxyAddr, err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	}

	if err := socks5Handshake(conn, username, password, targetAddr); err != nil {
		_ = conn.Close()
		return nil, err
	}

	// Clear handshake deadline once tunnel is established
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func socks5Handshake(conn net.Conn, username, password, targetAddr string) error {
	// 1. Greeting
	var methods []byte
	if username != "" {
		methods = []byte{0x02, 0x00} // Username/Password preferred, fallback NoAuth
	} else {
		methods = []byte{0x00}
	}
	req := append([]byte{0x05, byte(len(methods))}, methods...)
	if _, err := conn.Write(req); err != nil {
		return fmt.Errorf("socks5 greeting write: %w", err)
	}

	var resp [2]byte
	if _, err := io.ReadFull(conn, resp[:]); err != nil {
		return fmt.Errorf("socks5 greeting read: %w", err)
	}
	if resp[0] != 0x05 {
		return fmt.Errorf("socks5 bad version: %d", resp[0])
	}

	// 2. Auth if required
	switch resp[1] {
	case 0x00:
		// No authentication
	case 0x02:
		if len(username) > 255 || len(password) > 255 {
			return fmt.Errorf("socks5 credentials too long")
		}
		authBuf := make([]byte, 0, 3+len(username)+len(password))
		authBuf = append(authBuf, 0x01, byte(len(username)))
		authBuf = append(authBuf, username...)
		authBuf = append(authBuf, byte(len(password)))
		authBuf = append(authBuf, password...)
		if _, err := conn.Write(authBuf); err != nil {
			return fmt.Errorf("socks5 auth write: %w", err)
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil {
			return fmt.Errorf("socks5 auth read: %w", err)
		}
		if authResp[1] != 0x00 {
			return fmt.Errorf("socks5 auth rejected (code %d)", authResp[1])
		}
	default:
		return fmt.Errorf("socks5 unsupported auth method: %d", resp[1])
	}

	// 3. CONNECT request
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return fmt.Errorf("socks5 invalid target %q: %w", targetAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return fmt.Errorf("socks5 invalid port: %s", portStr)
	}

	connectReq := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			connectReq = append(connectReq, 0x01)
			connectReq = append(connectReq, ip4...)
		} else {
			connectReq = append(connectReq, 0x04)
			connectReq = append(connectReq, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return fmt.Errorf("socks5 domain too long")
		}
		connectReq = append(connectReq, 0x03, byte(len(host)))
		connectReq = append(connectReq, host...)
	}
	var portBytes [2]byte
	binary.BigEndian.PutUint16(portBytes[:], uint16(port))
	connectReq = append(connectReq, portBytes[:]...)

	if _, err := conn.Write(connectReq); err != nil {
		return fmt.Errorf("socks5 connect write: %w", err)
	}

	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return fmt.Errorf("socks5 connect read: %w", err)
	}
	if hdr[0] != 0x05 {
		return fmt.Errorf("socks5 bad reply version: %d", hdr[0])
	}
	if hdr[1] != 0x00 {
		return fmt.Errorf("socks5 connect failed (reply code %d)", hdr[1])
	}

	// Consume BND.ADDR + BND.PORT
	var skipLen int
	switch hdr[3] {
	case 0x01:
		skipLen = 4 + 2
	case 0x04:
		skipLen = 16 + 2
	case 0x03:
		var dLen [1]byte
		if _, err := io.ReadFull(conn, dLen[:]); err != nil {
			return err
		}
		skipLen = int(dLen[0]) + 2
	default:
		return fmt.Errorf("socks5 unknown address type %d", hdr[3])
	}
	if _, err := io.CopyN(io.Discard, conn, int64(skipLen)); err != nil {
		return err
	}
	return nil
}
