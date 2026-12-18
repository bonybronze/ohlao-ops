package channel

import (
	"errors"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestSiteKeyAssignments(t *testing.T) {
	s, _ := testService(t)
	a := CreateInput{Name: "shared", Type: storage.ChannelTypeNewAPI, Username: "same", Password: "test", SiteURL: "https://example.test/", URLAliases: []string{"https://alternate.test"}}
	first, err := s.Create(a)
	if err != nil {
		t.Fatal(err)
	}
	b := a
	b.InstanceID = "site:1"
	b.SiteURL = "http://ALTERNATE.test:80/"
	b.URLAliases = nil
	b.AssignedKeyIDs = []int64{2}
	if _, err := s.Create(b); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("unscoped sibling accepted", err)
	}
	ids := []int64{1, 1, 4}
	if _, err = s.Update(first.ID, UpdateInput{AssignedKeyIDs: &ids}); err != nil {
		t.Fatal(err)
	}
	other, err := s.Create(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]int64{{1}, {4, 2}, {0}, {-1}, {}} {
		if _, err := s.Update(other.ID, UpdateInput{AssignedKeyIDs: &bad}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("accepted %v: %v", bad, err)
		}
	}
	current, err := s.Channels.FindByID(other.ID)
	if err != nil || current.AllowsKey(1) || !current.AllowsKey(2) {
		t.Fatal("failed save changed assignment", err)
	}
	if _, err := s.resolveTestCredential(CreateInput{ReuseCredentialChannelID: other.ID, Type: b.Type, InstanceID: "main"}, storage.CredentialModePassword); err == nil {
		t.Fatal("reused foreign credential")
	}
	b.Name = "another"
	b.SiteURL = "https://unrelated.test"
	b.AssignedKeyIDs = []int64{1}
	if _, err := s.Create(b); err != nil {
		t.Fatal("unrelated upstream with same key id", err)
	}
}

func TestDistinctDirectKeys(t *testing.T) {
	s, _ := testService(t)
	in := CreateInput{Type: storage.ChannelTypeSub2API, Name: "direct", SiteURL: "https://upstream.test", CredentialMode: storage.CredentialModeToken, TokenCredential: `{"api_key":"sk-synthetic-A"}`}
	if _, err := s.Create(in); err != nil {
		t.Fatal(err)
	}
	in.InstanceID = "site:2"
	if _, err := s.Create(in); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("duplicate direct key accepted", err)
	}
	in.TokenCredential = `{"api_key":"sk-synthetic-B"}`
	if _, err := s.Create(in); err != nil {
		t.Fatal(err)
	}
}

func TestAssignedInventoryPagination(t *testing.T) {
	c := storage.Channel{AssignedKeyIDs: []int64{2, 3}}
	load := func(q connector.APIKeyQuery) (*connector.APIKeyPage, error) {
		if q.Status != "" || q.GroupID != "" || q.Search != "abc" {
			t.Fatal("filter sent before pagination")
		}
		id := int64(q.Page)
		return &connector.APIKeyPage{Items: []connector.APIKey{{ID: id, Status: "active", Group: "default"}}, Pages: 3, Total: 3}, nil
	}
	for page := 1; page <= 3; page++ {
		out, err := assignedPage(&c, connector.APIKeyQuery{Search: "abc", Page: page, PageSize: 1, Status: "active", GroupID: "default"}, load)
		if err != nil || out.Total != 2 || out.Pages != 2 || (page < 3 && (len(out.Items) != 1 || out.Items[0].ID != int64(page+1))) || (page == 3 && len(out.Items) > 0) {
			t.Fatal("wrong local page", page, err)
		}
	}
	for _, batch := range []*connector.APIKeyPage{nil, {Total: 3, Pages: 1, Items: []connector.APIKey{{ID: 2}}}, {Total: 2, Items: []connector.APIKey{{ID: 1}, {ID: 1}}}} {
		if _, err := assignedPage(&c, connector.APIKeyQuery{}, func(connector.APIKeyQuery) (*connector.APIKeyPage, error) { return batch, nil }); err == nil {
			t.Fatal("incomplete upstream inventory accepted")
		}
	}
}
