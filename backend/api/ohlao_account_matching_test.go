package api

import (
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestAccountKeyMatchesUpstreamKeyAfterAccountIDMigration(t *testing.T) {
	account := ohlaoAccountKeyBaseline{ID: 5910, APIKey: "  sk-migrated-account  "}
	keys := map[string]connector.APIKey{
		"sk-migrated-account": {Key: "sk-migrated-account"},
	}

	if !accountKeyMatchesUpstreamKey(account, keys) {
		t.Fatal("migrated account should match its stable upstream API key")
	}
}

func TestAccountKeyMatchesUpstreamKeyRejectsUnknownKey(t *testing.T) {
	account := ohlaoAccountKeyBaseline{ID: 5910, APIKey: "sk-unknown"}
	keys := map[string]connector.APIKey{
		"sk-current": {Key: "sk-current"},
	}

	if accountKeyMatchesUpstreamKey(account, keys) {
		t.Fatal("account with an unknown upstream key must not be matched")
	}
}
