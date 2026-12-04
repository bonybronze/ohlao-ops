package cpuguard

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	dockerSocket = "/var/run/docker.sock"
	dockerAPI    = "http://docker"
)

type Config struct {
	Enabled         bool
	IntervalSeconds int
	CPUThreshold    float64
	LoadThreshold   float64
	CooldownSeconds int
	RetentionDays   int
}

func (c Config) withDefaults() Config {
	if c.IntervalSeconds <= 0 {
		c.IntervalSeconds = 60
	}
	if c.CPUThreshold <= 0 || c.CPUThreshold > 100 {
		c.CPUThreshold = 85
	}
	if c.LoadThreshold <= 0 {
		c.LoadThreshold = 3.2
	}
	if c.CooldownSeconds <= 0 {
		c.CooldownSeconds = 300
	}
	if c.RetentionDays <= 0 {
		c.RetentionDays = 7
	}
	return c
}

type Status struct {
	Enabled         bool       `json:"enabled"`
	Running         bool       `json:"running"`
	IntervalSeconds int        `json:"interval_seconds"`
	CPUThreshold    float64    `json:"cpu_threshold"`
	LoadThreshold   float64    `json:"load_threshold"`
	LastCheckedAt   *time.Time `json:"last_checked_at,omitempty"`
	LastCaptureAt   *time.Time `json:"last_capture_at,omitempty"`
	LastCPUPercent  float64    `json:"last_cpu_percent"`
	LastLoad1       float64    `json:"last_load1"`
	SnapshotCount   int        `json:"snapshot_count"`
	LatestSnapshot  string     `json:"latest_snapshot,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
}

type Service struct {
	cfg       Config
	outputDir string
	log       *slog.Logger
	client    *dockerClient
	mu        sync.RWMutex
	status    Status
	stop      chan struct{}
	done      chan struct{}
	update    chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
}

func New(cfg Config, outputDir string, log *slog.Logger) *Service {
	cfg = cfg.withDefaults()
	return &Service{
		cfg:       cfg,
		outputDir: outputDir,
		log:       log,
		client:    newDockerClient(),
		update:    make(chan struct{}, 1),
		status: Status{
			Enabled:         cfg.Enabled,
			IntervalSeconds: cfg.IntervalSeconds,
			CPUThreshold:    cfg.CPUThreshold,
			LoadThreshold:   cfg.LoadThreshold,
		},
	}
}

func (s *Service) Start() error {
	if s == nil {
		return nil
	}
	cfg := s.currentConfig()
	if !cfg.Enabled {
		return nil
	}
	if err := os.MkdirAll(s.outputDir, 0o755); err != nil {
		return fmt.Errorf("create cpu guard output directory: %w", err)
	}
	s.startOnce.Do(func() {
		stopCh := make(chan struct{})
		doneCh := make(chan struct{})
		s.mu.Lock()
		s.stop = stopCh
		s.done = doneCh
		s.status.Running = true
		s.mu.Unlock()
		go s.loop(stopCh, doneCh)
	})
	return nil
}

// UpdateConfig applies CPU guard settings without restarting the OPS process.
func (s *Service) UpdateConfig(cfg Config) error {
	if s == nil {
		return nil
	}
	cfg = cfg.withDefaults()
	if cfg.Enabled {
		if err := os.MkdirAll(s.outputDir, 0o755); err != nil {
			return fmt.Errorf("create cpu guard output directory: %w", err)
		}
	}

	s.mu.Lock()
	s.cfg = cfg
	s.status.Enabled = cfg.Enabled
	s.status.IntervalSeconds = cfg.IntervalSeconds
	s.status.CPUThreshold = cfg.CPUThreshold
	s.status.LoadThreshold = cfg.LoadThreshold
	started := s.stop != nil
	if started {
		s.status.Running = cfg.Enabled
	}
	s.mu.Unlock()

	if !started && cfg.Enabled {
		return s.Start()
	}
	if started {
		select {
		case s.update <- struct{}{}:
		default:
		}
	}
	return nil
}

func (s *Service) Stop() {
	if s == nil {
		return
	}
	s.mu.RLock()
	stopCh := s.stop
	doneCh := s.done
	s.mu.RUnlock()
	if stopCh == nil {
		return
	}
	s.stopOnce.Do(func() {
		close(stopCh)
		<-doneCh
		s.mu.Lock()
		s.status.Running = false
		s.mu.Unlock()
	})
}

func (s *Service) Status() Status {
	if s == nil {
		return Status{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

func (s *Service) currentConfig() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Service) loop(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			cfg := s.currentConfig()
			if cfg.Enabled {
				s.mu.Lock()
				s.status.Running = true
				s.mu.Unlock()
				s.check(cfg, stopCh)
			}
			cfg = s.currentConfig()
			timer.Reset(time.Duration(cfg.IntervalSeconds) * time.Second)
		case <-s.update:
			cfg := s.currentConfig()
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			if cfg.Enabled {
				timer.Reset(0)
			} else {
				timer.Reset(time.Duration(cfg.IntervalSeconds) * time.Second)
			}
		case <-stopCh:
			return
		}
	}
}

func (s *Service) check(cfg Config, stopCh <-chan struct{}) {
	cpu, err := sampleCPU(stopCh)
	load1, loadErr := readLoad1()
	now := time.Now()

	s.mu.Lock()
	s.status.LastCheckedAt = &now
	if err == nil {
		s.status.LastCPUPercent = cpu
	}
	if loadErr == nil {
		s.status.LastLoad1 = load1
	}
	if err != nil {
		s.status.LastError = err.Error()
	} else if loadErr != nil {
		s.status.LastError = loadErr.Error()
	} else if s.status.LastError != "" {
		s.status.LastError = ""
	}
	s.mu.Unlock()

	if err != nil || loadErr != nil {
		return
	}
	if cpu < cfg.CPUThreshold && load1 < cfg.LoadThreshold {
		return
	}
	if !s.captureAllowed(now, cfg) {
		return
	}
	if err := s.capture(now, cpu, load1, cfg); err != nil {
		s.mu.Lock()
		s.status.LastError = err.Error()
		s.mu.Unlock()
		if s.log != nil {
			s.log.Warn("cpu guard snapshot failed", "err", err)
		}
	}
}

func (s *Service) captureAllowed(now time.Time, cfg Config) bool {
	path := filepath.Join(s.outputDir, "last_capture_epoch")
	data, err := os.ReadFile(path)
	if err == nil {
		last, parseErr := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
		if parseErr == nil && now.Unix() < last+int64(cfg.CooldownSeconds) {
			return false
		}
	}
	return true
}

func (s *Service) capture(now time.Time, cpu, load1 float64, cfg Config) error {
	name := now.UTC().Format("20060102T150405Z")
	dir := filepath.Join(s.outputDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	snapshot := Snapshot{
		CapturedAt:     now,
		CPUPercent:     cpu,
		Load1:          load1,
		LoadAverage:    readProcFile("/proc/loadavg"),
		MemoryInfo:     readProcFile("/proc/meminfo"),
		Uptime:         readProcFile("/proc/uptime"),
		Containers:     []ContainerSnapshot{},
		CollectorError: "",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	containers, collectErr := s.client.snapshot(ctx)
	cancel()
	snapshot.Containers = containers
	if collectErr != nil {
		snapshot.CollectorError = collectErr.Error()
	}

	encoded, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, "snapshot.json"), encoded); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(s.outputDir, "latest.json"), encoded); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(s.outputDir, "last_capture_epoch"), []byte(strconv.FormatInt(now.Unix(), 10)+"\n")); err != nil {
		return err
	}
	if err := s.prune(now, cfg); err != nil && s.log != nil {
		s.log.Warn("cpu guard snapshot retention failed", "err", err)
	}

	s.mu.Lock()
	s.status.LastCaptureAt = &now
	s.status.LatestSnapshot = filepath.Join(s.outputDir, "latest.json")
	s.status.SnapshotCount++
	s.status.LastError = snapshot.CollectorError
	s.mu.Unlock()
	if s.log != nil {
		s.log.Warn("cpu guard snapshot captured", "cpu_percent", cpu, "load1", load1, "path", dir)
	}
	return nil
}

func (s *Service) prune(now time.Time, cfg Config) error {
	entries, err := os.ReadDir(s.outputDir)
	if err != nil {
		return err
	}
	cutoff := now.Add(-time.Duration(cfg.RetentionDays) * 24 * time.Hour)
	for _, entry := range entries {
		if !entry.IsDir() || len(entry.Name()) != len("20060102T150405Z") {
			continue
		}
		created, parseErr := time.Parse("20060102T150405Z", entry.Name())
		if parseErr == nil && created.Before(cutoff) {
			if err := os.RemoveAll(filepath.Join(s.outputDir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func sampleCPU(stop <-chan struct{}) (float64, error) {
	first, err := readCPUStat()
	if err != nil {
		return 0, err
	}
	select {
	case <-time.After(time.Second):
	case <-stop:
		return 0, errors.New("cpu guard stopped")
	}
	second, err := readCPUStat()
	if err != nil {
		return 0, err
	}
	totalDelta := second.total - first.total
	idleDelta := second.idle - first.idle
	if totalDelta <= 0 {
		return 0, nil
	}
	return 100 * float64(totalDelta-idleDelta) / float64(totalDelta), nil
}

type cpuStat struct {
	total uint64
	idle  uint64
}

func readCPUStat() (cpuStat, error) {
	file, err := os.Open("/proc/stat")
	if err != nil {
		return cpuStat{}, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return cpuStat{}, err
		}
		return cpuStat{}, errors.New("/proc/stat has no cpu line")
	}
	fields := strings.Fields(scanner.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuStat{}, errors.New("invalid /proc/stat cpu line")
	}
	var values [8]uint64
	for i := 1; i < len(fields) && i <= len(values); i++ {
		value, parseErr := strconv.ParseUint(fields[i], 10, 64)
		if parseErr != nil {
			return cpuStat{}, fmt.Errorf("parse /proc/stat: %w", parseErr)
		}
		values[i-1] = value
	}
	return cpuStat{total: values[0] + values[1] + values[2] + values[3] + values[4] + values[5] + values[6] + values[7], idle: values[3] + values[4]}, nil
}

func readLoad1() (float64, error) {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, errors.New("/proc/loadavg is empty")
	}
	return strconv.ParseFloat(fields[0], 64)
}

func readProcFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

type Snapshot struct {
	CapturedAt     time.Time           `json:"captured_at"`
	CPUPercent     float64             `json:"cpu_percent"`
	Load1          float64             `json:"load1"`
	LoadAverage    string              `json:"load_average"`
	MemoryInfo     string              `json:"memory_info"`
	Uptime         string              `json:"uptime"`
	Containers     []ContainerSnapshot `json:"containers"`
	CollectorError string              `json:"collector_error,omitempty"`
}

type ContainerSnapshot struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Image       string  `json:"image"`
	State       string  `json:"state"`
	Status      string  `json:"status"`
	CPUPercent  float64 `json:"cpu_percent"`
	MemoryBytes uint64  `json:"memory_bytes"`
	MemoryLimit uint64  `json:"memory_limit"`
	NetRXBytes  uint64  `json:"net_rx_bytes"`
	NetTXBytes  uint64  `json:"net_tx_bytes"`
	BlockRead   uint64  `json:"block_read_bytes"`
	BlockWrite  uint64  `json:"block_write_bytes"`
}

type dockerClient struct {
	http *http.Client
}

func newDockerClient() *dockerClient {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", dockerSocket)
		},
	}
	return &dockerClient{http: &http.Client{Transport: transport, Timeout: 8 * time.Second}}
}

type dockerContainer struct {
	ID     string   `json:"Id"`
	Names  []string `json:"Names"`
	Image  string   `json:"Image"`
	State  string   `json:"State"`
	Status string   `json:"Status"`
}

type dockerStats struct {
	CPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs     uint32 `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
	} `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64 `json:"usage"`
		Limit uint64 `json:"limit"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
	BlkioStats struct {
		IoServiceBytesRecursive []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
}

