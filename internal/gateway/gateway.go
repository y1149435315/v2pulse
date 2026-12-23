package gateway

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"v2pulse/internal/core"
)

// TagResolver resolves a requested routing hint (e.g. "country:JP") to a core outbound tag.
type TagResolver func(hint string) string

// Gateway exposes fixed local SOCKS5 and HTTP proxy ports and dynamically routes
// traffic to the currently active upstream node with zero restart downtime.
type Gateway struct {
	mu           sync.Mutex
	socksLn      net.Listener
	httpLn       net.Listener
	socksAddr    string
	httpAddr     string
	upstreamFn   func() string // returns internal core SOCKS5 addr e.g. "127.0.0.1:10818"
	activeTag    atomic.Value  // string
	tagResolver  TagResolver
	closed       atomic.Bool
	activeConns  atomic.Int64
	totalConns   atomic.Int64
	bytesUp      atomic.Int64
	bytesDown    atomic.Int64
}

func New(upstreamAddrFn func() string, resolver TagResolver) *Gateway {
	g := &Gateway{
		upstreamFn:  upstreamAddrFn,
		tagResolver: resolver,
	}
	g.activeTag.Store("direct")
	return g
}

func (g *Gateway) SetActiveTag(tag string) {
	if strings.TrimSpace(tag) == "" {
		tag = "direct"
	}
	g.activeTag.Store(tag)
}

func (g *Gateway) ActiveTag() string {
	if v := g.activeTag.Load(); v != nil {
		return v.(string)
	}
	return "direct"
}

func (g *Gateway) Stats() (activeConns, totalConns, up, down int64) {
	return g.activeConns.Load(), g.totalConns.Load(), g.bytesUp.Load(), g.bytesDown.Load()
}

func (g *Gateway) Start(socksAddr, httpAddr string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.closed.Store(false)

	if socksAddr != "" {
		ln, err := net.Listen("tcp", socksAddr)
		if err != nil {
			return fmt.Errorf("listen socks5 %s: %w", socksAddr, err)
		}
		g.socksLn = ln
		g.socksAddr = ln.Addr().String()
		go g.serveSocks5(ln)
	}

	if httpAddr != "" {
		ln, err := net.Listen("tcp", httpAddr)
		if err != nil {
			if g.socksLn != nil {
				_ = g.socksLn.Close()
			}
			return fmt.Errorf("listen http proxy %s: %w", httpAddr, err)
		}
		g.httpLn = ln
		g.httpAddr = ln.Addr().String()
		go g.serveHTTP(ln)
	}

	return nil
}

func (g *Gateway) Stop() {
	g.closed.Store(true)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.socksLn != nil {
		_ = g.socksLn.Close()
		g.socksLn = nil
	}
	if g.httpLn != nil {
		_ = g.httpLn.Close()
		g.httpLn = nil
	}
}

func (g *Gateway) SocksAddr() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.socksAddr
}

func (g *Gateway) HTTPAddr() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.httpAddr
}

func (g *Gateway) resolveTag(hint string) string {
	if hint != "" && g.tagResolver != nil {
		if resolved := g.tagResolver(hint); resolved != "" {
			return resolved
		}
	}
	return g.ActiveTag()
}

func (g *Gateway) dialUpstream(ctx context.Context, targetAddr, routingHint string) (net.Conn, error) {
	upstream := g.upstreamFn()
	if upstream == "" {
		return nil, fmt.Errorf("proxy core not running")
	}
	tag := g.resolveTag(routingHint)
	return DialSOCKS5(ctx, upstream, tag, core.InternalAuthPass, targetAddr)
}

func (g *Gateway) serveSocks5(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if g.closed.Load() {
				return
			}
			continue
		}
		go g.handleSocks5Conn(conn)
	}
}

