package remoteacp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// QuotaWindow 表示远端 ACP 服务返回的单个模型分组用量窗口。
type QuotaWindow struct {
	Group     string
	Window    string
	Remaining float64
	ResetsAt  string
}

func normalizeQuotaWindowName(raw string) string {
	s := strings.TrimSpace(raw)
	switch strings.ToLower(s) {
	case "5h", "five_hour", "fivehour", "five-hour":
		return "fiveHour"
	case "weekly", "week", "7d", "seven_day", "sevenday":
		return "weekly"
	default:
		return s
	}
}

// FetchQuota 向远端 ACP 服务查询额度快照并转换为标准 QuotaWindow 切片。
func FetchQuota(ctx context.Context, baseURL, token string) ([]QuotaWindow, error) {
	normURL, ok := normalizeBaseURL(baseURL)
	if !ok {
		return nil, errors.New("remoteacp: invalid base URL")
	}
	tok := cleanToken(token)
	if tok == "" {
		return nil, errors.New("remoteacp: empty token")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, normURL+"/api/quota", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("User-Agent", remoteUserAgent)

	tr := newSharedTransport()
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("查询远端额度失败：%w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("查询远端额度失败（%w）", &httpStatusError{statusCode: resp.StatusCode, body: string(body)})
	}

	var payload struct {
		Groups []struct {
			Name    string `json:"name"`
			Group   string `json:"group"`
			Label   string `json:"label"`
			Buckets []struct {
				Window       string   `json:"window"`
				RemainingPct *float64 `json:"remaining_pct"`
				Remaining    *float64 `json:"remaining"`
				ResetTime    string   `json:"reset_time"`
				ResetsAt     string   `json:"resetsAt"`
				ResetAt      string   `json:"reset_at"`
			} `json:"buckets"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析远端额度响应失败：%w", err)
	}

	out := make([]QuotaWindow, 0)
	for _, g := range payload.Groups {
		groupName := firstNonEmpty(g.Name, g.Group, g.Label)
		for _, b := range g.Buckets {
			var pct float64
			if b.RemainingPct != nil {
				pct = *b.RemainingPct
			} else if b.Remaining != nil {
				pct = *b.Remaining
			}
			pct = math.Max(0, math.Min(100, pct))
			resets := firstNonEmpty(b.ResetTime, b.ResetsAt, b.ResetAt)
			out = append(out, QuotaWindow{
				Group:     groupName,
				Window:    normalizeQuotaWindowName(b.Window),
				Remaining: pct,
				ResetsAt:  resets,
			})
		}
	}
	return out, nil
}
