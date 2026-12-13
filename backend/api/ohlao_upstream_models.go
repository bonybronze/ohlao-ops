package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func registerUpstreamModels(g *gin.RouterGroup, d *Deps) {
	g.POST("/ohlao/upstream-models/sync", func(c *gin.Context) { ohlaoSyncUpstreamModels(c, d) })
	g.GET("/ohlao/upstream-models", func(c *gin.Context) { ohlaoListUpstreamModels(c, d) })
	g.GET("/ohlao/upstream-models/groups", func(c *gin.Context) { ohlaoUpstreamModelGroups(c, d) })
}

type upstreamModelSyncItem struct {
	ChannelID   uint   `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	Supported   bool   `json:"supported"`
	Groups      int    `json:"groups"`
	Models      int    `json:"models"`
	Error       string `json:"error,omitempty"`
}

type upstreamModelSyncResult struct {
	OK      int                     `json:"ok"`
	Failed  int                     `json:"failed"`
	Saved   int                     `json:"saved"`
	Items   []upstreamModelSyncItem `json:"items"`
	Elapsed string                  `json:"elapsed"`
}

func ohlaoSyncUpstreamModels(c *gin.Context, d *Deps) {
	if d == nil || d.Channels == nil || d.ChannelSvc == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	started := time.Now()
	channelIDs := parseOHLaoChannelIDs(c.Query("channel_ids"))
	channels, err := d.Channels.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	out := upstreamModelSyncResult{Items: []upstreamModelSyncItem{}}
	for i := range channels {
		channel := channels[i]
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		item := upstreamModelSyncItem{ChannelID: channel.ID, ChannelName: channel.Name}
		conn, connErr := connector.For(connector.ChannelType(channel.Type))
		if connErr != nil {
			item.Error = connErr.Error()
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}
		if _, ok := conn.(connector.ModelPlazaGetter); !ok {
			item.Error = "connector does not support model plaza"
			out.Items = append(out.Items, item)
			continue
		}
		item.Supported = true
		plaza, syncErr := ohlaoFetchModelPlaza(c.Request.Context(), d, &channel)
		if syncErr != nil {
			item.Error = syncErr.Error()
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}
		rows := buildUpstreamModelRows(channel, plaza)
		if saveErr := d.UpstreamModels.ReplaceChannel(channel.ID, rows); saveErr != nil {
			item.Error = saveErr.Error()
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}
		item.Groups = plaza.Groups
		item.Models = len(rows)
		out.OK++
		out.Saved += len(rows)
		out.Items = append(out.Items, item)
	}
	out.Elapsed = time.Since(started).Round(time.Millisecond).String()
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoFetchModelPlaza(ctx context.Context, d *Deps, channel *storage.Channel) (*connector.ModelPlazaResult, error) {
	channelCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	resolved, conn, err := channelservice.PrepareConnector(channelCtx, d.ChannelSvc, channel)
	if err != nil {
		return nil, err
	}
	getter, ok := conn.(connector.ModelPlazaGetter)
	if !ok {
		return nil, errors.New("connector does not support model plaza")
	}
	session, err := d.ChannelSvc.EnsureSession(channelCtx, channel, resolved, conn)
	if err != nil {
		return nil, err
	}
	return getter.GetModelPlaza(channelCtx, resolved, session)
}

func buildUpstreamModelRows(channel storage.Channel, plaza *connector.ModelPlazaResult) []storage.UpstreamModel {
	if plaza == nil || len(plaza.Items) == 0 {
		return nil
	}
	now := time.Now()
	rows := make([]storage.UpstreamModel, 0, len(plaza.Items))
	seen := make(map[string]bool, len(plaza.Items))
	for _, item := range plaza.Items {
		key := item.GroupName + "\x00" + item.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, storage.UpstreamModel{
			ChannelID:       channel.ID,
			ChannelName:     channel.Name,
			SiteURL:         channel.SiteURL,
			GroupName:       item.GroupName,
			GroupID:         item.GroupID,
			ModelName:       item.Name,
			Platform:        item.Platform,
			Description:     item.Description,
			Vendor:          item.Vendor,
			BillingMode:     item.BillingMode,
			BillingExpr:     item.BillingExpr,
			Endpoints:       joinOHLaoList(item.Endpoints),
			Groups:          joinOHLaoList(item.Groups),
			InputPrice:      item.InputPrice,
			OutputPrice:     item.OutputPrice,
			CacheReadPrice:  item.CacheReadPrice,
			CacheWritePrice: item.CacheWritePrice,
			PerRequestPrice: item.PerRequestPrice,
			ModelRatio:      item.ModelRatio,
			CompletionRatio: item.CompletionRatio,
			ModelPrice:      item.ModelPrice,
			QuotaType:       item.QuotaType,
			PricingJSON:     encodeOHLaoJSON(item.Pricing),
			OfficialJSON:    encodeOHLaoJSON(item.Official),
			RawJSON:         encodeOHLaoJSON(item.Raw),
			FetchedAt:       now,
		})
	}
	return rows
}

func ohlaoListUpstreamModels(c *gin.Context, d *Deps) {
	if d == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	filter := storage.UpstreamModelFilter{
		ChannelID: parseOHLaoUint(c.Query("channel_id")),
		Group:     c.Query("group"),
		Query:     c.Query("q"),
		Vendor:    c.Query("vendor"),
		Limit:     int(parseOHLaoUint(c.Query("limit"))),
		Offset:    int(parseOHLaoUint(c.Query("offset"))),
	}
	rows, total, err := d.UpstreamModels.List(filter)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": rows, "total": total}})
}

func ohlaoUpstreamModelGroups(c *gin.Context, d *Deps) {
	if d == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	channelID := parseOHLaoUint(c.Query("channel_id"))
	groups, err := d.UpstreamModels.GroupSummary(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	vendors, err := d.UpstreamModels.VendorSummary(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"groups": groups, "vendors": vendors}})
}

func parseOHLaoChannelIDs(raw string) map[uint]bool {
	out := map[uint]bool{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			out[uint(id)] = true
		}
	}
	return out
}

func parseOHLaoUint(raw string) uint {
	if id, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64); err == nil {
		return uint(id)
	}
	return 0
}

func joinOHLaoList(values []string) string {
	if len(values) == 0 {
		return ""
	}
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	return strings.Join(cleaned, ",")
}

func encodeOHLaoJSON(value map[string]any) string {
	if value == nil {
		return ""
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}