func (g *Gateway) handleSocks5Conn(client net.Conn) {
	defer client.Close()
	g.activeConns.Add(1)
	g.totalConns.Add(1)
	defer g.activeConns.Add(-1)

	_ = client.SetDeadline(time.Now().Add(15 * time.Second))

	// Read version & methods
	var hdr [2]byte
	if _, err := io.ReadFull(client, hdr[:]); err != nil || hdr[0] != 0x05 {
		return
	}
	methods := make([]byte, int(hdr[1]))
	if _, err := io.ReadFull(client, methods); err != nil {
		return
	}

	// Accept username/password if offered (for optional per-connection country/node hint), else no-auth
	useUserPass := false
	useNoAuth := false
	for _, m := range methods {
		if m == 0x02 {
			useUserPass = true
		}
		if m == 0x00 {
			useNoAuth = true
		}
	}

	var routingHint string
	if useUserPass {
		_, _ = client.Write([]byte{0x05, 0x02})
		var ver [2]byte
		if _, err := io.ReadFull(client, ver[:]); err != nil || ver[0] != 0x01 {
			return
		}
		uBytes := make([]byte, int(ver[1]))
		if _, err := io.ReadFull(client, uBytes); err != nil {
			return
		}
		var pLen [1]byte
		if _, err := io.ReadFull(client, pLen[:]); err != nil {
			return
		}
		pBytes := make([]byte, int(pLen[0]))
		if _, err := io.ReadFull(client, pBytes); err != nil {
			return
		}
		routingHint = string(uBytes)
		_, _ = client.Write([]byte{0x01, 0x00})
	} else if useNoAuth {
		_, _ = client.Write([]byte{0x05, 0x00})
	} else {
		_, _ = client.Write([]byte{0x05, 0xFF})
		return
	}

	// Read request header: VER CMD RSV ATYP
	var req [4]byte
	if _, err := io.ReadFull(client, req[:]); err != nil || req[0] != 0x05 {
		return
	}
	if req[1] != 0x01 { // Only CONNECT supported on TCP gateway
		_, _ = client.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	var host string
	switch req[3] {
	case 0x01: // IPv4
		var ip [4]byte
		if _, err := io.ReadFull(client, ip[:]); err != nil {
			return
		}
		host = net.IP(ip[:]).String()
	case 0x03: // Domain
		var l [1]byte
		if _, err := io.ReadFull(client, l[:]); err != nil {
			return
		}
		d := make([]byte, int(l[0]))
		if _, err := io.ReadFull(client, d); err != nil {
			return
		}
		host = string(d)
	case 0x04: // IPv6
		var ip [16]byte
		if _, err := io.ReadFull(client, ip[:]); err != nil {
			return
		}
		host = net.IP(ip[:]).String()
	default:
		_, _ = client.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	var portBuf [2]byte
	if _, err := io.ReadFull(client, portBuf[:]); err != nil {
		return
	}
	port := int(binary.BigEndian.Uint16(portBuf[:]))
	targetAddr := net.JoinHostPort(host, strconv.Itoa(port))

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	remote, err := g.dialUpstream(ctx, targetAddr, routingHint)
	cancel()
	if err != nil {
		_, _ = client.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer remote.Close()

	// Reply success
	_, _ = client.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	_ = client.SetDeadline(time.Time{})

	g.pipe(client, remote)
}

func (g *Gateway) serveHTTP(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if g.closed.Load() {
				return
			}
			continue
		}
		go g.handleHTTPConn(conn)
	}
}

func (g *Gateway) handleHTTPConn(client net.Conn) {
	defer client.Close()
	g.activeConns.Add(1)
	g.totalConns.Add(1)
	defer g.activeConns.Add(-1)

	br := bufio.NewReader(client)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}

	if req.Method == http.MethodConnect {
		target := req.Host
		if !strings.Contains(target, ":") {
			target = net.JoinHostPort(target, "443")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		remote, dialErr := g.dialUpstream(ctx, target, "")
		cancel()
		if dialErr != nil {
			_, _ = io.WriteString(client, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
			return
		}
		defer remote.Close()

		_, _ = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
		g.pipeReader(client, br, remote)
		return
	}

	// Plain HTTP proxy request
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	if !strings.Contains(host, ":") {
		host = net.JoinHostPort(host, "80")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	remote, dialErr := g.dialUpstream(ctx, host, "")
	cancel()
	if dialErr != nil {
		_, _ = io.WriteString(client, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
		return
	}
	defer remote.Close()

	req.RequestURI = ""
	req.Header.Del("Proxy-Connection")
	req.Header.Del("Proxy-Authorization")
	if err := req.Write(remote); err != nil {
		return
	}
	g.pipeReader(client, br, remote)
}

func (g *Gateway) pipe(client, remote net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		n, _ := io.Copy(remote, client)
		g.bytesUp.Add(n)
		if tc, ok := remote.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		n, _ := io.Copy(client, remote)
		g.bytesDown.Add(n)
		if tc, ok := client.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()
}

func (g *Gateway) pipeReader(client net.Conn, clientReader *bufio.Reader, remote net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		n, _ := io.Copy(remote, clientReader)
		g.bytesUp.Add(n)
		if tc, ok := remote.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		n, _ := io.Copy(client, remote)
		g.bytesDown.Add(n)
		if tc, ok := client.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()
}
