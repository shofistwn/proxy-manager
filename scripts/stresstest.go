package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	baseURL = "http://localhost:8080"
	apiKey  = "your_internal_api_secret_key_here"
)

type LeaseRequest struct {
	TTLSeconds int `json:"ttl_seconds,omitempty"`
}

type ReleaseRequest struct {
	LeaseID string `json:"lease_id"`
}

type LeaseResponse struct {
	Success bool   `json:"success"`
	LeaseID string `json:"lease_id"`
	Proxy   *struct {
		ProxyAddress string `json:"proxy_address"`
		Port         int    `json:"port"`
	} `json:"proxy"`
	Message string `json:"message"`
}

type StatsResponse struct {
	Total int `json:"total"`
	InUse int `json:"in_use"`
	Free  int `json:"free"`
}

var client *http.Client

func init() {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 200
	t.MaxConnsPerHost = 200
	t.MaxIdleConnsPerHost = 200
	client = &http.Client{Timeout: 10 * time.Second, Transport: t}
}

func main() {
	fmt.Println("=== PROXY MANAGER COMPREHENSIVE STRESS TEST ===")

	// Wait for server to be fully ready
	time.Sleep(1 * time.Second)

	// 1. Scenario: The Stampede
	fmt.Println("\n[Scenario 1] The Stampede (100 concurrent leases)")
	testStampede(100)

	// 2. Scenario: Ping-Pong
	fmt.Println("\n[Scenario 2] Ping-Pong (Rapid Lease & Release x 100)")
	testPingPong(100)

	// 3. Scenario: Auto-Expiry
	fmt.Println("\n[Scenario 3] Auto-Expiry (TTL = 2s)")
	testAutoExpiry()

	// 4. Scenario: Chaos Mode
	fmt.Println("\n[Scenario 4] Chaos Mode (Lease/Release/Stats mix x 100)")
	testChaosMode(100)
}

func doLease(ttl int) (*LeaseResponse, error) {
	reqBody := []byte("{}")
	if ttl > 0 {
		reqData := LeaseRequest{TTLSeconds: ttl}
		reqBody, _ = json.Marshal(reqData)
	}

	req, _ := http.NewRequest("POST", baseURL+"/v1/proxies/lease", bytes.NewBuffer(reqBody))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var r LeaseResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("decode error: %v", string(body))
	}
	return &r, nil
}

func doRelease(leaseID string) error {
	reqData := ReleaseRequest{LeaseID: leaseID}
	reqBody, _ := json.Marshal(reqData)

	req, _ := http.NewRequest("POST", baseURL+"/v1/proxies/release", bytes.NewBuffer(reqBody))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func doStats() (*StatsResponse, error) {
	req, _ := http.NewRequest("GET", baseURL+"/v1/proxies/stats", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var r StatsResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("decode error")
	}
	return &r, nil
}

func testStampede(concurrency int) {
	var wg sync.WaitGroup
	var startWg sync.WaitGroup
	wg.Add(concurrency)
	startWg.Add(1)

	results := make(chan *LeaseResponse, concurrency)
	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			startWg.Wait()
			r, err := doLease(0)
			if err != nil {
				results <- &LeaseResponse{Success: false, Message: err.Error()}
				return
			}
			results <- r
		}()
	}

	time.Sleep(100 * time.Millisecond)
	startWg.Done()
	wg.Wait()
	close(results)

	successCount := 0
	leasedProxies := make(map[string]bool)
	var leasedIDs []string

	for r := range results {
		if r.Success && r.Proxy != nil {
			successCount++
			proxyKey := fmt.Sprintf("%s:%d", r.Proxy.ProxyAddress, r.Proxy.Port)
			if leasedProxies[proxyKey] {
				fmt.Printf("❌ CRITICAL: Race condition detected for %s\n", proxyKey)
			}
			leasedProxies[proxyKey] = true
			leasedIDs = append(leasedIDs, r.LeaseID)
		}
	}

	fmt.Printf("✅ Leased: %d/%d (Unique: %d)\n", successCount, concurrency, len(leasedProxies))

	// Release them all for the next test
	for _, id := range leasedIDs {
		_ = doRelease(id)
	}
}

func testPingPong(iterations int) {
	var wg sync.WaitGroup
	wg.Add(iterations)

	for i := 0; i < iterations; i++ {
		go func() {
			defer wg.Done()
			r, err := doLease(0)
			if err == nil && r.Success {
				time.Sleep(10 * time.Millisecond)
				_ = doRelease(r.LeaseID)
			}
		}()
	}
	wg.Wait()
	fmt.Println("✅ Ping-Pong test completed without deadlocks.")
}

func testAutoExpiry() {
	statsBefore, _ := doStats()
	if statsBefore == nil {
		fmt.Println("⚠️ Failed to get stats before test")
		return
	}
	fmt.Printf("Before TTL Test: Free=%d, InUse=%d\n", statsBefore.Free, statsBefore.InUse)

	r, err := doLease(2)
	if err != nil || !r.Success {
		fmt.Println("⚠️ Could not get lease for Auto-Expiry test (maybe pool is empty)")
		return
	}
	fmt.Printf("Leased proxy %s:%d with TTL=2s. Waiting for 5s...\n", r.Proxy.ProxyAddress, r.Proxy.Port)

	// Wait for TTL (2s) + Job Interval + Buffer (total ~5 seconds)
	time.Sleep(5 * time.Second)

	statsAfter, _ := doStats()
	if statsAfter == nil {
		fmt.Println("⚠️ Failed to get stats after test")
		return
	}
	fmt.Printf("After 5s: Free=%d, InUse=%d\n", statsAfter.Free, statsAfter.InUse)

	if statsAfter.Free >= statsBefore.Free {
		fmt.Println("✅ Auto-Expiry works!")
	} else {
		fmt.Println("❌ Auto-Expiry failed, proxy is still stuck in use.")
	}
}

func testChaosMode(concurrency int) {
	var wg sync.WaitGroup
	wg.Add(concurrency)

	for i := 0; i < concurrency; i++ {
		go func(id int) {
			defer wg.Done()
			if id%3 == 0 {
				_, _ = doStats()
			} else if id%2 == 0 {
				r, _ := doLease(0)
				if r != nil && r.Success {
					time.Sleep(50 * time.Millisecond)
					_ = doRelease(r.LeaseID)
				}
			} else {
				_ = doRelease("fake-uuid-1234") // testing idempotent release
			}
		}(i)
	}
	wg.Wait()
	fmt.Println("✅ Chaos mode completed.")
}
