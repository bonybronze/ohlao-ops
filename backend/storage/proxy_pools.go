package storage

import (
	"time"

	"gorm.io/gorm"
)

// ProxyPools 仓库：管理账户代理池及其出口。
type ProxyPools struct{ db *gorm.DB }

func NewProxyPools(db *gorm.DB) *ProxyPools { return &ProxyPools{db: db} }

func (r *ProxyPools) List() ([]ProxyPool, error) {
	var list []ProxyPool
	if err := r.db.
		Preload("Outlets", func(db *gorm.DB) *gorm.DB {
			return db.Order("enabled DESC").Order("id ASC")
		}).
		Order("sort_order DESC").
		Order("id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *ProxyPools) Create(pool *ProxyPool) error { return r.db.Create(pool).Error }
func (r *ProxyPools) Update(pool *ProxyPool) error { return r.db.Save(pool).Error }

func (r *ProxyPools) Delete(id uint) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("pool_id = ?", id).Delete(&ProxyOutlet{}).Error; err != nil {
			return err
		}
		return tx.Delete(&ProxyPool{}, id).Error
	})
}

func (r *ProxyPools) FindPoolByID(id uint) (*ProxyPool, error) {
	var pool ProxyPool
	if err := r.db.First(&pool, id).Error; err != nil {
		return nil, err
	}
	return &pool, nil
}

func (r *ProxyPools) CreateOutlet(outlet *ProxyOutlet) error { return r.db.Create(outlet).Error }
func (r *ProxyPools) UpdateOutlet(outlet *ProxyOutlet) error {
	return r.db.Omit("LastIP", "LastLatencyMS", "LastCheckedAt", "LastError").Save(outlet).Error
}
func (r *ProxyPools) DeleteOutlet(id uint) error             { return r.db.Delete(&ProxyOutlet{}, id).Error }

func (r *ProxyPools) FindOutletByID(id uint) (*ProxyOutlet, error) {
	var outlet ProxyOutlet
	if err := r.db.First(&outlet, id).Error; err != nil {
		return nil, err
	}
	return &outlet, nil
}

func (r *ProxyPools) UpdateOutletCheck(id uint, ip string, latencyMS *int64, checkedAt time.Time, lastErr string) error {
	return r.db.Model(&ProxyOutlet{}).Where("id = ?", id).Updates(map[string]any{
		"last_ip":         ip,
		"last_latency_ms": latencyMS,
		"last_checked_at": checkedAt,
		"last_error":      lastErr,
	}).Error
}
