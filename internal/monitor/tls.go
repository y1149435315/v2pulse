package monitor

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

var (
	rootCAsOnce sync.Once
	rootCAsPool *x509.CertPool
)

// RootCAs returns an x509.CertPool augmented with Android and Termux CA stores.
// Pure-Go binaries built with GOOS=linux do not automatically scan Android's
// /apex/com.android.conscrypt/cacerts or /system/etc/security/cacerts directories.
func RootCAs() *x509.CertPool {
	rootCAsOnce.Do(func() {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}

		// Termux CA bundle file
		if prefix := os.Getenv("PREFIX"); prefix != "" {
			if b, err := os.ReadFile(filepath.Join(prefix, "etc", "tls", "cert.pem")); err == nil {
				pool.AppendCertsFromPEM(b)
			}
		}

		// Android system CA directories (Android 14+ Conscrypt APEX + legacy /system)
		androidCADirs := []string{
			"/apex/com.android.conscrypt/cacerts",
			"/system/etc/security/cacerts",
		}
		for _, dir := range androidCADirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				if b, err := os.ReadFile(filepath.Join(dir, ent.Name())); err == nil {
					pool.AppendCertsFromPEM(b)
				}
			}
		}

		rootCAsPool = pool
	})
	return rootCAsPool
}

// InitDefaultTLS configures http.DefaultTransport with Android-aware RootCAs.
func InitDefaultTLS() {
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		if tr.TLSClientConfig == nil {
			tr.TLSClientConfig = &tls.Config{RootCAs: RootCAs()}
		} else {
			tr.TLSClientConfig.RootCAs = RootCAs()
		}
	}
}
