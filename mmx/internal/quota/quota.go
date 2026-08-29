// Package quota models Token Plan and Account Balance quota responses and
// fetches them from the MiniMax API. Mirrors mmx-cli/src/types/api.ts
// (QuotaResponse / QuotaModelRemain) and src/output/{balance,quota-table,usage}.ts.
package quota

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/btwiuse/mmx/mmx/internal/config"
	"github.com/btwiuse/mmx/mmx/internal/errs"
	"github.com/btwiuse/mmx/mmx/internal/httpclient"
)

// BaseResp is the standard envelope some endpoints return alongside the
// specific payload. A non-zero `StatusCode` (typically `0`) means success.
type BaseResp struct {
	StatusCode int    `json:"status_code"`
	StatusMsg  string `json:"status_msg"`
}

// QuotaResponse is what /v1/token_plan/remains returns for Token Plan keys.
type QuotaResponse struct {
	ModelRemains []QuotaModelRemain `json:"model_remains"`
	BaseResp     *BaseResp          `json:"base_resp,omitempty"`
}

// QuotaModelRemain describes a single model bucket in the quota response.
// Numeric fields use *float64 because the server sometimes omits them; the
// pointers let callers distinguish "0" from "missing".
type QuotaModelRemain struct {
	ModelName                        string  `json:"model_name"`
	StartTime                        int64   `json:"start_time"`
	EndTime                          int64   `json:"end_time"`
	RemainsTime                      int64   `json:"remains_time"`
	CurrentIntervalTotalCount        int64   `json:"current_interval_total_count"`
	CurrentIntervalUsageCount        int64   `json:"current_interval_usage_count"`
	CurrentIntervalRemainingPercent  *int    `json:"current_interval_remaining_percent,omitempty"`
	CurrentIntervalStatus            *int    `json:"current_interval_status,omitempty"`
	CurrentWeeklyTotalCount          int64   `json:"current_weekly_total_count"`
	CurrentWeeklyUsageCount          int64   `json:"current_weekly_usage_count"`
	CurrentWeeklyRemainingPercent    *int    `json:"current_weekly_remaining_percent,omitempty"`
	CurrentWeeklyStatus              *int    `json:"current_weekly_status,omitempty"`
	WeeklyBoostPermille              *int    `json:"weekly_boost_permille,omitempty"`
	WeeklyStartTime                  int64   `json:"weekly_start_time"`
	WeeklyEndTime                    int64   `json:"weekly_end_time"`
	WeeklyRemainsTime                int64   `json:"weekly_remains_time"`
}

// AccountBalanceResponse is what /account/query_balance returns for
// secret-style API keys (sk-api-…). All numeric fields are strings because
// the server returns them as decimal strings with arbitrary precision.
type AccountBalanceResponse struct {
	AvailableAmount     string  `json:"available_amount"`
	CashBalance         string  `json:"cash_balance"`
	VoucherBalance      string  `json:"voucher_balance"`
	CreditBalance       string  `json:"credit_balance"`
	OwedAmount          string  `json:"owed_amount"`
	BalanceAlertSwitch  bool    `json:"balance_alert_switch"`
	BalanceAlertThreshold string `json:"balance_alert_threshold"`
	BaseResp            *BaseResp `json:"base_resp,omitempty"`
}

// UsageKind tags which endpoint to call.
type UsageKind string

const (
	KindAccountBalance UsageKind = "account-balance"
	KindQuota          UsageKind = "quota"
)

// SelectUsageKind returns the endpoint to call for the given credential.
// Mirrors mmx-cli's selectUsageEndpoint() logic: secret keys (sk-api-…) go
// to /account/query_balance; everything else hits /v1/token_plan/remains.
func SelectUsageKind(apiKey string) UsageKind {
	if config.IsSecretKey(apiKey) {
		return KindAccountBalance
	}
	return KindQuota
}

// EndpointURL builds the absolute URL for a kind.
func EndpointURL(baseURL string, kind UsageKind) string {
	base := strings.TrimRight(baseURL, "/")
	switch kind {
	case KindAccountBalance:
		return base + "/account/query_balance"
	case KindQuota:
		return base + "/v1/token_plan/remains"
	}
	return base
}

// Fetch retrieves quota / balance for the given credential and returns the
// decoded body. cfg may be nil — it's only consulted for verbose logging and
// output mode, not for the call itself.
func Fetch(ctx context.Context, cfg *config.Resolved) (interface{}, error) {
	if cfg == nil {
		return nil, errs.New(errs.General, "missing config in quota.Fetch")
	}
	apiKey := cfg.EffectiveToken()
	if apiKey == "" {
		return nil, errs.New(errs.Auth,
			"no credentials configured; run `mmx auth login` first")
	}
	kind := SelectUsageKind(apiKey)
	url := EndpointURL(cfg.BaseURL, kind)
	client := httpclient.New(cfg)

	// The /account/query_balance endpoint needs x-api-key auth even with a
	// secret key. The /v1/token_plan/remains endpoint accepts Bearer (and
	// also x-api-key). We let Client default; the dual-style probe in
	// auth is the source of truth for which works.
	switch kind {
	case KindAccountBalance:
		var out AccountBalanceResponse
		if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{
			URL: url, AuthStyle: "x-api-key",
		}, &out); err != nil {
			return nil, err
		}
		return out, nil
	default:
		var out QuotaResponse
		if err := client.RequestJSON(ctx, cfg, httpclient.RequestOptions{URL: url}, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
}

// FmtCurrency renders a decimal string without losing the server's precision.
// The server returns values like "3.4512000000" — strip trailing zeros for
// readability while keeping the underlying numeric form when shorter.
func FmtCurrency(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" {
		return "0"
	}
	return s
}

// FmtDuration formats milliseconds as the upstream renderer's "Hh Mm" form.
func FmtDuration(ms int64) string {
	if ms <= 0 {
		return "now"
	}
	hours := ms / int64(time.Hour/time.Millisecond)
	minutes := (ms % int64(time.Hour/time.Millisecond)) / int64(time.Minute/time.Millisecond)
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

// FmtPct renders an optional percent pointer. We render "-" when the field
// is absent or out of [0,200] so a null gauge doesn't look alarming.
func FmtPct(p *int) string {
	if p == nil {
		return "-"
	}
	if *p < 0 || *p > 200 {
		return "-"
	}
	return fmt.Sprintf("%d%%", *p)
}

// PctBoost returns the boosted weekly percentage. Permille is thousandths,
// so 1500 ⇒ display 150%. We cap at 200% so the printed gauge stays sane.
func PctBoost(base *int, permille *int) int {
	if base == nil {
		return 0
	}
	if permille == nil {
		return *base
	}
	boosted := (*base) * (*permille) / 1000
	if boosted > 200 {
		return 200
	}
	return boosted
}

// IsUnlimited reports whether the server marked this model as unlimited
// (`current_weekly_status == 3`).
func IsUnlimited(s *int) bool {
	return s != nil && *s == 3
}

// IsExhausted reports whether the model has run out of capacity
// (`current_weekly_status == 2`).
func IsExhausted(s *int) bool {
	return s != nil && *s == 2
}

// _ = http.MethodGet — kept stable while we add streaming/long-poll later.
var _ = http.MethodGet
