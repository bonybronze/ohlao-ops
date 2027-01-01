package api

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ohlao/ohlao-ops/backend/config"
	"github.com/ohlao/ohlao-ops/backend/outbound"
	"github.com/gin-gonic/gin"
)

type settingsConfigView struct {
	App           config.AppConfig           `json:"app"`
	Accounting    config.AccountingConfig    `json:"accounting"`
	Auth          config.AuthConfig          `json:"auth"`
	Scheduler     config.SchedulerConfig     `json:"scheduler"`
	Notifications config.NotificationsConfig `json:"notifications"`
	Proxy         config.ProxyConfig         `json:"proxy"`
	Upstream      config.UpstreamConfig      `json:"upstream"`
	Backup        config.BackupConfig        `json:"backup"`
}

type settingsConfigInput struct {
	App           config.AppConfig           `json:"app" binding:"required"`
	Accounting    config.AccountingConfig    `json:"accounting"`
	Auth          config.AuthConfig          `json:"auth" binding:"required"`
	Scheduler     config.SchedulerConfig     `json:"scheduler" binding:"required"`
	Notifications config.NotificationsConfig `json:"notifications" binding:"required"`
	Proxy         config.ProxyConfig         `json:"proxy"`
	Upstream      config.UpstreamConfig      `json:"upstream"`
	Backup        config.BackupConfig        `json:"backup"`
}

