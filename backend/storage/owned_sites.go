package storage

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OwnedSites 仓库：管理我们自己的主站/入口监控目标。
type OwnedSites struct{ db *gorm.DB }

func NewOwnedSites(db *gorm.DB) *OwnedSites { return &OwnedSites{db: db} }

func (r *OwnedSites) Create(site *OwnedSite) error { return r.db.Create(site).Error }
func (r *OwnedSites) Update(site *OwnedSite) error {
	return r.db.Omit(
		"LastStatus",
		"LastLatencyMS",
		"LastCheckedAt",
		"LastError",
		"LastPoolCheckedAt",
		"LastPoolError",
	).Save(site).Error
}
func (r *OwnedSites) Delete(id uint) error         { return r.db.Delete(&OwnedSite{}, id).Error }

func (r *OwnedSites) FindByID(id uint) (*OwnedSite, error) {
	var site OwnedSite
	if err := r.db.First(&site, id).Error; err != nil {
		return nil, err
	}
	markOwnedSiteSecretConfigured(&site)
	return &site, nil
}

func (r *OwnedSites) List() ([]OwnedSite, error) {
	var list []OwnedSite
	if err := r.db.Order("sort_order DESC").Order("id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	for i := range list {
		markOwnedSiteSecretConfigured(&list[i])
	}
	return list, nil
}

func (r *OwnedSites) UpdateCheck(id uint, status *int, latencyMS *int64, checkedAt any, lastErr string) error {
	return r.db.Model(&OwnedSite{}).Where("id = ?", id).Updates(map[string]any{
		"last_status":     status,
		"last_latency_ms": latencyMS,
		"last_checked_at": checkedAt,
		"last_error":      lastErr,
	}).Error
}

func (r *OwnedSites) UpdatePoolCheck(id uint, checkedAt any, lastErr string) error {
	return r.db.Model(&OwnedSite{}).Where("id = ?", id).Updates(map[string]any{
		"last_pool_checked_at": checkedAt,
		"last_pool_error":      lastErr,
	}).Error
}

func (r *OwnedSites) ListAccountCosts(siteID uint) (map[string]OwnedPoolAccountCost, error) {
	var rows []OwnedPoolAccountCost
	if err := r.db.Where("site_id = ?", siteID).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]OwnedPoolAccountCost, len(rows))
	for _, row := range rows {
		out[row.AccountID] = row
	}
	return out, nil
}

func (r *OwnedSites) UpsertAccountCost(row *OwnedPoolAccountCost) error {
	if row == nil {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "site_id"}, {Name: "account_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"account_name",
			"account_kind",
			"manual_cost",
			"currency",
			"note",
			"updated_at",
		}),
	}).Create(row).Error
}

func markOwnedSiteSecretConfigured(site *OwnedSite) {
	site.CollectorSecretConfigured = site.CollectorSecretCipher != ""
}
