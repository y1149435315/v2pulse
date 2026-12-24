package core

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"v2pulse/internal/model"
)

// Manager manages the external xray or sing-box subprocess.
type Manager struct {
	mu            sync.Mutex
	dataDir       string
	engine        string // "sing-box" | "xray" | "missing"
	binaryPath    string
	internalPort  int
	cmd           *exec.Cmd
	running       bool
	lastErr       string
	supportedTags map[string]bool
	stderrBuf     *ringBuffer
}

func NewManager(dataDir string) *Manager {
	return &Manager{
		dataDir:       dataDir,
		supportedTags: make(map[string]bool),
		stderrBuf:     newRingBuffer(4096),
	}
}

// DetectBinary locates sing-box or xray according to preference ("auto", "sing-box", "xray").
func (m *Manager) DetectBinary(preferredEngine, explicitPath string) (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if explicitPath != "" {
		if st, err := os.Stat(explicitPath); err == nil && !st.IsDir() {
			eng := preferredEngine
			if eng == "" || eng == "auto" {
				if strings.Contains(strings.ToLower(filepath.Base(explicitPath)), "xray") {
					eng = "xray"
				} else {
					eng = "sing-box"
				}
			}
			m.engine = eng
			m.binaryPath = explicitPath
			return eng, explicitPath
		}
	}

	candidates := []string{"sing-box", "xray"}
	if preferredEngine == "xray" {
		candidates = []string{"xray", "sing-box"}
	} else if preferredEngine == "sing-box" {
		candidates = []string{"sing-box", "xray"}
	}

	// Build search directories: PREFIX/bin, PATH entries, and common fallbacks.
	// Avoid os/exec.LookPath because Go's linux/arm64 LookPath invokes faccessat2(2),
	// which Android's seccomp filter terminates with SIGSYS.
	var searchDirs []string
	seenDir := make(map[string]bool)
	addDir := func(d string) {
		if d == "" || seenDir[d] {
			return
		}
		seenDir[d] = true
		searchDirs = append(searchDirs, d)
	}

	if prefix := os.Getenv("PREFIX"); prefix != "" {
		addDir(filepath.Join(prefix, "bin"))
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		addDir(d)
	}
	addDir(filepath.Join(m.dataDir, "bin"))
	addDir("/usr/local/bin")
	addDir("/usr/bin")

	for _, name := range candidates {
		for _, dir := range searchDirs {
			p := filepath.Join(dir, name)
			if isExecutableFile(p) {
				m.engine = name
				m.binaryPath = p
				return name, p
			}
		}
	}

	m.engine = "missing"
	m.binaryPath = ""
	return "missing", ""
}

func isExecutableFile(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	return st.Mode().Perm()&0o111 != 0
}

// Reload generates core config for nodes and restarts the core subprocess.
func (m *Manager) Reload(nodes []model.Node, cfg model.AppConfig) error {
	eng, bin := m.DetectBinary(cfg.CoreEngine, cfg.CoreBinaryPath)
	if eng == "missing" || bin == "" {
		m.mu.Lock()
		m.running = false
		m.lastErr = "未检测到 sing-box 或 xray 内核，请在 Termux 中执行 pkg install sing-box 或 pkg install xray"
		m.mu.Unlock()
		return fmt.Errorf("%s", m.lastErr)
	}

	port := cfg.CoreInternalPort
	if port <= 0 {
		port = 18088
	}

	var (
		configBytes []byte
		tags        []string
		err         error
	)
	if eng == "xray" {
		configBytes, tags, err = GenerateXrayConfig(nodes, port)
	} else {
		configBytes, tags, err = GenerateSingBoxConfig(nodes, port)
	}
	if err != nil {
		return fmt.Errorf("generate %s config: %w", eng, err)
	}

	if err := os.MkdirAll(m.dataDir, 0o755); err != nil {
		return err
	}
	cfgPath := filepath.Join(m.dataDir, "core-config.json")
	if err := os.WriteFile(cfgPath, configBytes, 0o600); err != nil {
		return err
	}

	m.mu.Lock()
	m.stopLocked()
	m.internalPort = port
	m.stderrBuf.Reset()

	var cmd *exec.Cmd
	if eng == "xray" {
		cmd = exec.Command(bin, "run", "-c", cfgPath)
	} else {
		cmd = exec.Command(bin, "run", "-c", cfgPath)
	}
	cmd.Stderr = m.stderrBuf
	cmd.Stdout = m.stderrBuf

	if err := cmd.Start(); err != nil {
		m.running = false
		m.lastErr = fmt.Sprintf("启动 %s 失败: %v", eng, err)
		m.mu.Unlock()
		return fmt.Errorf("%s", m.lastErr)
	}

	m.cmd = cmd
	m.running = true
	m.lastErr = ""
	m.supportedTags = make(map[string]bool, len(tags))
	for _, t := range tags {
		m.supportedTags[t] = true
	}

	// Watch process exit in background
	go func(c *exec.Cmd) {
		waitErr := c.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.cmd == c {
			m.running = false
			if waitErr != nil {
				tail := strings.TrimSpace(m.stderrBuf.String())
				if len(tail) > 240 {
					tail = tail[len(tail)-240:]
				}
				m.lastErr = fmt.Sprintf("%s 退出: %v (%s)", eng, waitErr, tail)
			}
		}
	}(cmd)
	m.mu.Unlock()

	// Wait briefly for the internal SOCKS5 port to open
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		conn, dialErr := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return nil
		}
		m.mu.Lock()
		stillRunning := m.running
		errMsg := m.lastErr
		m.mu.Unlock()
		if !stillRunning {
			return fmt.Errorf("%s", errMsg)
		}
		time.Sleep(100 * time.Millisecond)
	}

	return fmt.Errorf("%s 启动超时，端口 %d 未就绪", eng, port)
}

func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *Manager) stopLocked() {
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Kill()
		// Wait briefly to free the port
		done := make(chan struct{})
		c := m.cmd
		go func() {
			_, _ = c.Process.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(800 * time.Millisecond):
		}
	}
	m.cmd = nil
	m.running = false
}

func (m *Manager) Status() (engine, bin string, running bool, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.engine, m.binaryPath, m.running, m.lastErr
}

func (m *Manager) InternalAddr() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.internalPort
	if p <= 0 {
		p = 18088
	}
	return fmt.Sprintf("127.0.0.1:%d", p)
}

func (m *Manager) SupportsTag(tag string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.supportedTags[tag]
}

type ringBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func newRingBuffer(max int) *ringBuffer {
	return &ringBuffer{max: max}
}

func (r *ringBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.Write(p)
	if r.buf.Len() > r.max {
		b := r.buf.Bytes()
		r.buf.Reset()
		r.buf.Write(b[len(b)-r.max:])
	}
	return len(p), nil
}

func (r *ringBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

func (r *ringBuffer) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.Reset()
}