type backupFileView struct {
	Name         string    `json:"name"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
	DownloadPath string    `json:"download_path"`
}

type backupStatusView struct {
	ConfigPath     string           `json:"config_path"`
	DatabaseDriver string           `json:"database_driver"`
	DatabasePath   string           `json:"database_path,omitempty"`
	BackupDir      string           `json:"backup_dir"`
	ObjectLine     string           `json:"object_line"`
	Remote         backupRemoteView `json:"remote"`
	Lines          []backupLineView `json:"lines"`
	Backups        []backupFileView `json:"backups"`
	LatestBackup   *backupFileView  `json:"latest_backup,omitempty"`
	Note           string           `json:"note"`
}

type backupRemoteView struct {
	Enabled      bool   `json:"enabled"`
	Provider     string `json:"provider"`
	Endpoint     string `json:"endpoint,omitempty"`
	Bucket       string `json:"bucket,omitempty"`
	Prefix       string `json:"prefix,omitempty"`
	Region       string `json:"region,omitempty"`
	ObjectPrefix string `json:"object_prefix,omitempty"`
	Configured   bool   `json:"configured"`
}

type backupLineView struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	Owner        string `json:"owner"`
	Source       string `json:"source"`
	LocalPath    string `json:"local_path,omitempty"`
	RemotePrefix string `json:"remote_prefix,omitempty"`
	Mode         string `json:"mode"`
	Note         string `json:"note"`
}

type backupRemoteUploadView struct {
	Enabled   bool   `json:"enabled"`
	Attempted bool   `json:"attempted"`
	OK        bool   `json:"ok"`
	Provider  string `json:"provider,omitempty"`
	Bucket    string `json:"bucket,omitempty"`
	ObjectKey string `json:"object_key,omitempty"`
	Error     string `json:"error,omitempty"`
}

type backupManifest struct {
	CreatedAt      time.Time            `json:"created_at"`
	AppTitle       string               `json:"app_title"`
	DatabaseDriver string               `json:"database_driver"`
	DatabasePath   string               `json:"database_path,omitempty"`
	ConfigPath     string               `json:"config_path"`
	Files          []backupManifestFile `json:"files"`
}

type backupManifestFile struct {
	Name      string `json:"name"`
	Source    string `json:"source"`
	SizeBytes int64  `json:"size_bytes"`
}

func registerSettings(g *gin.RouterGroup, d *Deps) {
	gs := g.Group("/settings")
	gs.GET("/config", func(c *gin.Context) { getSettingsConfig(c, d) })
	gs.PUT("/config", func(c *gin.Context) { saveSettingsConfig(c, d) })
	gs.POST("/apply", func(c *gin.Context) { applySettingsConfig(c, d) })
	gs.POST("/proxy/test", func(c *gin.Context) { testProxy(c, d) })
	gs.GET("/backup/status", func(c *gin.Context) { getSettingsBackupStatus(c, d) })
	gs.GET("/accounting-source", func(c *gin.Context) { ohlaoAccountingSource(c, d) })
	gs.GET("/accounting-source/preflight", func(c *gin.Context) { ohlaoAccountingSourcePreflight(c, d) })
	gs.POST("/backup/create", func(c *gin.Context) { createSettingsBackup(c, d) })
	gs.GET("/backup/download/:name", func(c *gin.Context) { downloadSettingsBackup(c, d) })
	gs.POST("/self-update", func(c *gin.Context) { triggerSelfUpdate(c, d) })
}

func getSettingsConfig(c *gin.Context, d *Deps) {
	cfg, err := config.LoadRuntime(d.Runtime.ConfigPath())
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	authEnvironment := config.AuthEnvironmentOverrides()
	cfg.Auth.PasswordConfigured = cfg.Auth.Password != "" || authEnvironment["password"] != ""
	cfg.Auth.ViewerPasswordConfigured = cfg.Auth.ViewerPassword != "" || authEnvironment["viewerPassword"] != ""
	cfg.Auth.TokenSecretConfigured = cfg.Auth.TokenSecret != "" || authEnvironment["tokenSecret"] != ""
	cfg.Auth.Password = ""
	cfg.Auth.ViewerPassword = ""
	cfg.Auth.TokenSecret = ""
	cfg.Proxy.PasswordConfigured = cfg.Proxy.Password != ""
	cfg.Proxy.Password = ""
	backupView := cfg.Backup.WithDefaults()
	backupView.Remote.SecretAccessKeyConfigured = backupView.Remote.SecretAccessKey != ""
	backupView.Remote.SecretAccessKey = ""
	accounting := effectiveMainAccountingSourceConfig(*cfg)
	configureSub2APIEndpoint(accounting.Sub2APIHost, accounting.Sub2APIPort)
	configureInternalUserEmails(accounting.InternalUserEmails, accounting.InternalUserEmailsConfigured)
	configureQuotaExchangeRates(accounting.DefaultQuotaCNYRate, accounting.LocalQuotaCNYRate, accounting.OfficialUSDCNYRate)
	if !accounting.InternalUserEmailsConfigured && len(accounting.InternalUserEmails) == 0 {
		accounting.InternalUserEmails = effectiveInternalUserEmails(accounting)
	}
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"config_path":      d.Runtime.ConfigPath(),
			"auth_environment": authEnvironment,
			"config": settingsConfigView{
				App:           cfg.App,
				Accounting:    accounting,
				Auth:          cfg.Auth,
				Scheduler:     cfg.Scheduler,
				Notifications: cfg.Notifications,
				Proxy:         cfg.Proxy,
				Upstream:      cfg.Upstream,
				Backup:        backupView,
			},
		},
	})
}

func saveSettingsConfig(c *gin.Context, d *Deps) {
	var in settingsConfigInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	path := d.Runtime.ConfigPath()
	cfg, err := config.LoadFile(path)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	latestReleaseURL := strings.TrimSpace(in.App.LatestReleaseURL)
	if latestReleaseURL != "" {
		if _, err := outbound.ValidateOutboundURL(latestReleaseURL); err != nil {
			fail(c, http.StatusBadRequest, fmt.Errorf("invalid app.latestReleaseURL: %w", err))
			return
		}
	}
	cfg.App.Title = in.App.Title
	cfg.App.ShowInstanceOverview = in.App.ShowInstanceOverview
	cfg.App.NotificationPrefix = in.App.NotificationPrefix
	cfg.App.RepoURL = in.App.RepoURL
	cfg.App.LatestReleaseURL = latestReleaseURL
	// Environment-owned fields are read-only. Keep their file values intact,
	// including secrets hidden from the settings response.
	authEnvironment := config.AuthEnvironmentOverrides()
	if authEnvironment["enabled"] != "" {
		in.Auth.Enabled = cfg.Auth.Enabled
	}
	if authEnvironment["username"] != "" {
		in.Auth.Username = cfg.Auth.Username
	}
	if authEnvironment["password"] != "" || in.Auth.Password == "" {
		in.Auth.Password = cfg.Auth.Password
	}
	if authEnvironment["viewerUsername"] != "" {
		in.Auth.ViewerUsername = cfg.Auth.ViewerUsername
	}
	if authEnvironment["viewerPassword"] != "" || in.Auth.ViewerPassword == "" {
		in.Auth.ViewerPassword = cfg.Auth.ViewerPassword
	}
	if authEnvironment["tokenSecret"] != "" || in.Auth.TokenSecret == "" {
		in.Auth.TokenSecret = cfg.Auth.TokenSecret
	}
	if authEnvironment["sessionTTLHours"] != "" {
		in.Auth.SessionTTLHours = cfg.Auth.SessionTTLHours
	}
	in.Auth.PasswordConfigured = false
	in.Auth.ViewerPasswordConfigured = false
	in.Auth.TokenSecretConfigured = false
	cfg.Auth = in.Auth
	existingCPUGuard := cfg.Scheduler.CPUGuard.WithDefaults()
	existingAdaptive := cfg.Scheduler.Adaptive.WithDefaults()
	cpuGuardMissing := in.Scheduler.CPUGuard.IntervalSeconds == 0 && in.Scheduler.CPUGuard.CPUThreshold == 0 && in.Scheduler.CPUGuard.LoadThreshold == 0
	adaptiveMissing := strings.TrimSpace(in.Scheduler.Adaptive.Cron) == "" && strings.TrimSpace(in.Scheduler.Adaptive.Mode) == ""
	cfg.Scheduler = in.Scheduler.WithDefaults()
	if cpuGuardMissing {
		cfg.Scheduler.CPUGuard = existingCPUGuard
	}
	if adaptiveMissing {
		cfg.Scheduler.Adaptive = existingAdaptive
	}
	cfg.Notifications = in.Notifications
	if in.Proxy.Password == "" {
		in.Proxy.Password = cfg.Proxy.Password
	}
	in.Proxy.PasswordConfigured = false
	cfg.Proxy = in.Proxy
	cfg.Upstream = in.Upstream.WithDefaults()
	if in.Backup.Remote.SecretAccessKey == "" {
		in.Backup.Remote.SecretAccessKey = cfg.Backup.Remote.SecretAccessKey
	}
	in.Backup.Remote.SecretAccessKeyConfigured = false
	cfg.Backup = in.Backup.WithDefaults()
	if in.Accounting.InternalUserEmails != nil || in.Accounting.InternalUserEmailsConfigured {
		cfg.Accounting.InternalUserEmails = config.NormalizeInternalUserEmails(in.Accounting.InternalUserEmails)
		cfg.Accounting.InternalUserEmailsConfigured = true
	}
	if in.Accounting.DefaultQuotaCNYRate > 0 {
		cfg.Accounting.DefaultQuotaCNYRate = in.Accounting.DefaultQuotaCNYRate
	}
	if in.Accounting.LocalQuotaCNYRate > 0 {
		cfg.Accounting.LocalQuotaCNYRate = in.Accounting.LocalQuotaCNYRate
	}
	if in.Accounting.OfficialUSDCNYRate > 0 {
		cfg.Accounting.OfficialUSDCNYRate = in.Accounting.OfficialUSDCNYRate
	}
	cfg.Accounting = cfg.Accounting.WithDefaults()

	if err := config.Save(path, cfg); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	configureQuotaExchangeRates(cfg.Accounting.DefaultQuotaCNYRate, cfg.Accounting.LocalQuotaCNYRate, cfg.Accounting.OfficialUSDCNYRate)
	if cfg.Accounting.InternalUserEmailsConfigured || len(cfg.Accounting.InternalUserEmails) > 0 {
		configureInternalUserEmails(cfg.Accounting.InternalUserEmails, cfg.Accounting.InternalUserEmailsConfigured)
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)

	autoApply := !strings.EqualFold(strings.TrimSpace(c.Query("apply")), "false")
	applied := false
	var appliedSections []string
	applyErrMsg := ""
	if autoApply && d != nil && d.Runtime != nil {
		if result, applyErr := d.Runtime.ApplyFromFile(); applyErr != nil {
			applyErrMsg = applyErr.Error()
		} else if result != nil {
			applied = true
			appliedSections = result.AppliedSections
		}
	}

	msg := "配置已保存并立即生效"
	if !applied && applyErrMsg != "" {
		msg = "配置已写入文件，但热生效失败：" + applyErrMsg
	} else if !applied {
		msg = "已写入配置文件"
	}

	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"config_path":      path,
			"applied":          applied,
			"applied_sections": appliedSections,
			"apply_error":      applyErrMsg,
			"message":          msg,
		},
	})
}

func applySettingsConfig(c *gin.Context, d *Deps) {
	if cfg, err := config.LoadFile(d.Runtime.ConfigPath()); err == nil {
		accounting := effectiveMainAccountingSourceConfig(*cfg)
		configureSub2APIDSN(cfg.Instances.Main.DatabaseDSN)
		configureSub2APIEndpoint(accounting.Sub2APIHost, accounting.Sub2APIPort)
		configureSub2APIAdminCredentials(cfg.Instances.Main.APIBaseURL, cfg.Instances.Main.AdminAPIKey)
		configureInternalUserEmails(accounting.InternalUserEmails, accounting.InternalUserEmailsConfigured)
		configureQuotaExchangeRates(accounting.DefaultQuotaCNYRate, accounting.LocalQuotaCNYRate, accounting.OfficialUSDCNYRate)
		invalidateChannelRelatedCaches(c.Request.Context(), d, 0)
	}
	result, err := d.Runtime.ApplyFromFile()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func getSettingsBackupStatus(c *gin.Context, d *Deps) {
	status, err := buildBackupStatus(d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": status})
}

func createSettingsBackup(c *gin.Context, d *Deps) {
	cfg, err := config.Load(d.Runtime.ConfigPath())
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	backupDir := settingsBackupDir(d)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		fail(c, http.StatusInternalServerError, fmt.Errorf("create backup dir: %w", err))
		return
	}

	if strings.EqualFold(cfg.Database.Driver, "sqlite") || cfg.Database.Driver == "" {
		if err := d.DB.Exec("PRAGMA wal_checkpoint(FULL)").Error; err != nil {
			fail(c, http.StatusInternalServerError, fmt.Errorf("sqlite checkpoint: %w", err))
			return
		}
	}

	createdAt := time.Now()
	name := fmt.Sprintf("ohlao-ops-backup-%s.tar.gz", createdAt.Format("20060102-150405"))
	backupPath := filepath.Join(backupDir, name)
	file, err := os.OpenFile(backupPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		fail(c, http.StatusInternalServerError, fmt.Errorf("create backup file: %w", err))
		return
	}
	defer file.Close()

	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	manifest := backupManifest{
		CreatedAt:      createdAt,
		AppTitle:       cfg.App.Title,
		DatabaseDriver: databaseDriver(cfg),
		DatabasePath:   databasePath(cfg),
		ConfigPath:     d.Runtime.ConfigPath(),
	}

	added, err := addFileToBackup(tw, d.Runtime.ConfigPath(), "config.yaml")
	if err != nil {
		tw.Close()
		gz.Close()
		_ = os.Remove(backupPath)
		fail(c, http.StatusInternalServerError, err)
		return
	}
	manifest.Files = append(manifest.Files, added)

	if manifest.DatabaseDriver == "sqlite" {
		for _, item := range sqliteBackupSources(manifest.DatabasePath) {
			if _, err := os.Stat(item.source); err != nil {
				if os.IsNotExist(err) && item.optional {
					continue
				}
				tw.Close()
				gz.Close()
				_ = os.Remove(backupPath)
				fail(c, http.StatusInternalServerError, fmt.Errorf("stat %s: %w", item.source, err))
				return
			}
			added, err := addFileToBackup(tw, item.source, item.name)
			if err != nil {
				tw.Close()
				gz.Close()
				_ = os.Remove(backupPath)
				fail(c, http.StatusInternalServerError, err)
				return
			}
			manifest.Files = append(manifest.Files, added)
		}
	} else if manifest.DatabaseDriver == "postgres" {
		dumpFile, err := os.CreateTemp(backupDir, "ohlao-ops-*.dump")
		if err != nil {
			tw.Close()
			gz.Close()
			_ = os.Remove(backupPath)
			fail(c, http.StatusInternalServerError, err)
			return
		}
		dumpPath := dumpFile.Name()
		_ = dumpFile.Close()
		defer func() { _ = os.Remove(dumpPath) }()
		if err := createPostgresBackup(c.Request.Context(), cfg.Database, dumpPath); err != nil {
			tw.Close()
			gz.Close()
			_ = os.Remove(backupPath)
			fail(c, http.StatusInternalServerError, err)
			return
		}
		added, err := addFileToBackup(tw, dumpPath, "ohlao-ops.dump")
		if err != nil {
			tw.Close()
			gz.Close()
			_ = os.Remove(backupPath)
			fail(c, http.StatusInternalServerError, err)
			return
		}
		manifest.Files = append(manifest.Files, added)
	} else {
		tw.Close()
		gz.Close()
		_ = os.Remove(backupPath)
		fail(c, http.StatusInternalServerError, fmt.Errorf("unsupported backup database driver: %s", manifest.DatabaseDriver))
		return
	}

	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		tw.Close()
		gz.Close()
		_ = os.Remove(backupPath)
		fail(c, http.StatusInternalServerError, fmt.Errorf("marshal manifest: %w", err))
		return
	}
	if err := addBytesToBackup(tw, "manifest.json", manifestBytes); err != nil {
		tw.Close()
		gz.Close()
		_ = os.Remove(backupPath)
		fail(c, http.StatusInternalServerError, err)
		return
	}

	if err := tw.Close(); err != nil {
		gz.Close()
		_ = os.Remove(backupPath)
		fail(c, http.StatusInternalServerError, fmt.Errorf("close tar: %w", err))
		return
	}
	if err := gz.Close(); err != nil {
		_ = os.Remove(backupPath)
		fail(c, http.StatusInternalServerError, fmt.Errorf("close gzip: %w", err))
		return
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(backupPath)
		fail(c, http.StatusInternalServerError, fmt.Errorf("close backup file: %w", err))
		return
	}

	remoteUpload := uploadBackupFileIfEnabled(c.Request.Context(), cfg.Backup.Remote.WithDefaults(), backupPath, name)
	status, err := buildBackupStatus(d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	backup := findBackup(status.Backups, name)
	if backup == nil {
		fail(c, http.StatusInternalServerError, fmt.Errorf("backup created but not found in list"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"message":       backupCreateMessage(remoteUpload),
			"backup":        backup,
			"remote_upload": remoteUpload,
			"status":        status,
		},
	})
}

func downloadSettingsBackup(c *gin.Context, d *Deps) {
	name := c.Param("name")
	if !validBackupName(name) {
		fail(c, http.StatusBadRequest, fmt.Errorf("invalid backup name"))
		return
	}
	path := filepath.Join(settingsBackupDir(d), name)
	if _, err := os.Stat(path); err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	c.Header("Content-Type", "application/gzip")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	c.File(path)
}

func buildBackupStatus(d *Deps) (*backupStatusView, error) {
	cfg, err := config.Load(d.Runtime.ConfigPath())
	if err != nil {
		return nil, err
	}
	backupDir := settingsBackupDir(d)
	backups, err := listBackups(backupDir)
	if err != nil {
		return nil, err
	}
	var latest *backupFileView
	if len(backups) > 0 {
		latest = &backups[0]
	}
	return &backupStatusView{
		ConfigPath:     d.Runtime.ConfigPath(),
		DatabaseDriver: databaseDriver(cfg),
		DatabasePath:   databasePath(cfg),
		BackupDir:      backupDir,
		ObjectLine:     cfg.Backup.WithDefaults().ObjectLine,
		Remote:         buildBackupRemoteView(cfg.Backup.Remote.WithDefaults()),
		Lines:          buildBackupLines(cfg, backupDir),
		Backups:        backups,
		LatestBackup:   latest,
		Note:           "OPS 自身备份与 Sub2API 主库备份是两条线；CF/R2 只是远端存储目的地，不代表备份对象相同。",
	}, nil
}

func buildBackupRemoteView(remote config.BackupRemoteConfig) backupRemoteView {
	return backupRemoteView{
		Enabled:      remote.Enabled,
		Provider:     remote.Provider,
		Endpoint:     remote.Endpoint,
		Bucket:       remote.Bucket,
		Prefix:       remote.Prefix,
		Region:       remote.Region,
		ObjectPrefix: cleanObjectPrefix(remote.Prefix),
		Configured:   backupRemoteConfigured(remote),
	}
}

func buildBackupLines(cfg *config.Config, backupDir string) []backupLineView {
	remote := cfg.Backup.Remote.WithDefaults()
	remotePrefix := cleanObjectPrefix(remote.Prefix)
	return []backupLineView{
		{
			Key:          "ops-self",
			Name:         "OPS 自身数据备份",
			Owner:        "OPS",
			Source:       "OPS PostgreSQL dump + config.yaml + manifest.json",
			LocalPath:    backupDir,
			RemotePrefix: remotePrefix,
			Mode:         "本地生成，可同步到 CF/R2",
			Note:         "用于恢复 OPS 监控、通知、倍率、代理池、运营核算等自身数据。",
		},
		{
			Key:          "sub2api-main-db",
			Name:         "Sub2API 主库备份",
			Owner:        "Sub2API",
			Source:       "Sub2API PostgreSQL / Redis / 业务数据",
			RemotePrefix: "backups/（Sub2API 内部备份线）",
			Mode:         "由 Sub2API 自己的备份任务负责",
			Note:         "OPS 不创建这条线的备份，避免把 OPS 数据包误当成 Sub2API 主库包。",
		},
	}
}

func uploadBackupFileIfEnabled(ctx context.Context, remote config.BackupRemoteConfig, path, name string) backupRemoteUploadView {
	view := backupRemoteUploadView{
		Enabled:  remote.Enabled,
		Provider: remote.Provider,
		Bucket:   remote.Bucket,
	}
	if !remote.Enabled {
		return view
	}
	view.Attempted = true
	if !backupRemoteConfigured(remote) {
		view.Error = "remote backup is enabled but endpoint/bucket/access keys are incomplete"
		return view
	}
	key := backupObjectKey(remote, name)
	view.ObjectKey = key
	if err := uploadFileToS3(ctx, remote, path, key); err != nil {
		view.Error = err.Error()
		return view
	}
	view.OK = true
	return view
}

func backupRemoteConfigured(remote config.BackupRemoteConfig) bool {
	return strings.TrimSpace(remote.Endpoint) != "" &&
		strings.TrimSpace(remote.Bucket) != "" &&
		strings.TrimSpace(remote.AccessKeyID) != "" &&
		strings.TrimSpace(remote.SecretAccessKey) != ""
}

func backupObjectKey(remote config.BackupRemoteConfig, name string) string {
	prefix := cleanObjectPrefix(remote.Prefix)
	if prefix == "" {
		return name
	}
	return prefix + "/" + name
}

func cleanObjectPrefix(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	prefix = strings.Trim(prefix, "/")
	for strings.Contains(prefix, "//") {
		prefix = strings.ReplaceAll(prefix, "//", "/")
	}
	return prefix
}

func backupCreateMessage(remote backupRemoteUploadView) string {
	if !remote.Enabled {
		return "OPS 自身数据本地备份已创建"
	}
	if remote.OK {
		return "OPS 自身数据已完成本地备份，并已同步到 CF/R2"
	}
	return "OPS 自身数据本地备份已创建，但远端同步失败"
}

func settingsBackupDir(d *Deps) string {
	return filepath.Join(filepath.Dir(d.Runtime.ConfigPath()), "backups")
}

func databaseDriver(cfg *config.Config) string {
	driver := strings.ToLower(strings.TrimSpace(cfg.Database.Driver))
	if driver == "" {
		return "postgres"
	}
	return driver
}

func databasePath(cfg *config.Config) string {
	if databaseDriver(cfg) != "sqlite" {
		return ""
	}
	path := cfg.Database.ToStorageConfig().SQLitePath()
	if filepath.IsAbs(path) {
		return path
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

type backupSource struct {
	source   string
	name     string
	optional bool
}

func sqliteBackupSources(dbPath string) []backupSource {
	base := filepath.Base(dbPath)
	return []backupSource{
		{source: dbPath, name: base},
		{source: dbPath + "-wal", name: base + "-wal", optional: true},
		{source: dbPath + "-shm", name: base + "-shm", optional: true},
	}
}

func createPostgresBackup(ctx context.Context, cfg config.DatabaseConfig, path string) error {
	if strings.TrimSpace(cfg.Host) == "" || cfg.Port <= 0 || strings.TrimSpace(cfg.User) == "" || strings.TrimSpace(cfg.Name) == "" {
		return fmt.Errorf("postgres backup requires host, port, user and database name")
	}
	args := []string{"--format=custom", "--no-owner", "--no-privileges", "--file", path}
	cmd := exec.CommandContext(ctx, "pg_dump", args...)
	cmd.Env = append(os.Environ(),
		"PGHOST="+cfg.Host,
		fmt.Sprintf("PGPORT=%d", cfg.Port),
		"PGUSER="+cfg.User,
		"PGPASSWORD="+cfg.Password,
		"PGDATABASE="+cfg.Name,
		"PGSSLMODE="+firstNonEmpty(cfg.SSLMode, "disable"),
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("pg_dump failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func addFileToBackup(tw *tar.Writer, source, name string) (backupManifestFile, error) {
	info, err := os.Stat(source)
	if err != nil {
		return backupManifestFile{}, fmt.Errorf("stat %s: %w", source, err)
	}
	if info.IsDir() {
		return backupManifestFile{}, fmt.Errorf("%s is a directory", source)
	}
	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return backupManifestFile{}, fmt.Errorf("create tar header for %s: %w", source, err)
	}
	header.Name = name
	header.Mode = 0o600
	if err := tw.WriteHeader(header); err != nil {
		return backupManifestFile{}, fmt.Errorf("write tar header for %s: %w", source, err)
	}
	file, err := os.Open(source)
	if err != nil {
		return backupManifestFile{}, fmt.Errorf("open %s: %w", source, err)
	}
	defer file.Close()
	if _, err := io.Copy(tw, file); err != nil {
		return backupManifestFile{}, fmt.Errorf("copy %s: %w", source, err)
	}
	return backupManifestFile{Name: name, Source: source, SizeBytes: info.Size()}, nil
}

func addBytesToBackup(tw *tar.Writer, name string, data []byte) error {
	header := &tar.Header{
		Name:    name,
		Mode:    0o600,
		Size:    int64(len(data)),
		ModTime: time.Now(),
	}
	if err := tw.WriteHeader(header); err != nil {
		return fmt.Errorf("write tar header for %s: %w", name, err)
	}
	if _, err := tw.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

func listBackups(dir string) ([]backupFileView, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []backupFileView{}, nil
		}
		return nil, err
	}
	backups := make([]backupFileView, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !validBackupName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		backups = append(backups, backupFileView{
			Name:         entry.Name(),
			SizeBytes:    info.Size(),
			CreatedAt:    info.ModTime(),
			DownloadPath: "/settings/backup/download/" + entry.Name(),
		})
	}
	sort.Slice(backups, func(i, j int) bool {
		return backups[i].CreatedAt.After(backups[j].CreatedAt)
	})
	return backups, nil
}

func validBackupName(name string) bool {
	if !strings.HasPrefix(name, "ohlao-ops-backup-") ||
		!strings.HasSuffix(name, ".tar.gz") ||
		filepath.Base(name) != name {
		return false
	}
	if strings.ContainsAny(name, "\"\\/\r\n\t ") {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 0x20 || name[i] == 0x7f {
			return false
		}
	}
	return true
}

func findBackup(backups []backupFileView, name string) *backupFileView {
	for i := range backups {
		if backups[i].Name == name {
			return &backups[i]
		}
	}
	return nil
}
