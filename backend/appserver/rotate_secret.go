package appserver

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ohlao/ohlao-ops/backend/config"
	"github.com/ohlao/ohlao-ops/backend/crypto"
	"github.com/ohlao/ohlao-ops/backend/storage"
	"gorm.io/gorm"
)

// RotateSecretOptions configures the offline APP_SECRET re-encryption CLI.
type RotateSecretOptions struct {
	ConfigPath string
	OldSecret  string
	NewSecret  string
	DryRun     bool
}

// RotateSecretReport summarizes how many encrypted fields were verified/re-encrypted per table.
type RotateSecretReport struct {
	DryRun        bool           `json:"dry_run"`
	Tables        map[string]int `json:"tables"`
	TotalFields   int            `json:"total_fields"`
	ConfigUpdated bool           `json:"config_updated"`
}

// RunRotateSecret loads configuration, opens the configured OPS database, and
// re-encrypts all APP_SECRET-protected columns transactionally.
func RunRotateSecret(opts RotateSecretOptions) (*RotateSecretReport, error) {
	cfg, usedPath, err := config.LoadWithPath(opts.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	oldSecret := strings.TrimSpace(opts.OldSecret)
	if oldSecret == "" {
		oldSecret = strings.TrimSpace(cfg.Security.AppSecret)
	}
	newSecret := strings.TrimSpace(opts.NewSecret)
	if oldSecret == "" {
		return nil, errors.New("old APP_SECRET is required (--old-secret or OLD_APP_SECRET / current APP_SECRET)")
	}
	if newSecret == "" {
		return nil, errors.New("new APP_SECRET is required (--new-secret or NEW_APP_SECRET)")
	}
	if oldSecret == newSecret {
		return nil, errors.New("new APP_SECRET must differ from old APP_SECRET")
	}

	db, err := storage.Open(cfg.Database.ToStorageConfig())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer sqlDB.Close()
	}
	if err := storage.AutoMigrate(db); err != nil {
		return nil, fmt.Errorf("auto migrate: %w", err)
	}

	report, err := RotateAppSecretDB(db, oldSecret, newSecret, opts.DryRun)
	if err != nil {
		return nil, err
	}

	// If config.yaml explicitly stores security.appSecret matching oldSecret, update it on non-dry-run.
	resolvedPath := config.ResolvePath(opts.ConfigPath, usedPath)
	if !opts.DryRun && resolvedPath != "" {
		if fileCfg, loadErr := config.LoadFile(resolvedPath); loadErr == nil && strings.TrimSpace(fileCfg.Security.AppSecret) == oldSecret {
			fileCfg.Security.AppSecret = newSecret
			if saveErr := config.Save(resolvedPath, fileCfg); saveErr != nil {
				return report, fmt.Errorf("database rotated, but failed updating %s: %w", resolvedPath, saveErr)
			}
			report.ConfigUpdated = true
		}
	}
	return report, nil
}

