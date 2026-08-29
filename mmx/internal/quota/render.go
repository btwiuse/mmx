package quota

import (
	"fmt"
	"io"
	"sort"
)

// renderHeader is a one-line header printed above any quota / balance panel.
const renderHeader = "Token Plan Quota"

// RenderBalance writes a text summary of an AccountBalanceResponse to w.
// Mirrors mmx-cli's renderBalanceSummary.
func RenderBalance(w io.Writer, b AccountBalanceResponse) {
	fmt.Fprintln(w, "Account Balance:")
	fmt.Fprintf(w, "  Available: %s\n", FmtCurrency(b.AvailableAmount))
	fmt.Fprintf(w, "  Cash:      %s\n", FmtCurrency(b.CashBalance))
	fmt.Fprintf(w, "  Voucher:   %s\n", FmtCurrency(b.VoucherBalance))
	fmt.Fprintf(w, "  Credit:    %s\n", FmtCurrency(b.CreditBalance))
	fmt.Fprintf(w, "  Owed:      %s\n", FmtCurrency(b.OwedAmount))
	flag := "off"
	if b.BalanceAlertSwitch {
		flag = "on"
	}
	fmt.Fprintf(w, "  Alert:     %s\n", flag)
	if b.BalanceAlertThreshold != "" {
		fmt.Fprintf(w, "  Threshold: %s\n", b.BalanceAlertThreshold)
	}
}

// RenderQuota writes a simple text table for a quota response. We deliberately
// avoid ANSI colors here — the upstream CLI uses heavy coloring, but a clean
// plain table is easier to read in agents / CI / `--quiet` piping.
//
// Columns:
//   model | now→reset interval_used/total pct | week week_used/total pct_b | reset
func RenderQuota(w io.Writer, resp QuotaResponse) {
	if len(resp.ModelRemains) == 0 {
		fmt.Fprintln(w, "No quota data available.")
		return
	}
	fmt.Fprintln(w, renderHeader+":")

	// Stable order so repeated calls show the same rows.
	rows := make([]QuotaModelRemain, len(resp.ModelRemains))
	copy(rows, resp.ModelRemains)
	sort.Slice(rows, func(i, j int) bool { return rows[i].ModelName < rows[j].ModelName })

	for _, m := range rows {
		intervalUsed := m.CurrentIntervalUsageCount
		intervalTotal := m.CurrentIntervalTotalCount
		pct := FmtPct(m.CurrentIntervalRemainingPercent)
		weeklyUsed := m.CurrentWeeklyUsageCount
		weeklyTotal := m.CurrentWeeklyTotalCount
		weeklyPct := ""
		switch {
		case IsUnlimited(m.CurrentWeeklyStatus):
			weeklyPct = "∞"
		default:
			weeklyPct = fmt.Sprintf("%d%%", PctBoost(m.CurrentWeeklyRemainingPercent, m.WeeklyBoostPermille))
		}
		reset := FmtDuration(m.RemainsTime)
		weeklyReset := FmtDuration(m.WeeklyRemainsTime)

		fmt.Fprintf(w, "  %s\n", m.ModelName)
		fmt.Fprintf(w, "    interval: %d / %d   %s remaining    resets in %s\n",
			intervalUsed, intervalTotal, pct, reset)
		if IsExhausted(m.CurrentWeeklyStatus) {
			weeklyPct = "exhausted"
		}
		fmt.Fprintf(w, "    weekly:   %d / %d   %s remaining    resets in %s\n",
			weeklyUsed, weeklyTotal, weeklyPct, weeklyReset)
	}
}

// RenderQuiet writes the tab-separated form (model<TAB>used<TAB>total<TAB>pct)
// that upstream renders when --quiet is on. Convenient for piping into
// `awk` / `cut` from scripts.
func RenderQuiet(w io.Writer, resp QuotaResponse) {
	rows := make([]QuotaModelRemain, len(resp.ModelRemains))
	copy(rows, resp.ModelRemains)
	sort.Slice(rows, func(i, j int) bool { return rows[i].ModelName < rows[j].ModelName })
	for _, m := range rows {
		pct := "-"
		if m.CurrentIntervalRemainingPercent != nil {
			pct = fmt.Sprintf("%d%%", *m.CurrentIntervalRemainingPercent)
		}
		fmt.Fprintf(w, "%s\t%d\t%d\t%s\n",
			m.ModelName,
			m.CurrentIntervalUsageCount,
			m.CurrentIntervalTotalCount,
			pct)
	}
}
