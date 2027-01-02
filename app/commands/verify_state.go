package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type runState struct {
	App              string            `json:"app"`
	Slug             string            `json:"slug"`
	Dir              string            `json:"dir"`
	Status           string            `json:"status"`
	BaseURL          string            `json:"base_url"`
	HTTPPort         int               `json:"http_port"`
	Database         string            `json:"database"`
	NewsletterDomain string            `json:"newsletter_domain"`
	LoggedIn         bool              `json:"logged_in"`
	PDS              *runPDS           `json:"pds"`
	Fixtures         *runFixtures      `json:"fixtures"`
	Foreign          *foreignReader    `json:"foreign,omitempty"`
	Publication      *runPublication   `json:"publication,omitempty"`
	LastPage         string            `json:"last_page,omitempty"`
	Ports            []int             `json:"ports"`
	Pids             map[string]int    `json:"pids"`
	PidStarts        map[string]string `json:"pid_starts"`
	Services         map[string]string `json:"services"`
	StartupPid       int               `json:"startup_pid,omitzero"`
	StartupStart     string            `json:"startup_start,omitempty"`
	StartedAt        string            `json:"started_at"`
	StartedEpoch     int64             `json:"started_epoch"`
}

type runPDS struct {
	URL    string `json:"url"`
	PLCURL string `json:"plc_url"`
	Handle string `json:"handle,omitempty"`
	DID    string `json:"did,omitempty"`
}

type runFixtures struct {
	URL      string `json:"url"`
	DecoyURL string `json:"decoy_url"`
}

type foreignReader struct {
	DID     string `json:"did"`
	Address string `json:"address"`
}

type runPublication struct {
	Handle string `json:"handle"`
	DID    string `json:"did"`
	URI    string `json:"uri"`
	URL    string `json:"url"`
}

type runPorts struct {
	HTTP, PLC, PDS, Fixtures, Decoy int
}

func loopback(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port)
}

func newState(slug, dir string, ports runPorts, dev bool, now time.Time) runState {
	state := runState{
		App:              "app",
		Slug:             slug,
		Dir:              dir,
		Status:           "starting",
		BaseURL:          loopback(ports.HTTP),
		HTTPPort:         ports.HTTP,
		Database:         databaseName(dir, slug),
		NewsletterDomain: newsletterDomain,
		Ports:            []int{ports.HTTP},
		Pids:             map[string]int{},
		PidStarts:        map[string]string{},
		Services:         map[string]string{},
		StartedAt:        now.UTC().Format(time.RFC3339),
		StartedEpoch:     now.Unix(),
	}
	if dev {
		state.PDS = &runPDS{URL: "http://localhost:" + strconv.Itoa(ports.PDS), PLCURL: "http://localhost:" + strconv.Itoa(ports.PLC)}
		state.Fixtures = &runFixtures{URL: loopback(ports.Fixtures), DecoyURL: loopback(ports.Decoy)}
		state.Ports = append(state.Ports, ports.PLC, ports.PDS, ports.Fixtures, ports.Decoy)
	}
	return state
}

func runHandle(slug string) string {
	name := "verify-" + slug[:min(len(slug), 11)]
	return strings.TrimRight(name, "-") + ".test"
}

func databaseName(dir, slug string) string {
	sum := sha256.Sum256([]byte(dir))
	name := "verify_" + hex.EncodeToString(sum[:4]) + "_" + strings.ReplaceAll(slug, "-", "_")
	return strings.TrimRight(name[:min(len(name), 63)], "_")
}

func (s *runState) runDir() string {
	return filepath.Join(s.Dir, "run")
}

func (s *runState) runFile(name string) string {
	return filepath.Join(s.Dir, "run", name)
}

func loadState(dir string) (*runState, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "run", "state.json"))
	if err != nil {
		return nil, err
	}
	var state runState
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, fmt.Errorf("read %s/run/state.json: %w", dir, err)
	}
	if state.Pids == nil {
		state.Pids = map[string]int{}
	}
	if state.PidStarts == nil {
		state.PidStarts = map[string]string{}
	}
	if state.Services == nil {
		state.Services = map[string]string{}
	}
	return &state, nil
}

func (s *runState) save() error {
	return writePrivateJSON(s.runFile("state.json"), s)
}

func writePrivateJSON(path string, value any) error {
	encoded, err := marshalIndent(value)
	if err != nil {
		return err
	}
	return writePrivate(path, append(encoded, '\n'))
}

func writePrivate(path string, content []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func marshalIndent(value any) ([]byte, error) {
	return json.Marshal(value, jsontext.WithIndent("  "), json.Deterministic(true))
}
