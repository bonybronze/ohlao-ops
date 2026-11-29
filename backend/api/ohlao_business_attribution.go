package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func ohlaoListBusinessAttributions(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	var rows []storage.OHLaoBusinessAttribution
	if err := d.DB.WithContext(ctx).Order("updated_at desc").Find(&rows).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows})
}

func ohlaoListBusinessExternalCosts(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	r := ohlaoBillingRangeFromQuery(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	query := d.DB.WithContext(ctx).
		Where("cost_date >= ? and cost_date <= ?", r.StartLabel, r.EndLabel)
	if !isClosedOHLaoCalendarMonth(r) {
		query = query.Where("cost_category <> ? and entity_kind <> ?", "monthly_adjustment", "monthly_close_evidence")
	}
	var rows []storage.OHLaoBusinessExternalCost
	if err := query.
		Order("cost_date desc").
		Order("id desc").
		Find(&rows).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	total := 0.0
	for _, row := range rows {
		total += row.Amount
	}
	c.JSON(http.StatusOK, gin.H{"data": ohlaoBusinessExternalCostSnapshot{
		Items:      rows,
		Total:      total,
		RangeKey:   r.Key,
		RangeLabel: r.Label,
		RangeStart: r.StartLabel,
		RangeEnd:   r.EndLabel,
	}})
}

func ohlaoCreateBusinessExternalCost(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	var in ohlaoBusinessExternalCostInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Amount <= 0 || math.IsNaN(in.Amount) || math.IsInf(in.Amount, 0) {
		fail(c, http.StatusBadRequest, errors.New("amount must be greater than 0"))
		return
	}
	costDate, ok := normalizeOHLaoExternalCostDate(in.CostDate)
	if !ok {
		fail(c, http.StatusBadRequest, errors.New("cost_date must be YYYY-MM-DD"))
		return
	}
	costCategory := normalizeBusinessCostCategory(in.CostCategory)
	var monthlyRange ohlaoBillingRange
	if costCategory == "monthly_adjustment" {
		monthlyRange = ohlaoBillingRangeFromQuery(c)
		if !isClosedOHLaoCalendarMonth(monthlyRange) || costDate != monthlyRange.StartLabel {
			fail(c, http.StatusBadRequest, errors.New("monthly_adjustment requires one complete closed calendar month"))
			return
		}
	}
	kind := normalizeBusinessAttributionKind(in.AttributionKind)
	if kind == "" || kind == "clear" {
		kind = "oauth_pool"
	}
	accountKind := normalizeBusinessAccountKind(in.AccountKind, in.BaseURL)
	classification := classifyBusinessLedger(kind, accountKind, in.ChannelID, in.SiteID, in.AccountID, in.BaseURL, in.AccountName)
	if costCategory != "" {
		classification.CostCategory = costCategory
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = defaultBusinessAttributionLabel(kind, in.BaseURL, in.AccountName, accountKind)
	}
	row := storage.OHLaoBusinessExternalCost{
		CostDate:        costDate,
		Amount:          in.Amount,
		Currency:        "USD",
		CostCategory:    classification.CostCategory,
		AttributionKind: kind,
		AccountKind:     accountKind,
		ChannelID:       in.ChannelID,
		SiteID:          in.SiteID,
		AccountID:       in.AccountID,
		AccountName:     strings.TrimSpace(in.AccountName),
		BaseURL:         strings.TrimSpace(in.BaseURL),
		EntityKind:      classification.EntityKind,
		EntityKey:       classification.EntityKey,
		Label:           label,
		Note:            strings.TrimSpace(in.Note),
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if costCategory == "monthly_adjustment" {
		row.AttributionKind = "ignore"
		row.AccountKind = "manual"
		row.EntityKind = "monthly_close"
		row.EntityKey = "month:" + monthlyRange.Start.Format("2006-01")
		if row.Label == "" || row.Label == "OAuth账号池" {
			row.Label = monthlyRange.Start.Format("2006-01") + " 月度结账调整"
		}
		var existing storage.OHLaoBusinessExternalCost
		err := d.DB.WithContext(ctx).
			Where("cost_category = ? and cost_date = ?", "monthly_adjustment", monthlyRange.StartLabel).
			First(&existing).Error
		if err == nil {
			if err := d.DB.WithContext(ctx).Model(&existing).Updates(map[string]any{
				"amount":           row.Amount,
				"currency":         row.Currency,
				"attribution_kind": row.AttributionKind,
				"account_kind":     row.AccountKind,
				"entity_kind":      row.EntityKind,
				"entity_key":       row.EntityKey,
				"label":            row.Label,
				"note":             row.Note,
			}).Error; err != nil {
				fail(c, http.StatusInternalServerError, err)
				return
			}
			if err := d.DB.WithContext(ctx).First(&existing, existing.ID).Error; err != nil {
				fail(c, http.StatusInternalServerError, err)
				return
			}
			_ = clearOHLaoRateMonitorCache(ctx, d.DB)
			c.JSON(http.StatusOK, gin.H{"data": existing})
			return
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	if err := d.DB.WithContext(ctx).Create(&row).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": row})
}

func ohlaoDeleteBusinessExternalCost(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if err := d.DB.WithContext(ctx).Delete(&storage.OHLaoBusinessExternalCost{}, id).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func ohlaoListChannelManualCosts(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	r := ohlaoBillingRangeFromQuery(c)
	channelIDs := parseChannelIDSet(c.Query("channel_ids"))
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	query := d.DB.WithContext(ctx).
		Where("cost_date >= ? and cost_date <= ?", r.StartLabel, r.EndLabel).
		Order("cost_date desc").
		Order("id desc")
	if len(channelIDs) > 0 {
		ids := make([]uint, 0, len(channelIDs))
		for id := range channelIDs {
			ids = append(ids, id)
		}
		query = query.Where("channel_id in ?", ids)
	}
	var rows []storage.OHLaoChannelManualCost
	if err := query.Find(&rows).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	total := 0.0
	for _, row := range rows {
		total += row.Amount
	}
	c.JSON(http.StatusOK, gin.H{"data": ohlaoChannelManualCostSnapshot{
		Items:      rows,
		Total:      total,
		RangeKey:   r.Key,
		RangeLabel: r.Label,
		RangeStart: r.StartLabel,
		RangeEnd:   r.EndLabel,
	}})
}

func ohlaoCreateChannelManualCost(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	var in ohlaoChannelManualCostInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.ChannelID == 0 {
		fail(c, http.StatusBadRequest, errors.New("channel_id is required"))
		return
	}
	if in.Amount <= 0 || math.IsNaN(in.Amount) || math.IsInf(in.Amount, 0) {
		fail(c, http.StatusBadRequest, errors.New("amount must be greater than 0"))
		return
	}
	costDate, ok := normalizeOHLaoExternalCostDate(in.CostDate)
	if !ok {
		fail(c, http.StatusBadRequest, errors.New("cost_date must be YYYY-MM-DD"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	channelName := ""
	var channel storage.Channel
	if err := d.DB.WithContext(ctx).First(&channel, in.ChannelID).Error; err == nil {
		channelName = channel.Name
	}
	row := storage.OHLaoChannelManualCost{
		ChannelID:   in.ChannelID,
		ChannelName: channelName,
		CostDate:    costDate,
		Amount:      in.Amount,
		Currency:    "USD",
		Note:        strings.TrimSpace(in.Note),
	}
	if err := d.DB.WithContext(ctx).Create(&row).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	_ = clearOHLaoRateMonitorCache(ctx, d.DB)
	c.JSON(http.StatusOK, gin.H{"data": row})
}

func ohlaoDeleteChannelManualCost(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if err := d.DB.WithContext(ctx).Delete(&storage.OHLaoChannelManualCost{}, id).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	_ = clearOHLaoRateMonitorCache(ctx, d.DB)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func ohlaoSaveChannelProfitReconciliation(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	var in ohlaoChannelProfitReconciliationInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.ChannelID == 0 {
		fail(c, http.StatusBadRequest, errors.New("channel_id is required"))
		return
	}
	for _, amount := range []float64{
		in.ConfirmedCost,
		in.RecordedUpstreamCost,
		in.RecordedExternalBilledCost,
		in.RecordedInternalBilledCost,
	} {
		if amount < 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
			fail(c, http.StatusBadRequest, errors.New("reconciliation amounts must be finite and non-negative"))
			return
		}
	}

	r := ohlaoBillingRangeFromQuery(c)
	if !isClosedOHLaoCalendarMonth(r) {
		fail(c, http.StatusBadRequest, errors.New("channel reconciliation requires one complete closed calendar month"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	var channel storage.Channel
	if err := d.DB.WithContext(ctx).First(&channel, in.ChannelID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusNotFound, errors.New("channel not found"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}

	values := map[string]any{
		"channel_name":                  channel.Name,
		"range_key":                     r.Key,
		"confirmed_cost":                in.ConfirmedCost,
		"recorded_upstream_cost":        in.RecordedUpstreamCost,
		"recorded_external_billed_cost": in.RecordedExternalBilledCost,
		"recorded_internal_billed_cost": in.RecordedInternalBilledCost,
		"currency":                      "USD",
		"note":                          strings.TrimSpace(in.Note),
	}
	var row storage.OHLaoChannelProfitReconciliation
	query := d.DB.WithContext(ctx).Where(
		"channel_id = ? and range_start = ? and range_end = ?",
		in.ChannelID,
		r.StartLabel,
		r.EndLabel,
	)
	if err := query.First(&row).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		row = storage.OHLaoChannelProfitReconciliation{
			ChannelID:                  in.ChannelID,
			ChannelName:                channel.Name,
			RangeKey:                   r.Key,
			RangeStart:                 r.StartLabel,
			RangeEnd:                   r.EndLabel,
			ConfirmedCost:              in.ConfirmedCost,
			RecordedUpstreamCost:       in.RecordedUpstreamCost,
			RecordedExternalBilledCost: in.RecordedExternalBilledCost,
			RecordedInternalBilledCost: in.RecordedInternalBilledCost,
			Currency:                   "USD",
			Note:                       strings.TrimSpace(in.Note),
		}
		if err := d.DB.WithContext(ctx).Create(&row).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	} else {
		if err := d.DB.WithContext(ctx).Model(&row).Updates(values).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if err := d.DB.WithContext(ctx).First(&row, row.ID).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	if err := clearOHLaoRateMonitorCache(ctx, d.DB); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": row})
}

func ohlaoDeleteChannelProfitReconciliation(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if err := d.DB.WithContext(ctx).Delete(&storage.OHLaoChannelProfitReconciliation{}, id).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if err := clearOHLaoRateMonitorCache(ctx, d.DB); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func normalizeOHLaoExternalCostDate(raw string) (string, bool) {
	loc := ohlaoBillingLocation()
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Now().In(loc).Format("2006-01-02"), true
	}
	t, ok := parseOHLaoBillingDate(raw, loc)
	if !ok {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

func ohlaoSaveBusinessAttribution(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	var in ohlaoBusinessAttributionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	signatures := normalizedBusinessAttributionSignatures(in.Signature, in.Signatures)
	if len(signatures) == 0 {
		fail(c, http.StatusBadRequest, errors.New("attribution signature is required"))
		return
	}
	kind := normalizeBusinessAttributionKind(in.AttributionKind)
	if kind == "" {
		fail(c, http.StatusBadRequest, errors.New("unsupported attribution kind"))
		return
	}
	if kind == "clear" {
		ohlaoDeleteBusinessAttributionSignatures(c, d, signatures)
		return
	}

	accountKind := normalizeBusinessAccountKind(in.AccountKind, in.BaseURL)
	classification := classifyBusinessLedger(kind, accountKind, in.ChannelID, nil, in.AccountID, in.BaseURL, in.AccountName)
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = defaultBusinessAttributionLabel(kind, in.BaseURL, in.AccountName, accountKind)
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	tx := d.DB.WithContext(ctx)
	for _, signature := range signatures {
		var existing storage.OHLaoBusinessAttribution
		err := tx.First(&existing, "signature = ?", signature).Error
		next := storage.OHLaoBusinessAttribution{
			Signature:       signature,
			AccountID:       in.AccountID,
			AccountName:     strings.TrimSpace(in.AccountName),
			BaseURL:         strings.TrimSpace(in.BaseURL),
			AccountKind:     accountKind,
			AttributionKind: kind,
			LedgerCategory:  classification.LedgerCategory,
			CostCategory:    classification.CostCategory,
			EntityKind:      classification.EntityKind,
			EntityKey:       classification.EntityKey,
			Label:           label,
			ChannelID:       in.ChannelID,
			Note:            strings.TrimSpace(in.Note),
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err := tx.Create(&next).Error; err != nil {
				fail(c, http.StatusInternalServerError, err)
				return
			}
			continue
		}
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		existing.AccountID = next.AccountID
		existing.AccountName = next.AccountName
		existing.BaseURL = next.BaseURL
		existing.AccountKind = next.AccountKind
		existing.AttributionKind = next.AttributionKind
		existing.LedgerCategory = next.LedgerCategory
		existing.CostCategory = next.CostCategory
		existing.EntityKind = next.EntityKind
		existing.EntityKey = next.EntityKey
		existing.Label = next.Label
		existing.ChannelID = next.ChannelID
		existing.Note = next.Note
		if err := tx.Save(&existing).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	_ = clearOHLaoRateMonitorCache(ctx, d.DB)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func ohlaoDeleteBusinessAttribution(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	signatures := normalizedBusinessAttributionSignatures(c.Query("signature"), nil)
	if len(signatures) == 0 {
		fail(c, http.StatusBadRequest, errors.New("attribution signature is required"))
		return
	}
	ohlaoDeleteBusinessAttributionSignatures(c, d, signatures)
}

func ohlaoDeleteBusinessAttributionSignatures(c *gin.Context, d *Deps, signatures []string) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if err := d.DB.WithContext(ctx).Where("signature in ?", signatures).Delete(&storage.OHLaoBusinessAttribution{}).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	_ = clearOHLaoRateMonitorCache(ctx, d.DB)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func clearOHLaoRateMonitorCache(ctx context.Context, opsDB *gorm.DB) error {
	if opsDB == nil {
		return nil
	}
	return opsDB.WithContext(ctx).Where("1 = 1").Delete(&storage.OHLaoRateMonitorCache{}).Error
}

func normalizedBusinessAttributionSignatures(primary string, extra []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range append([]string{primary}, extra...) {
		signature := strings.TrimSpace(value)
		if signature == "" || seen[signature] {
			continue
		}
		seen[signature] = true
		out = append(out, signature)
	}
	return out
}

func normalizeBusinessAttributionKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "api_key_url", "oauth_pool", "owned_pool", "channel", "ignore", "clear":
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		return ""
	}
}

func normalizeBusinessAccountKind(kind string, baseURL string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "api_key", "oauth":
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		if strings.TrimSpace(baseURL) != "" {
			return "api_key"
		}
		return "oauth"
	}
}

type ohlaoBusinessLedgerClass struct {
	LedgerCategory string
	CostCategory   string
	EntityKind     string
	EntityKey      string
}

func classifyBusinessLedger(kind string, accountKind string, channelID *uint, siteID *uint, accountID int64, baseURL string, accountName string) ohlaoBusinessLedgerClass {
	kind = normalizeBusinessAttributionKind(kind)
	if kind == "" || kind == "clear" {
		kind = "oauth_pool"
	}
	accountKind = normalizeBusinessAccountKind(accountKind, baseURL)
	out := ohlaoBusinessLedgerClass{
		LedgerCategory: kind,
		CostCategory:   "external_purchase",
		EntityKind:     "account",
		EntityKey:      businessAccountEntityKey(accountID, baseURL, accountName, accountKind),
	}
	switch kind {
	case "channel":
		out.CostCategory = "channel_balance"
		out.EntityKind = "channel"
		if channelID != nil && *channelID > 0 {
			out.EntityKey = fmt.Sprintf("channel:%d", *channelID)
		}
	case "api_key_url":
		out.CostCategory = "external_purchase"
		out.EntityKind = "url"
		out.EntityKey = businessURLEntityKey(baseURL, accountName)
	case "oauth_pool":
		out.CostCategory = "external_purchase"
		out.EntityKind = "oauth_account"
	case "owned_pool":
		out.CostCategory = "owned_pool_manual"
		out.EntityKind = "owned_pool_account"
		if siteID != nil && *siteID > 0 && accountID > 0 {
			out.EntityKey = fmt.Sprintf("site:%d:acct:%d", *siteID, accountID)
		}
	case "ignore":
		out.CostCategory = "none"
		out.EntityKind = "ignored"
	}
	if out.EntityKey == "" {
		out.EntityKey = businessAccountEntityKey(accountID, baseURL, accountName, accountKind)
	}
	return out
}

func businessLedgerClassFromAttribution(row storage.OHLaoBusinessAttribution) ohlaoBusinessLedgerClass {
	classification := classifyBusinessLedger(row.AttributionKind, row.AccountKind, row.ChannelID, nil, row.AccountID, row.BaseURL, row.AccountName)
	if ledger := strings.TrimSpace(row.LedgerCategory); ledger != "" {
		classification.LedgerCategory = ledger
	}
	if cost := strings.TrimSpace(row.CostCategory); cost != "" {
		classification.CostCategory = cost
	}
	if entityKind := strings.TrimSpace(row.EntityKind); entityKind != "" {
		classification.EntityKind = entityKind
	}
	if entityKey := strings.TrimSpace(row.EntityKey); entityKey != "" {
		classification.EntityKey = entityKey
	}
	return classification
}

func normalizeBusinessCostCategory(category string) string {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "channel_balance", "external_purchase", "owned_pool_manual", "manual_adjustment", "monthly_adjustment", "none":
		return strings.ToLower(strings.TrimSpace(category))
	default:
		return ""
	}
}

func businessAccountEntityKey(accountID int64, baseURL string, accountName string, accountKind string) string {
	if accountID > 0 {
		return fmt.Sprintf("acct:%d", accountID)
	}
	if key := businessURLEntityKey(baseURL, ""); key != "" {
		return key
	}
	name := strings.ToLower(strings.TrimSpace(accountName))
	if name != "" {
		return strings.ToLower(strings.TrimSpace(accountKind)) + ":" + name
	}
	return ""
}

func businessURLEntityKey(baseURL string, fallback string) string {
	value := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if value == "" {
		value = strings.ToLower(strings.TrimRight(strings.TrimSpace(fallback), "/"))
	}
	if value == "" {
		return ""
	}
	return "url:" + value
}

func defaultBusinessAttributionLabel(kind string, baseURL string, accountName string, accountKind string) string {
	if base := strings.TrimSpace(baseURL); base != "" {
		return base
	}
	if name := strings.TrimSpace(accountName); name != "" {
		return name
	}
	switch kind {
	case "api_key_url":
		return "API KEY / URL"
	case "oauth_pool":
		return "OAuth账号集合"
	case "owned_pool":
		return "自建号池"
	case "channel":
		return "指定渠道"
	case "ignore":
		return "忽略"
	default:
		if accountKind == "api_key" {
			return "API KEY / URL"
		}
		return "OAuth账号集合"
	}
}

