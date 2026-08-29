package config

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/btwiuse/mmx/mmx/internal/errs"
)

// ProbeResult describes how a region responded to an auth probe.
type ProbeResult string

const (
	ProbeAuthorized  ProbeResult = "authorized"
	ProbeUnauthorized ProbeResult = "unauthorized"
	ProbeUnreachable ProbeResult = "unreachable"
	ProbeInconclusive ProbeResult = "inconclusive"
)

// ProbeRegion probes baseURL with apiKey. The probe tries both Authorization:
// Bearer and x-api-key headers to mirror upstream's dual-style probing —
// some key types only work with one. See js/src/config/detect-region.ts.
func ProbeRegion(ctx context.Context, baseURL, apiKey string) ProbeResult {
	client := &http.Client{Timeout: 5 * time.Second}
	url := strings.TrimRight(baseURL, "/") + "/v1/token_plan/remains"

	styles := []struct {
		name string
		kv   map[string]string
	}{
		{"bearer", map[string]string{"Authorization": "Bearer " + apiKey}},
		{"x-api-key", map[string]string{"x-api-key": apiKey}},
	}

	sawNetworkFailure := false
	sawInconclusive := false

	for _, st := range styles {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			sawNetworkFailure = true
			continue
		}
		for k, v := range st.kv {
			req.Header.Set(k, v)
		}
		req.Header.Set("Content-Type", "application/json")

		res, err := client.Do(req)
		if err != nil {
			sawNetworkFailure = true
			continue
		}
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			res.Body.Close()
			continue
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			res.Body.Close()
			sawInconclusive = true
			continue
		}
		var data struct {
			BaseResp *struct {
				StatusCode int    `json:"status_code"`
				StatusMsg  string `json:"status_msg"`
			} `json:"base_resp"`
		}
		if err := json.NewDecoder(res.Body).Decode(&data); err != nil {
			res.Body.Close()
			sawInconclusive = true
			continue
		}
		res.Body.Close()
		if data.BaseResp != nil && data.BaseResp.StatusCode == 0 {
			return ProbeAuthorized
		}
		sawInconclusive = true
	}

	switch {
	case sawInconclusive:
		return ProbeInconclusive
	case sawNetworkFailure:
		return ProbeUnreachable
	}
	return ProbeUnauthorized
}

// DetectRegion tries both known regions and returns the first one that
// authorizes the key. If neither does it returns an error matching the
// upstream CLI's classify-and-report shape.
//
// Pass an explicit region via `Region(...)` when the caller has already
// chosen one; this function will skip probing in that case.
func DetectRegion(ctx context.Context, apiKey string) (Region, error) {
	var (
		lastAuth       bool
		lastNetwork    bool
		lastInconclusive bool
	)
	for _, r := range AllRegions {
		res := ProbeRegion(ctx, RegionHosts(r).API, apiKey)
		switch res {
		case ProbeAuthorized:
			return r, nil
		case ProbeUnauthorized:
			lastAuth = true
		case ProbeUnreachable:
			lastNetwork = true
		case ProbeInconclusive:
			lastInconclusive = true
		}
	}

	switch {
	case lastAuth:
		msg := "API key was rejected by all regions."
		if IsSecretKey(apiKey) {
			msg += " Check that the key is valid and belongs to an API secret key."
		} else {
			msg += " Check that the key is valid and belongs to a Token Plan."
		}
		return "", errs.New(errs.Auth, msg)
	case lastNetwork:
		return "", errs.New(errs.Network,
			"Could not reach the regional API endpoints. "+
				"Check the network or proxy, then retry or pass --region global|cn explicitly.")
	case lastInconclusive:
		return "", errs.New(errs.General,
			"Could not determine the API key region. "+
				"Retry later or pass --region global|cn explicitly.")
	}
	return "", errs.New(errs.Auth, "API key validation failed")
}
