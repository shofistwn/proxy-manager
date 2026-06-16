package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

const baseURL = "http://localhost:8080"

var (
	apiKey string
	dbURL  string
	db     *sql.DB
	client *http.Client
)

func init() {
	client = &http.Client{Timeout: 10 * time.Second}
}

type LeaseRequest struct {
	CountryCode string `json:"country_code,omitempty"`
	TTLSeconds  int    `json:"ttl_seconds,omitempty"`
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
		CountryCode  string `json:"country_code"`
	} `json:"proxy"`
	Message string `json:"message"`
}

func doLease(reqData LeaseRequest, authKey string) (*LeaseResponse, int) {
	reqBody, _ := json.Marshal(reqData)
	req, _ := http.NewRequest("POST", baseURL+"/v1/proxies/lease", bytes.NewBuffer(reqBody))
	req.Header.Set("Authorization", "Bearer "+authKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		fmt.Println("HTTP error:", err)
		return nil, 0
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var r LeaseResponse
	_ = json.Unmarshal(body, &r)
	return &r, resp.StatusCode
}

func doRelease(leaseID string, authKey string) int {
	reqData := ReleaseRequest{LeaseID: leaseID}
	reqBody, _ := json.Marshal(reqData)

	req, _ := http.NewRequest("POST", baseURL+"/v1/proxies/release", bytes.NewBuffer(reqBody))
	req.Header.Set("Authorization", "Bearer "+authKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func checkTotalProxies() int {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM proxies").Scan(&count)
	if err != nil {
		return -1
	}
	return count
}

func setPendingDelete(leaseID string) error {
	_, err := db.Exec("UPDATE proxies SET pending_delete = true WHERE lease_id = $1", leaseID)
	return err
}

func main() {
	if err := godotenv.Load(".env"); err != nil {
		fmt.Println("No .env file found")
	}
	apiKey = os.Getenv("INTERNAL_API_KEY")
	dbURL = os.Getenv("DATABASE_URL")

	var err error
	db, err = sql.Open("postgres", dbURL)
	if err != nil {
		panic(err)
	}
	defer db.Close()

	fmt.Println("=== PROXY MANAGER LOGIC TESTS ===")

	// Reset any stuck leases
	db.Exec("UPDATE proxies SET in_use=false, lease_id=NULL, lease_expires_at=NULL")
	time.Sleep(500 * time.Millisecond)

	// Scenario 1: Security Test (401 Unauthorized)
	fmt.Println("\n[Scenario 1] Security Test (401 Unauthorized)")
	_, code := doLease(LeaseRequest{}, "wrong_key")
	if code == 401 {
		fmt.Println("✅ Passed: Wrong key returned 401")
	} else {
		fmt.Printf("❌ Failed: Expected 401, got %d\n", code)
	}

	code2 := doRelease("fake-id", "wrong_key")
	if code2 == 401 {
		fmt.Println("✅ Passed: Release with wrong key returned 401")
	} else {
		fmt.Printf("❌ Failed: Expected 401, got %d\n", code2)
	}

	// Scenario 2: Fallback Country Code
	fmt.Println("\n[Scenario 2] Fallback Country Code")
	r, _ := doLease(LeaseRequest{CountryCode: "XX"}, apiKey)
	if r != nil && r.Success {
		fmt.Printf("✅ Passed: Fallback successful. Requested 'XX', got proxy from '%s'\n", r.Proxy.CountryCode)
		doRelease(r.LeaseID, apiKey)
	} else {
		fmt.Println("❌ Failed: Fallback did not return a proxy")
	}

	// Scenario 3: LRU (Least Recently Used) Validation
	fmt.Println("\n[Scenario 3] LRU Validation")
	// Lease ALL available proxies first to empty the pool
	var allProxies []*LeaseResponse
	for {
		r, _ := doLease(LeaseRequest{}, apiKey)
		if r == nil || !r.Success {
			break
		}
		allProxies = append(allProxies, r)
	}

	if len(allProxies) >= 2 {
		proxyA := allProxies[0]
		proxyB := allProxies[1]

		// Release A first
		doRelease(proxyA.LeaseID, apiKey)
		time.Sleep(1 * time.Second) // Ensure A's last_used_at is strictly older
		// Release B second
		doRelease(proxyB.LeaseID, apiKey)
		time.Sleep(1 * time.Second)

		// Now pool only has A and B free. A was released first, so A has older last_used_at.
		// Lease C, should be A again
		rC, _ := doLease(LeaseRequest{}, apiKey)
		if rC != nil && rC.Success && rC.Proxy.ProxyAddress == proxyA.Proxy.ProxyAddress && rC.Proxy.Port == proxyA.Proxy.Port {
			fmt.Println("✅ Passed: LRU correctly picked the proxy that was released first")
		} else if rC != nil && rC.Success {
			fmt.Printf("❌ Failed: LRU picked wrong proxy. Expected %s:%d, got %s:%d\n", proxyA.Proxy.ProxyAddress, proxyA.Proxy.Port, rC.Proxy.ProxyAddress, rC.Proxy.Port)
		} else {
			fmt.Println("❌ Failed: LRU did not return any proxy")
		}

		if rC != nil && rC.Success {
			doRelease(rC.LeaseID, apiKey)
		}
		// Cleanup: release all other leased proxies
		for i := 2; i < len(allProxies); i++ {
			doRelease(allProxies[i].LeaseID, apiKey)
		}
	} else {
		fmt.Println("⚠️ Cannot run LRU test, not enough proxies")
		// cleanup if any
		for _, p := range allProxies {
			doRelease(p.LeaseID, apiKey)
		}
	}

	// Scenario 4: Pending Delete via Release
	fmt.Println("\n[Scenario 4] Pending Delete via Release API")
	initialCount := checkTotalProxies()

	rPending, _ := doLease(LeaseRequest{}, apiKey)
	if rPending != nil && rPending.Success {
		err := setPendingDelete(rPending.LeaseID)
		if err == nil {
			doRelease(rPending.LeaseID, apiKey)
			time.Sleep(500 * time.Millisecond) // let db settle
			newCount := checkTotalProxies()
			if newCount == initialCount-1 {
				fmt.Printf("✅ Passed: Proxy was successfully deleted from database upon release (Count: %d -> %d)\n", initialCount, newCount)
			} else {
				fmt.Printf("❌ Failed: Proxy was NOT deleted. Count: %d -> %d\n", initialCount, newCount)
			}
		} else {
			fmt.Println("⚠️ Failed to set pending_delete in DB:", err)
		}
	}

	// Scenario 5: Pending Delete via Auto-Expiry
	fmt.Println("\n[Scenario 5] Pending Delete via Auto-Expiry Job")
	initialCount2 := checkTotalProxies()

	rAuto, _ := doLease(LeaseRequest{TTLSeconds: 2}, apiKey)
	if rAuto != nil && rAuto.Success {
		err := setPendingDelete(rAuto.LeaseID)
		if err == nil {
			fmt.Println("Waiting for 4 seconds for Auto-Expiry job to trigger...")
			time.Sleep(4 * time.Second)
			newCount2 := checkTotalProxies()
			if newCount2 == initialCount2-1 {
				fmt.Printf("✅ Passed: Proxy was successfully deleted by Auto-Expiry job (Count: %d -> %d)\n", initialCount2, newCount2)
			} else {
				fmt.Printf("❌ Failed: Proxy was NOT deleted. Count: %d -> %d\n", initialCount2, newCount2)
			}
		} else {
			fmt.Println("⚠️ Failed to set pending_delete in DB:", err)
		}
	}

	// Scenario 6: Healthcheck Validation
	fmt.Println("\n[Scenario 6] Healthcheck Validation")
	req, _ := http.NewRequest("GET", baseURL+"/health", nil)
	resp, err := client.Do(req)
	if err != nil {
		fmt.Println("❌ Failed: Could not reach /health endpoint")
	} else {
		defer resp.Body.Close()
		if resp.StatusCode == 200 {
			fmt.Println("✅ Passed: /health endpoint returned 200 OK")
		} else {
			fmt.Printf("❌ Failed: /health returned %d\n", resp.StatusCode)
		}
	}
}