// RotateAppSecretDB re-encrypts all AES-GCM protected columns across every OPS
// storage table within a single atomic transaction. When dryRun is true, all
// ciphertexts are decrypted and verified without committing any mutations.
func RotateAppSecretDB(db *gorm.DB, oldSecret, newSecret string, dryRun bool) (*RotateSecretReport, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	oldCipher, err := crypto.NewCipher(oldSecret)
	if err != nil {
		return nil, fmt.Errorf("init old cipher: %w", err)
	}
	newCipher, err := crypto.NewCipher(newSecret)
	if err != nil {
		return nil, fmt.Errorf("init new cipher: %w", err)
	}

	report := &RotateSecretReport{
		DryRun: dryRun,
		Tables: map[string]int{},
	}

	reencrypt := func(table string, rowID any, field, raw string) (string, bool, error) {
		if strings.TrimSpace(raw) == "" {
			return "", false, nil
		}
		plain, decErr := oldCipher.Decrypt(raw)
		if decErr != nil {
			return "", false, fmt.Errorf("%s#%v.%s: decrypt with old APP_SECRET failed: %w", table, rowID, field, decErr)
		}
		enc, encErr := newCipher.Encrypt(plain)
		if encErr != nil {
			return "", false, fmt.Errorf("%s#%v.%s: encrypt with new APP_SECRET failed: %w", table, rowID, field, encErr)
		}
		if check, chkErr := newCipher.Decrypt(enc); chkErr != nil || check != plain {
			return "", false, fmt.Errorf("%s#%v.%s: round-trip verification failed", table, rowID, field)
		}
		report.Tables[table]++
		report.TotalFields++
		return enc, true, nil
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		// 1. channels.password_cipher
		var channels []storage.Channel
		if err := tx.Find(&channels).Error; err != nil {
			return err
		}
		for _, ch := range channels {
			if next, ok, err := reencrypt("channels", ch.ID, "password_cipher", ch.PasswordCipher); err != nil {
				return err
			} else if ok && !dryRun {
				if err := tx.Model(&storage.Channel{}).Where("id = ?", ch.ID).Update("password_cipher", next).Error; err != nil {
					return err
				}
			}
		}

		// 2. owned_sites.collector_secret_cipher
		var sites []storage.OwnedSite
		if err := tx.Find(&sites).Error; err != nil {
			return err
		}
		for _, site := range sites {
			if next, ok, err := reencrypt("owned_sites", site.ID, "collector_secret_cipher", site.CollectorSecretCipher); err != nil {
				return err
			} else if ok && !dryRun {
				if err := tx.Model(&storage.OwnedSite{}).Where("id = ?", site.ID).Update("collector_secret_cipher", next).Error; err != nil {
					return err
				}
			}
		}

		// 3. proxy_outlets.password_cipher
		var outlets []storage.ProxyOutlet
		if err := tx.Find(&outlets).Error; err != nil {
			return err
		}
		for _, outlet := range outlets {
			if next, ok, err := reencrypt("proxy_outlets", outlet.ID, "password_cipher", outlet.PasswordCipher); err != nil {
				return err
			} else if ok && !dryRun {
				if err := tx.Model(&storage.ProxyOutlet{}).Where("id = ?", outlet.ID).Update("password_cipher", next).Error; err != nil {
					return err
				}
			}
		}

		// 4. auth_sessions (4 cipher columns)
		var sessions []storage.AuthSession
		if err := tx.Find(&sessions).Error; err != nil {
			return err
		}
		for _, sess := range sessions {
			updates := map[string]any{}
			if next, ok, err := reencrypt("auth_sessions", sess.ChannelID, "access_token_cipher", sess.AccessTokenCipher); err != nil {
				return err
			} else if ok {
				updates["access_token_cipher"] = next
			}
			if next, ok, err := reencrypt("auth_sessions", sess.ChannelID, "refresh_token_cipher", sess.RefreshTokenCipher); err != nil {
				return err
			} else if ok {
				updates["refresh_token_cipher"] = next
			}
			if next, ok, err := reencrypt("auth_sessions", sess.ChannelID, "cookie_cipher", sess.CookieCipher); err != nil {
				return err
			} else if ok {
				updates["cookie_cipher"] = next
			}
			if next, ok, err := reencrypt("auth_sessions", sess.ChannelID, "csrf_token_cipher", sess.CSRFTokenCipher); err != nil {
				return err
			} else if ok {
				updates["csrf_token_cipher"] = next
			}
			if len(updates) > 0 && !dryRun {
				if err := tx.Model(&storage.AuthSession{}).Where("channel_id = ?", sess.ChannelID).Updates(updates).Error; err != nil {
					return err
				}
			}
		}

		// 5. captcha_configs.api_key_cipher
		var captchas []storage.CaptchaConfig
		if err := tx.Find(&captchas).Error; err != nil {
			return err
		}
		for _, capCfg := range captchas {
			if next, ok, err := reencrypt("captcha_configs", capCfg.ID, "api_key_cipher", capCfg.APIKeyCipher); err != nil {
				return err
			} else if ok && !dryRun {
				if err := tx.Model(&storage.CaptchaConfig{}).Where("id = ?", capCfg.ID).Update("api_key_cipher", next).Error; err != nil {
					return err
				}
			}
		}

		// 6. notification_channels.config_cipher
		var notifies []storage.NotificationChannel
		if err := tx.Find(&notifies).Error; err != nil {
			return err
		}
		for _, nc := range notifies {
			if next, ok, err := reencrypt("notification_channels", nc.ID, "config_cipher", nc.ConfigCipher); err != nil {
				return err
			} else if ok && !dryRun {
				if err := tx.Model(&storage.NotificationChannel{}).Where("id = ?", nc.ID).Update("config_cipher", next).Error; err != nil {
					return err
				}
			}
		}

		// 7. ai_advisor_configs.api_key_cipher
		var advisors []storage.AIAdvisorConfig
		if err := tx.Find(&advisors).Error; err != nil {
			return err
		}
		for _, adv := range advisors {
			if next, ok, err := reencrypt("ai_advisor_configs", adv.ID, "api_key_cipher", adv.APIKeyCipher); err != nil {
				return err
			} else if ok && !dryRun {
				if err := tx.Model(&storage.AIAdvisorConfig{}).Where("id = ?", adv.ID).Update("api_key_cipher", next).Error; err != nil {
					return err
				}
			}
		}

		// 8. admin_totp_states (secret_cipher, pending_secret_cipher)
		var totps []storage.AdminTOTPState
		if err := tx.Find(&totps).Error; err != nil {
			return err
		}
		for _, rec := range totps {
			updates := map[string]any{}
			if next, ok, err := reencrypt("admin_totp_states", rec.ID, "secret_cipher", rec.SecretCipher); err != nil {
				return err
			} else if ok {
				updates["secret_cipher"] = next
			}
			if next, ok, err := reencrypt("admin_totp_states", rec.ID, "pending_secret_cipher", rec.PendingSecretCipher); err != nil {
				return err
			} else if ok {
				updates["pending_secret_cipher"] = next
			}
			if len(updates) > 0 && !dryRun {
				if err := tx.Model(&storage.AdminTOTPState{}).Where("id = ?", rec.ID).Updates(updates).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}
