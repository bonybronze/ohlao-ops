package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/gin-gonic/gin"
)

type ohlaoAffiliateSummaryView struct {
	Code             string  `json:"aff_code"`
	InvitedCount     int64   `json:"invited_count"`
	PaidInviteeCount int64   `json:"paid_invitee_count"`
	RebateTotal      float64 `json:"rebate_total"`
}

func ohlaoAffiliateSummary(c *gin.Context) {
	expectedToken := config.OpsAffiliateTokenEnv()
	if expectedToken == "" {
		fail(c, http.StatusServiceUnavailable, errors.New("affiliate summary is not configured"))
		return
	}
	providedToken := strings.TrimSpace(c.GetHeader("X-Ops-Status-Token"))
	if providedToken == "" {
		providedToken = strings.TrimSpace(c.Query("token"))
	}
	if len(providedToken) != len(expectedToken) || subtle.ConstantTimeCompare([]byte(providedToken), []byte(expectedToken)) != 1 {
		fail(c, http.StatusForbidden, errors.New("forbidden"))
		return
	}

	code, ok := normalizeOHLaoAffiliateCode(c.Query("code"))
	if !ok {
		fail(c, http.StatusBadRequest, errors.New("invalid affiliate code"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	db, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	summary, err := loadOHLaoAffiliateSummary(ctx, db, code)
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, err)
		return
	}
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"data": summary})
}

func normalizeOHLaoAffiliateCode(value string) (string, bool) {
	value = strings.ToUpper(strings.TrimSpace(value))
	if len(value) < 4 || len(value) > 32 {
		return "", false
	}
	for _, char := range value {
		if (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '_' && char != '-' {
			return "", false
		}
	}
	return value, true
}

func loadOHLaoAffiliateSummary(ctx context.Context, db *sql.DB, code string) (ohlaoAffiliateSummaryView, error) {
	trimmed := strings.TrimSpace(code)
	upperCode := strings.ToUpper(trimmed)
	lowerCode := strings.ToLower(trimmed)
	var summary ohlaoAffiliateSummaryView
	err := db.QueryRowContext(ctx, `
		select
			upper(owner.aff_code),
			coalesce(owner.aff_count, 0),
			count(distinct ledger.source_user_id),
			coalesce(sum(ledger.amount), 0)
		from user_affiliates owner
		left join user_affiliate_ledger ledger
			on ledger.user_id = owner.user_id
			and ledger.action = 'accrue'
			and ledger.amount > 0
			and exists (
				select 1
				from user_affiliates invitee
				where invitee.user_id = ledger.source_user_id
					and invitee.inviter_id = owner.user_id
			)
		where owner.aff_code in ($1, $2, $3)
		group by owner.aff_code, owner.aff_count
	`, trimmed, upperCode, lowerCode).Scan(&summary.Code, &summary.InvitedCount, &summary.PaidInviteeCount, &summary.RebateTotal)
	return summary, err
}
