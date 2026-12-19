package storage

import (
	"testing"
	"time"
)

func TestStorageUpdatesPreserveConcurrentTelemetry(t *testing.T) {
	db := openTestDB(t)
	channels := NewChannels(db)
	sites := NewOwnedSites(db)
	captchas := NewCaptchas(db)
	pools := NewProxyPools(db)

	// 1. Channel.Update and SaveAssignment must not clobber concurrent balance/cost/error/backoff telemetry.
	ch := &Channel{
		Name:           "Chan-Concurrent",
		Type:           ChannelTypeSub2API,
		SiteURL:        "https://chan.example.com",
		Username:       "ops",
		PasswordCipher: "cipher-1",
		MonitorEnabled: true,
	}
	if err := channels.Create(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	staleCopy, err := channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("find channel: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	retryAt := now.Add(15 * time.Minute)
	if err := channels.UpdateBalance(ch.ID, 123.45, &now, "transient timeout"); err != nil {
		t.Fatalf("update balance: %v", err)
	}
	if err := channels.UpdateCosts(ch.ID, 9.5, 88.25); err != nil {
		t.Fatalf("update costs: %v", err)
	}
	if err := channels.UpdateLoginBackoff(ch.ID, 3, "auth_invalid", &retryAt, "fp-abc", "auth failed"); err != nil {
		t.Fatalf("update backoff: %v", err)
	}

	// Config edit using staleCopy (which still has nil balance/costs/backoff) must preserve telemetry.
	staleCopy.BalanceThreshold = 20
	if err := channels.Update(staleCopy); err != nil {
		t.Fatalf("channels.Update: %v", err)
	}
	afterUpdate, err := channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("reload after Update: %v", err)
	}
	if afterUpdate.BalanceThreshold != 20 {
		t.Fatalf("BalanceThreshold = %v, want 20", afterUpdate.BalanceThreshold)
	}
	if afterUpdate.LastBalance == nil || *afterUpdate.LastBalance != 123.45 {
		t.Fatalf("LastBalance clobbered: got %v, want 123.45", afterUpdate.LastBalance)
	}
	if afterUpdate.TodayCost == nil || *afterUpdate.TodayCost != 9.5 || afterUpdate.TotalCost == nil || *afterUpdate.TotalCost != 88.25 {
		t.Fatalf("costs clobbered: today=%v total=%v", afterUpdate.TodayCost, afterUpdate.TotalCost)
	}
	if afterUpdate.LoginFailCount != 3 || afterUpdate.LoginFailureKind != "auth_invalid" || afterUpdate.LastError != "auth failed" {
		t.Fatalf("backoff/error clobbered: fail=%d kind=%q err=%q", afterUpdate.LoginFailCount, afterUpdate.LoginFailureKind, afterUpdate.LastError)
	}

	// SaveAssignment on staleCopy must also preserve telemetry.
	staleCopy.SortOrder = 7
	if err := channels.SaveAssignment(staleCopy, func(*Channel, []Channel) error { return nil }); err != nil {
		t.Fatalf("SaveAssignment: %v", err)
	}
	afterAssign, err := channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("reload after SaveAssignment: %v", err)
	}
	if afterAssign.SortOrder != 7 || afterAssign.LastBalance == nil || *afterAssign.LastBalance != 123.45 || afterAssign.LoginFailCount != 3 {
		t.Fatalf("SaveAssignment clobbered telemetry: sort=%d bal=%v fail=%d", afterAssign.SortOrder, afterAssign.LastBalance, afterAssign.LoginFailCount)
	}

	// UpdatePasswordCipher only changes password_cipher without touching telemetry or config.
	if err := channels.UpdatePasswordCipher(ch.ID, "cipher-2"); err != nil {
		t.Fatalf("UpdatePasswordCipher: %v", err)
	}
	afterCipher, err := channels.FindByID(ch.ID)
	if err != nil {
		t.Fatalf("reload after UpdatePasswordCipher: %v", err)
	}
	if afterCipher.PasswordCipher != "cipher-2" || afterCipher.SortOrder != 7 || afterCipher.LastBalance == nil || *afterCipher.LastBalance != 123.45 {
		t.Fatalf("UpdatePasswordCipher unexpected state: cipher=%q sort=%d bal=%v", afterCipher.PasswordCipher, afterCipher.SortOrder, afterCipher.LastBalance)
	}

	// 2. OwnedSites.Update must preserve concurrent probe telemetry.
	site := &OwnedSite{Name: "Site-A", URL: "https://site-a.example.com", Enabled: true}
	if err := sites.Create(site); err != nil {
		t.Fatalf("create site: %v", err)
	}
	staleSite, _ := sites.FindByID(site.ID)
	code := 200
	lat := int64(42)
	if err := sites.UpdateCheck(site.ID, &code, &lat, &now, ""); err != nil {
		t.Fatalf("UpdateCheck: %v", err)
	}
	staleSite.SortOrder = 5
	if err := sites.Update(staleSite); err != nil {
		t.Fatalf("OwnedSites.Update: %v", err)
	}
	reloadedSite, _ := sites.FindByID(site.ID)
	if reloadedSite.LastStatus == nil || *reloadedSite.LastStatus != 200 || reloadedSite.LastLatencyMS == nil || *reloadedSite.LastLatencyMS != 42 {
		t.Fatalf("OwnedSites.Update clobbered probe status: status=%v lat=%v", reloadedSite.LastStatus, reloadedSite.LastLatencyMS)
	}

	// 3. Captchas.Update must preserve concurrent LastBalance/BalanceAt/BalanceError while still persisting Currency & BalanceUnit.
	capCfg := &CaptchaConfig{Name: "2Captcha-CN", Type: CaptchaTwoCaptcha, Enabled: true, Currency: "usd"}
	if err := captchas.Create(capCfg); err != nil {
		t.Fatalf("create captcha: %v", err)
	}
	staleCap, _ := captchas.FindByID(capCfg.ID)
	bal := 18.5
	if err := captchas.UpdateBalance(capCfg.ID, &bal, "usd", "", now); err != nil {
		t.Fatalf("UpdateBalance: %v", err)
	}
	staleCap.Currency = "cny"
	staleCap.BalanceUnit = "cny"
	if err := captchas.Update(staleCap); err != nil {
		t.Fatalf("Captchas.Update: %v", err)
	}
	reloadedCap, _ := captchas.FindByID(capCfg.ID)
	if reloadedCap.LastBalance == nil || *reloadedCap.LastBalance != 18.5 || reloadedCap.Currency != "cny" || reloadedCap.BalanceUnit != "cny" {
		t.Fatalf("Captchas.Update state mismatch: bal=%v cur=%q unit=%q", reloadedCap.LastBalance, reloadedCap.Currency, reloadedCap.BalanceUnit)
	}

	// 4. ProxyPools.UpdateOutlet must preserve LastIP/LastLatencyMS/LastError.
	pool := &ProxyPool{Name: "Pool-1", Provider: "custom", Enabled: true}
	if err := pools.Create(pool); err != nil {
		t.Fatalf("create pool: %v", err)
	}
	outlet := &ProxyOutlet{PoolID: pool.ID, Name: "Out-1", Protocol: "socks5", Host: "127.0.0.1", Port: 1080, Enabled: true}
	if err := pools.CreateOutlet(outlet); err != nil {
		t.Fatalf("create outlet: %v", err)
	}
	staleOutlet, _ := pools.FindOutletByID(outlet.ID)
	if err := pools.UpdateOutletCheck(outlet.ID, "203.0.113.9", &lat, now, ""); err != nil {
		t.Fatalf("UpdateOutletCheck: %v", err)
	}
	staleOutlet.Tags = "us"
	if err := pools.UpdateOutlet(staleOutlet); err != nil {
		t.Fatalf("UpdateOutlet: %v", err)
	}
	reloadedOutlet, _ := pools.FindOutletByID(outlet.ID)
	if reloadedOutlet.LastIP != "203.0.113.9" || reloadedOutlet.Tags != "us" {
		t.Fatalf("UpdateOutlet clobbered check telemetry: ip=%q tags=%q", reloadedOutlet.LastIP, reloadedOutlet.Tags)
	}
}
