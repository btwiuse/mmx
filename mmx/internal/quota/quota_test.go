package quota

import (
	"bytes"
	"strings"
	"testing"
)

func TestFmtPct(t *testing.T) {
	cases := []struct {
		in   *int
		want string
	}{
		{nil, "-"},
		{intPtr(-1), "-"},
		{intPtr(0), "0%"},
		{intPtr(74), "74%"},
		{intPtr(150), "150%"},
		{intPtr(201), "-"}, // out of [0,200] band
	}
	for _, c := range cases {
		if got := FmtPct(c.in); got != c.want {
			t.Errorf("FmtPct(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func intPtr(v int) *int { return &v }

func TestIsUnlimitedExhausted(t *testing.T) {
	if !IsUnlimited(intPtr(3)) {
		t.Error("status 3 should be unlimited")
	}
	if IsUnlimited(intPtr(1)) {
		t.Error("status 1 should not be unlimited")
	}
	if !IsExhausted(intPtr(2)) {
		t.Error("status 2 should be exhausted")
	}
	if IsExhausted(intPtr(1)) {
		t.Error("status 1 should not be exhausted")
	}
}

func TestPctBoost(t *testing.T) {
	cases := []struct {
		base, perm *int
		want       int
	}{
		{nil, nil, 0},
		{intPtr(0), nil, 0},
		{intPtr(50), nil, 50},
		{intPtr(100), intPtr(1500), 150}, // 100 * 1500/1000
		{intPtr(100), intPtr(2000), 200}, // capped at 200
	}
	for _, c := range cases {
		if got := PctBoost(c.base, c.perm); got != c.want {
			t.Errorf("PctBoost(%v, %v) = %d, want %d", c.base, c.perm, got, c.want)
		}
	}
}

func TestFmtDuration(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "now"},
		{-1000, "now"},
		{int64(1 * 60 * 1000), "1m"},                    // 1 min
		{int64(90 * 60 * 1000), "1h 30m"},               // 1.5h
		{int64(4 * 60 * 60 * 1000), "4h 0m"},            // 4h exactly
		{int64(17*60*60*1000 + 55*60*1000), "17h 55m"}, // matches live quota
	}
	for _, c := range cases {
		if got := FmtDuration(c.in); got != c.want {
			t.Errorf("FmtDuration(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFmtCurrency(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "-"},
		{"  ", "-"},
		{"0", "0"},
		{"3", "3"},
		{"3.450000000", "3.45"},
		{"3.450100000", "3.4501"},
		{"0.0000", "0"},
		{"1000", "1000"},
	}
	for _, c := range cases {
		if got := FmtCurrency(c.in); got != c.want {
			t.Errorf("FmtCurrency(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSelectUsageKind(t *testing.T) {
	if got := SelectUsageKind("sk-cp-abc"); got != KindQuota {
		t.Errorf("plain key should map to quota, got %s", got)
	}
	if got := SelectUsageKind("sk-api-abc"); got != KindAccountBalance {
		t.Errorf("secret key should map to balance, got %s", got)
	}
}

func TestEndpointURL(t *testing.T) {
	if got := EndpointURL("https://api.minimaxi.com/", KindQuota); got != "https://api.minimaxi.com/v1/token_plan/remains" {
		t.Errorf("quota URL: %s", got)
	}
	if got := EndpointURL("https://api.minimax.io", KindAccountBalance); got != "https://api.minimax.io/account/query_balance" {
		t.Errorf("balance URL: %s", got)
	}
}

func TestRenderQuotaSorted(t *testing.T) {
	resp := QuotaResponse{
		ModelRemains: []QuotaModelRemain{
			{ModelName: "video", CurrentIntervalUsageCount: 0, CurrentIntervalTotalCount: 5,
				CurrentIntervalRemainingPercent: intPtr(100), RemainsTime: int64(17 * 60 * 60 * 1000)},
			{ModelName: "general", CurrentIntervalUsageCount: 3, CurrentIntervalTotalCount: 100,
				CurrentIntervalRemainingPercent: intPtr(97), RemainsTime: int64(4 * 60 * 60 * 1000),
				CurrentWeeklyRemainingPercent: intPtr(40), WeeklyBoostPermille: intPtr(1500)},
		},
	}
	var buf bytes.Buffer
	RenderQuota(&buf, resp)
	out := buf.String()
	if !strings.Contains(out, "general") || !strings.Contains(out, "video") {
		t.Fatalf("missing rows in output:\n%s", out)
	}
	// general comes before video in our sort.
	if strings.Index(out, "general") >= strings.Index(out, "video") {
		t.Errorf("expected general before video:\n%s", out)
	}
	// Weekly percent uses boost: 40 * 1500/1000 = 60%.
	if !strings.Contains(out, "60%") {
		t.Errorf("expected boosted weekly percent in output:\n%s", out)
	}
}

func TestRenderQuotaEmpty(t *testing.T) {
	var buf bytes.Buffer
	RenderQuota(&buf, QuotaResponse{ModelRemains: nil})
	if !strings.Contains(buf.String(), "No quota data") {
		t.Errorf("missing empty notice, got %q", buf.String())
	}
}

func TestRenderQuietTabular(t *testing.T) {
	resp := QuotaResponse{
		ModelRemains: []QuotaModelRemain{
			{ModelName: "general", CurrentIntervalUsageCount: 1, CurrentIntervalTotalCount: 10,
				CurrentIntervalRemainingPercent: intPtr(90)},
			{ModelName: "video", CurrentIntervalUsageCount: 0, CurrentIntervalTotalCount: 5,
				CurrentIntervalRemainingPercent: intPtr(100)},
		},
	}
	var buf bytes.Buffer
	RenderQuiet(&buf, resp)
	out := strings.TrimSpace(buf.String())
	want := "general\t1\t10\t90%\nvideo\t0\t5\t100%"
	if out != want {
		t.Errorf("quiet output mismatch:\n got: %s\nwant: %s", out, want)
	}
}

func TestRenderBalance(t *testing.T) {
	bal := AccountBalanceResponse{
		AvailableAmount:        "12.34000",
		CashBalance:            "5.00",
		VoucherBalance:         "0",
		CreditBalance:          "7.3400",
		OwedAmount:             "0",
		BalanceAlertSwitch:     true,
		BalanceAlertThreshold:  "10",
	}
	var buf bytes.Buffer
	RenderBalance(&buf, bal)
	out := buf.String()
	for _, want := range []string{
		"Account Balance",
		"Available: 12.34",
		"Cash:      5",
		"Voucher:   0",
		"Credit:    7.34",
		"Alert:     on",
		"Threshold: 10",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}
