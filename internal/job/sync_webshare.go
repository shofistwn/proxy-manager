package job

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"proxy-manager/internal/config"
	"proxy-manager/internal/model"
	"proxy-manager/internal/repository"
)

type WebshareProxy struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	ProxyAddress string `json:"proxy_address"`
	Port         int    `json:"port"`
	CountryCode  string `json:"country_code"`
	CityName     string `json:"city_name"`
}

type WebshareResponse struct {
	Count    int             `json:"count"`
	Next     string          `json:"next"`
	Previous string          `json:"previous"`
	Results  []WebshareProxy `json:"results"`
}

func StartWebshareSyncJob(ctx context.Context, repo repository.ProxyRepository, cfg *config.Config) {
	ticker := time.NewTicker(time.Duration(cfg.SyncIntervalHours) * time.Hour)
	defer ticker.Stop()

	// Run once on startup
	runSync(ctx, repo, cfg)

	for {
		select {
		case <-ctx.Done():
			log.Println("Webshare sync job stopped")
			return
		case <-ticker.C:
			runSync(ctx, repo, cfg)
		}
	}
}

func fetchPageWithRetry(ctx context.Context, url string, apiKey string) (*WebshareResponse, error) {
	maxRetries := 5
	backoff := 2 * time.Second
	client := &http.Client{Timeout: 30 * time.Second}

	for attempt := 1; attempt <= maxRetries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return nil, err // Fatal error creating request
		}
		req.Header.Set("Authorization", "Token "+apiKey)

		resp, err := client.Do(req)
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				var wsResp WebshareResponse
				if err := json.NewDecoder(resp.Body).Decode(&wsResp); err != nil {
					resp.Body.Close()
					return nil, fmt.Errorf("error decoding webshare response: %w", err)
				}
				resp.Body.Close()
				return &wsResp, nil
			}
			err = fmt.Errorf("webshare API returned status: %d", resp.StatusCode)
			resp.Body.Close()
		}

		// Log error and retry if not the last attempt
		log.Printf("Attempt %d/%d failed: %v. Retrying in %v...", attempt, maxRetries, err, backoff)
		if attempt == maxRetries {
			return nil, fmt.Errorf("max retries reached: %w", err)
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff):
			backoff *= 2 // Exponential backoff
		}
	}
	return nil, fmt.Errorf("unreachable")
}

func runSync(ctx context.Context, repo repository.ProxyRepository, cfg *config.Config) {
	log.Println("Starting Webshare sync...")

	url := "https://proxy.webshare.io/api/v2/proxy/list/?mode=direct&page=1&page_size=250&valid=true"
	var allProxies []*model.Proxy
	var currentProviderRefs []string

	for url != "" {
		wsResp, err := fetchPageWithRetry(ctx, url, cfg.WebshareAPIKey)
		if err != nil {
			log.Printf("Sync aborted due to fetch error: %v", err)
			return
		}

		for _, wp := range wsResp.Results {
			p := &model.Proxy{
				Provider:     "webshare",
				ProviderRef:  wp.ID,
				Username:     wp.Username,
				Password:     wp.Password,
				ProxyAddress: wp.ProxyAddress,
				Port:         wp.Port,
			}
			if wp.CountryCode != "" {
				cc := wp.CountryCode
				p.CountryCode = &cc
			}
			if wp.CityName != "" {
				cn := wp.CityName
				p.CityName = &cn
			}
			allProxies = append(allProxies, p)
			currentProviderRefs = append(currentProviderRefs, wp.ID)
		}

		url = wsResp.Next
	}

	if len(allProxies) > 0 {
		err := repo.UpsertProxies(ctx, allProxies)
		if err != nil {
			log.Printf("Error upserting proxies: %v", err)
			return
		}

		err = repo.MarkMissingProxiesPendingDelete(ctx, "webshare", currentProviderRefs)
		if err != nil {
			log.Printf("Error marking missing proxies: %v", err)
			return
		}
	}

	log.Println("Webshare sync completed successfully")
}
