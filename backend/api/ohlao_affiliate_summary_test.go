package api

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestNormalizeOHLaoAffiliateCode(t *testing.T) {
	for input, want := range map[string]string{
		" abcd ": "ABCD",
		"a1_b-2": "A1_B-2",
	} {
		got, ok := normalizeOHLaoAffiliateCode(input)
		if !ok || got != want {
			t.Fatalf("normalizeOHLaoAffiliateCode(%q) = %q/%v, want %q/true", input, got, ok, want)
		}
	}
	for _, input := range []string{"abc", "has space", "bad?code", ""} {
		if got, ok := normalizeOHLaoAffiliateCode(input); ok {
			t.Fatalf("normalizeOHLaoAffiliateCode(%q) = %q/true, want invalid", input, got)
		}
	}
}

func TestLoadOHLaoAffiliateSummaryCountsDistinctPaidInvitees(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`create table user_affiliates (user_id integer primary key, aff_code text not null, inviter_id integer, aff_count integer not null)`,
		`create table user_affiliate_ledger (user_id integer not null, action text not null, amount real not null, source_user_id integer)`,
		`insert into user_affiliates values (1, 'ABCD', null, 4), (2, 'TWO2', 1, 0), (3, 'THR3', 1, 0), (4, 'FOU4', 9, 0)`,
		`insert into user_affiliate_ledger values (1, 'accrue', 1.0, 2), (1, 'accrue', 0.5, 2), (1, 'accrue', 2.0, 3), (1, 'transfer', 3.5, null), (1, 'accrue', 9.0, 4)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	summary, err := loadOHLaoAffiliateSummary(context.Background(), db, "abcd")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Code != "ABCD" || summary.InvitedCount != 4 || summary.PaidInviteeCount != 2 || summary.RebateTotal != 3.5 {
		t.Fatalf("summary = %#v", summary)
	}
	if _, err := loadOHLaoAffiliateSummary(context.Background(), db, "NONE"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing code error = %v, want sql.ErrNoRows", err)
	}
}
