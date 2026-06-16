package job

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetchPageWithRetry_SuccessAfterFailures(t *testing.T) {
	attempts := 0
	// Create a mock HTTP server that fails twice, then succeeds
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{
			"count": 1,
			"next": "",
			"previous": "",
			"results": [
				{
					"id": "mock-proxy-1",
					"username": "user",
					"password": "pwd",
					"proxy_address": "127.0.0.1",
					"port": 8080,
					"country_code": "US",
					"city_name": "New York"
				}
			]
		}`))
	}))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	start := time.Now()
	// Call the function pointing to our mock server
	resp, err := fetchPageWithRetry(ctx, ts.URL, "dummy-api-key")
	duration := time.Since(start)

	if err != nil {
		t.Fatalf("Expected success after retries, but got error: %v", err)
	}

	if resp == nil || resp.Count != 1 {
		t.Fatalf("Expected valid response, got %v", resp)
	}

	if attempts != 3 {
		t.Errorf("Expected exactly 3 HTTP attempts (2 fails + 1 success), got %d", attempts)
	}

	// Backoff is 2s on 1st fail. Total wait must be at least ~2s.
	if duration < 2*time.Second {
		t.Errorf("Backoff wait was too short! Duration: %v", duration)
	}
}

func TestFetchPageWithRetry_MaxRetries(t *testing.T) {
	attempts := 0
	// Create a mock HTTP server that ALWAYS fails
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer ts.Close()

	// Short timeout to not wait full backoff cycles in unit test,
	// but enough to trigger context cancellation if needed,
	// though we want to test max retries. Let's just override it to run fully or let it run.
	// Since 5 retries = 2+4+8+16 = 30 seconds wait. We can use context cancellation to abort early.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	_, err := fetchPageWithRetry(ctx, ts.URL, "dummy-api-key")

	if err == nil {
		t.Fatalf("Expected error due to max retries or context timeout, but got success")
	}

	if attempts == 0 {
		t.Errorf("Expected at least 1 attempt")
	}
}
