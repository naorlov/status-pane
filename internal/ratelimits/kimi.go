package ratelimits

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	kimiDefaultBaseURL  = "https://api.kimi.com/coding/v1"
	kimiDefaultOAuthKey = "oauth/kimi-code"
)

// FetchKimi reads the signed-in account's plan quotas from the endpoint Kimi Code's own /usage
// calls, with the access token Kimi Code keeps in kimiDir; false when it can't. The token goes only
// in the request's Authorization header: never in what this returns, so not in an error either.
func FetchKimi(client *http.Client, kimiDir string, now time.Time) (Reading, bool) {
	baseURL, oauthKey := kimiProvider(filepath.Join(kimiDir, "config.toml"))
	if override := os.Getenv("KIMI_CODE_BASE_URL"); override != "" {
		baseURL = override
	}
	token := kimiAccessToken(kimiDir, oauthKey)
	if token == "" {
		return Reading{}, false
	}
	request, err := http.NewRequest(http.MethodGet, strings.TrimRight(baseURL, "/")+"/usages", nil)
	if err != nil {
		return Reading{}, false
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return Reading{}, false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Reading{}, false
	}
	var payload struct {
		Usages map[string]kimiQuota `json:"usages"`
	}
	if json.NewDecoder(response.Body).Decode(&payload) != nil {
		return Reading{}, false
	}
	reading := Reading{ReadAt: now}
	for _, window := range []struct{ key, name string }{{"limit_5h", "5h"}, {"limit_7d", "7d"}, {"limit_month_total", "1mo"}} {
		quota, ok := payload.Usages[window.key]
		resetsAt, err := time.Parse(time.RFC3339, quota.ResetTime)
		if !ok || quota.UsedRatio == nil || err != nil {
			continue
		}
		length := map[string]time.Duration{"5h": 5 * time.Hour, "7d": 7 * 24 * time.Hour}[window.name]
		if window.name == "1mo" {
			length = resetsAt.Sub(resetsAt.AddDate(0, -1, 0))
		}
		reading.Windows = append(reading.Windows, Window{window.name, length, float64(*quota.UsedRatio) * 100, resetsAt})
	}
	return reading, len(reading.Windows) > 0
}

type kimiQuota struct {
	UsedRatio *ratio `json:"used_ratio"`
	ResetTime string `json:"reset_time"`
}

// ratio is a number Kimi sends either as a number or as a string.
type ratio float64

func (r *ratio) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return err
	}
	*r = ratio(value)
	return nil
}

// kimiProvider is the base URL and OAuth key of Kimi Code's managed provider, from the
// [providers."managed:kimi-code"] tables of its config.toml, or Kimi Code's defaults.
func kimiProvider(configFile string) (baseURL, oauthKey string) {
	baseURL, oauthKey = kimiDefaultBaseURL, kimiDefaultOAuthKey
	file, err := os.Open(configFile)
	if err != nil {
		return baseURL, oauthKey
	}
	defer file.Close()
	table := ""
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			table = line
			continue
		}
		name, value, found := strings.Cut(line, "=")
		value, unquoted := strconv.Unquote(strings.TrimSpace(value))
		if !found || unquoted != nil || value == "" {
			continue
		}
		switch {
		case table == `[providers."managed:kimi-code"]` && strings.TrimSpace(name) == "base_url":
			baseURL = value
		case table == `[providers."managed:kimi-code".oauth]` && strings.TrimSpace(name) == "key":
			oauthKey = value
		}
	}
	return baseURL, oauthKey
}

// kimiAccessToken is the access token Kimi Code keeps for oauthKey, in credentials/<name>.json; "" for none.
func kimiAccessToken(kimiDir, oauthKey string) string {
	name := strings.TrimPrefix(oauthKey, "oauth/")
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(kimiDir, "credentials", name+".json"))
	if err != nil {
		return ""
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(data, &token) != nil {
		return ""
	}
	return token.AccessToken
}
