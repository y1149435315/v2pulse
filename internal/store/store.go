package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"v2pulse/internal/model"
)

// PersistedState holds everything saved to disk between restarts.
type PersistedState struct {
	Config        model.AppConfig            `json:"config"`
	Subscriptions []model.Subscription       `json:"subscriptions"`
	Nodes         []model.Node               `json:"nodes"`
	ActiveNodeID  string                     `json:"activeNodeId"`
	QualityCache  map[string]model.IPQuality `json:"qualityCache,omitempty"` // keyed by exit IP
}

type Store struct {
	mu      sync.Mutex
	dataDir string
}

func New(dataDir string) *Store {
	return &Store{dataDir: dataDir}
}

func (s *Store) StatePath() string {
	return filepath.Join(s.dataDir, "state.json")
}

func (s *Store) Load() (PersistedState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	def := PersistedState{
		Config:       model.DefaultConfig(),
		QualityCache: make(map[string]model.IPQuality),
	}

	b, err := os.ReadFile(s.StatePath())
	if err != nil {
		if os.IsNotExist(err) {
			return def, nil
		}
		return def, err
	}

	var st PersistedState
	if err := json.Unmarshal(b, &st); err != nil {
		return def, err
	}
	if st.QualityCache == nil {
		st.QualityCache = make(map[string]model.IPQuality)
	}
	// Backfill any missing defaults on upgraded configs
	d := model.DefaultConfig()
	if st.Config.WebAddr == "" {
		st.Config.WebAddr = d.WebAddr
	}
	if st.Config.SocksAddr == "" {
		st.Config.SocksAddr = d.SocksAddr
	}
	if st.Config.HTTPAddr == "" {
		st.Config.HTTPAddr = d.HTTPAddr
	}
	if st.Config.CoreInternalPort == 0 {
		st.Config.CoreInternalPort = d.CoreInternalPort
	}
	if st.Config.LatencyTestURL == "" {
		st.Config.LatencyTestURL = d.LatencyTestURL
	}
	if st.Config.LatencyIntervalSec <= 0 {
		st.Config.LatencyIntervalSec = d.LatencyIntervalSec
	}
	if st.Config.LatencyTimeoutMs <= 0 {
		st.Config.LatencyTimeoutMs = d.LatencyTimeoutMs
	}
	if st.Config.LatencyConcurrency <= 0 {
		st.Config.LatencyConcurrency = d.LatencyConcurrency
	}
	if st.Config.QualityCacheHours <= 0 {
		st.Config.QualityCacheHours = d.QualityCacheHours
	}
	if st.Config.QualityConcurrency <= 0 {
		st.Config.QualityConcurrency = d.QualityConcurrency
	}
	if st.Config.Policy.Mode == "" {
		st.Config.Policy.Mode = "manual"
	}
	if st.Config.Policy.Strategy == "" {
		st.Config.Policy.Strategy = "composite"
	}
	return st, nil
}

// Save writes state atomically via temp file + rename.
func (s *Store) Save(st PersistedState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.StatePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.StatePath())
}
