package channel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

var ErrUnassignedKey = errors.New("当前渠道未分配此 Key")

func upstreamHosts(c *storage.Channel) map[string]bool {
	hosts := map[string]bool{}
	for _, raw := range append(storage.DecodeChannelURLAliases(c.URLAliasesJSON), c.SiteURL) {
		raw = strings.TrimSpace(raw)
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
			if p := u.Port(); p != "" && p != "443" && p != "80" {
				host += ":" + p
			}
			hosts[host] = true
		}
	}
	return hosts
}

// Compare direct keys in memory only. A user label is not an account ID.
func (s *Service) directKey(c *storage.Channel) (string, error) {
	if c.CredentialMode != storage.CredentialModeToken || c.PasswordCipher == "" {
		return "", nil
	}
	raw, err := s.Cipher.Decrypt(c.PasswordCipher)
	if err != nil {
		return "", err
	}
	var cred struct {
		Key string `json:"api_key"`
	}
	if err := json.Unmarshal([]byte(raw), &cred); err != nil {
		return "", err
	}
	return strings.TrimPrefix(strings.TrimSpace(cred.Key), "sk-"), nil
}

func (s *Service) saveAssignment(c *storage.Channel) error {
	if c.InstanceID == "" {
		c.InstanceID = "main"
	}
	direct, err := s.directKey(c)
	if err != nil {
		return err
	}
	if len(c.AssignedKeyIDs) > 0 {
		if direct != "" || c.Type == storage.ChannelTypeThirdPartyMedia || c.Type == storage.ChannelTypeOllama || c.Type == storage.ChannelTypeAPICompat || c.Type == storage.ChannelTypeThirdPartyRelay {
			return fmt.Errorf("%w: 直连时只需填写本站 API Key", ErrInvalidInput)
		}
		c.AssignedKeyIDs = slices.Clone(c.AssignedKeyIDs)
		slices.Sort(c.AssignedKeyIDs)
		c.AssignedKeyIDs = slices.Compact(c.AssignedKeyIDs)
		if c.AssignedKeyIDs[0] <= 0 || len(c.AssignedKeyIDs) > 2000 {
			return fmt.Errorf("%w: 请填写正整数 Key ID，最多 2000 个", ErrInvalidInput)
		}
	}
	err = s.Channels.SaveAssignment(c, s.checkAssignment)
	if errors.Is(err, storage.ErrKeyInUse) {
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	return err
}

func (s *Service) checkAssignment(c *storage.Channel, peers []storage.Channel) error {
	direct, err := s.directKey(c)
	if err != nil {
		return err
	}
	hosts := upstreamHosts(c)
	for i := range peers {
		p := &peers[i]
		same := false
		for h := range upstreamHosts(p) {
			if hosts[h] {
				same = true
				break
			}
		}
		if !same {
			continue
		}
		other, err := s.directKey(p)
		if err != nil {
			return err
		}
		if direct != "" && other != "" {
			if direct == other {
				return fmt.Errorf("%w: 此 API Key 已分配给另一主站", ErrInvalidInput)
			}
			continue
		}
		if direct != "" || other != "" {
			return fmt.Errorf("%w: 共用上游时请两站各用独立 API Key 直连，或分别指定管理的 Key ID", ErrInvalidInput)
		}
		if len(c.AssignedKeyIDs) == 0 || len(p.AssignedKeyIDs) == 0 {
			if c.CredentialMode == storage.CredentialModePassword && p.CredentialMode == storage.CredentialModePassword && strings.TrimSpace(c.Username) != "" && strings.TrimSpace(p.Username) != "" && !strings.EqualFold(strings.TrimSpace(c.Username), strings.TrimSpace(p.Username)) {
				continue
			}
			return fmt.Errorf("%w: 共用上游账号时请在两站分别填写本站管理的 Key ID", ErrInvalidInput)
		}
		for _, id := range c.AssignedKeyIDs {
			if p.AllowsKey(id) {
				return fmt.Errorf("%w: Key #%d 已分配给另一主站", ErrInvalidInput, id)
			}
		}
	}
	return nil
}

type loadKeyPage func(connector.APIKeyQuery) (*connector.APIKeyPage, error)

// Read unfiltered upstream pages before calculating the site's totals. Never
// hydrate a masked key outside the assignment or accept an incomplete inventory.
func assignedPage(c *storage.Channel, q connector.APIKeyQuery, load loadKeyPage) (*connector.APIKeyPage, error) {
	items := []connector.APIKey{}
	seen := map[int64]bool{}
	for page := 1; ; page++ {
		if page > 20 {
			return nil, errors.New("上游 Key 超过同步页数限制")
		}
		batch, err := load(connector.APIKeyQuery{Page: page, PageSize: 100, Search: q.Search})
		if err != nil {
			return nil, err
		}
		if batch == nil {
			return nil, errors.New("上游未返回 Key 列表")
		}
		for _, k := range batch.Items {
			if k.ID <= 0 || seen[k.ID] {
				return nil, errors.New("上游 Key ID 重复或无效")
			}
			seen[k.ID] = true
			if !c.AllowsKey(k.ID) || q.Status != "" && !strings.EqualFold(k.Status, q.Status) {
				continue
			}
			if g := q.GroupID; g != "" && !strings.EqualFold(g, k.Group) && !strings.EqualFold(g, k.GroupName) && (k.GroupID == nil || fmt.Sprint(*k.GroupID) != g) {
				continue
			}
			items = append(items, k)
		}
		if len(batch.Items) == 0 || batch.Pages > 0 && page >= batch.Pages || batch.Total > 0 && int64(len(seen)) >= batch.Total {
			if batch.Total > int64(len(seen)) {
				return nil, errors.New("上游 Key 列表不完整")
			}
			break
		}
	}
	size := q.PageSize
	if size < 1 {
		size = 20
	}
	size = min(size, 100)
	page := max(1, q.Page)
	total := len(items)
	pages := max(1, (total+size-1)/size)
	start := total
	if page <= pages {
		start = (page - 1) * size
	}
	return &connector.APIKeyPage{Page: page, PageSize: size, Pages: pages, Total: int64(total), Items: items[start:min(total, start+size)]}, nil
}

func (s *Service) createAssignedKey(ctx context.Context, c *storage.Channel, resolved *connector.Channel, conn connector.Connector, session *connector.AuthSession, req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
	// NewAPI's POST may return only success. Require a unique, new name and
	// reconcile before claiming an ID. Never repeat an uncertain creation.
	find := func() (*connector.APIKey, error) {
		page, err := conn.ListAPIKeys(ctx, resolved, session, connector.APIKeyQuery{Page: 1, PageSize: 100, Search: req.Name})
		if err != nil {
			return nil, err
		}
		if page == nil || page.Pages > 1 || page.Total > int64(len(page.Items)) {
			return nil, errors.New("请使用唯一的 Key 名称")
		}
		var match *connector.APIKey
		for i := range page.Items {
			if strings.EqualFold(strings.TrimSpace(page.Items[i].Name), strings.TrimSpace(req.Name)) {
				if match != nil {
					return nil, errors.New("上游存在同名 Key")
				}
				match = &page.Items[i]
			}
		}
		return match, nil
	}
	if c.Type == storage.ChannelTypeNewAPI {
		existing, err := find()
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return nil, errors.New("请使用未占用的 Key 名称")
		}
	}
	key, err := conn.CreateAPIKey(ctx, resolved, session, req)
	if err != nil {
		return nil, err
	}
	if (key == nil || key.ID <= 0) && c.Type == storage.ChannelTypeNewAPI {
		key, err = find()
	}
	if err != nil || key == nil || key.ID <= 0 {
		return nil, errors.New("上游已创建 Key，编号待核对，请勿重复创建")
	}
	if err := s.Channels.AppendAssignedKey(c, key.ID, s.checkAssignment); err != nil {
		return nil, fmt.Errorf("上游已创建 Key #%d，分配失败，请勿重复创建: %w", key.ID, err)
	}
	return key, nil
}