func (d *dockerClient) snapshot(ctx context.Context) ([]ContainerSnapshot, error) {
	if _, err := os.Stat(dockerSocket); err != nil {
		return nil, err
	}
	var containers []dockerContainer
	if err := d.get(ctx, "/containers/json?all=true", &containers); err != nil {
		return nil, err
	}
	out := make([]ContainerSnapshot, 0, len(containers))
	var firstErr error
	for _, container := range containers {
		item := ContainerSnapshot{
			ID:     container.ID,
			Image:  container.Image,
			State:  container.State,
			Status: container.Status,
		}
		if len(container.Names) > 0 {
			item.Name = strings.TrimPrefix(container.Names[0], "/")
		}
		var stats dockerStats
		path := dockerStatsPath(container.ID)
		if err := d.get(ctx, path, &stats); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		} else {
			item.CPUPercent = dockerCPUPercent(stats)
			item.MemoryBytes = stats.MemoryStats.Usage
			item.MemoryLimit = stats.MemoryStats.Limit
			for _, network := range stats.Networks {
				item.NetRXBytes += network.RxBytes
				item.NetTXBytes += network.TxBytes
			}
			for _, block := range stats.BlkioStats.IoServiceBytesRecursive {
				switch strings.ToLower(block.Op) {
				case "read":
					item.BlockRead += block.Value
				case "write":
					item.BlockWrite += block.Value
				}
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CPUPercent > out[j].CPUPercent })
	return out, firstErr
}

func dockerStatsPath(containerID string) string {
	return "/containers/" + url.PathEscape(containerID) + "/stats?stream=false"
}

func dockerCPUPercent(stats dockerStats) float64 {
	cpuDelta := float64(stats.CPUStats.CPUUsage.TotalUsage - stats.PreCPUStats.CPUUsage.TotalUsage)
	systemDelta := float64(stats.CPUStats.SystemCPUUsage - stats.PreCPUStats.SystemCPUUsage)
	if cpuDelta <= 0 || systemDelta <= 0 {
		return 0
	}
	onlineCPUs := stats.CPUStats.OnlineCPUs
	if onlineCPUs == 0 {
		onlineCPUs = 1
	}
	return cpuDelta / systemDelta * float64(onlineCPUs) * 100
}

func (d *dockerClient) get(ctx context.Context, path string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, dockerAPI+path, nil)
	if err != nil {
		return err
	}
	response, err := d.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4<<10))
		return fmt.Errorf("docker API %s: %s: %s", path, response.Status, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(target)
}
