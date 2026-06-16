package job

import (
	"context"
	"log"
	"time"

	"proxy-manager/internal/repository"
)

func StartAutoExpiryJob(ctx context.Context, repo repository.ProxyRepository, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("Auto-expiry job stopped")
			return
		case <-ticker.C:
			// Execute expire leases
			if err := repo.ExpireLeases(ctx); err != nil {
				log.Printf("Error expiring leases: %v\n", err)
			}
		}
	}
}
