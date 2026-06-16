package service

import (
	"context"
	"time"

	"github.com/google/uuid"
	"proxy-manager/internal/config"
	"proxy-manager/internal/model"
	"proxy-manager/internal/repository"
)

type ProxyService interface {
	Lease(ctx context.Context, req *model.LeaseRequest) (*model.LeaseResponse, error)
	Release(ctx context.Context, req *model.ReleaseRequest) error
	GetStats(ctx context.Context) (total, inUse, free int, err error)
}

type proxyService struct {
	repo   repository.ProxyRepository
	config *config.Config
}

func NewProxyService(repo repository.ProxyRepository, cfg *config.Config) ProxyService {
	return &proxyService{repo: repo, config: cfg}
}

func (s *proxyService) Lease(ctx context.Context, req *model.LeaseRequest) (*model.LeaseResponse, error) {
	leaseID := uuid.New()
	ttl := s.config.DefaultLeaseTTLSeconds
	if req.TTLSeconds != nil && *req.TTLSeconds > 0 {
		ttl = *req.TTLSeconds
	}

	expiresAt := time.Now().Add(time.Duration(ttl) * time.Second)

	proxy, err := s.repo.LeaseProxy(ctx, req, leaseID, expiresAt)
	if err != nil {
		if err == repository.ErrNoAvailableProxy {
			return &model.LeaseResponse{
				Success: false,
				Message: "no_available_proxy",
			}, nil
		}
		return nil, err
	}

	// Build the response
	countryCode := ""
	if proxy.CountryCode != nil {
		countryCode = *proxy.CountryCode
	}
	cityName := ""
	if proxy.CityName != nil {
		cityName = *proxy.CityName
	}

	return &model.LeaseResponse{
		Success:   true,
		LeaseID:   leaseID.String(),
		ExpiresAt: &expiresAt,
		Proxy: &model.LeaseProxyData{
			Username:     proxy.Username,
			Password:     proxy.Password,
			ProxyAddress: proxy.ProxyAddress,
			Port:         proxy.Port,
			CountryCode:  countryCode,
			CityName:     cityName,
		},
	}, nil
}

func (s *proxyService) Release(ctx context.Context, req *model.ReleaseRequest) error {
	leaseID, err := uuid.Parse(req.LeaseID)
	if err != nil {
		// If it's not a valid UUID, just return nil (idempotent, as requested)
		return nil
	}
	return s.repo.ReleaseProxy(ctx, leaseID)
}

func (s *proxyService) GetStats(ctx context.Context) (total, inUse, free int, err error) {
	return s.repo.GetStats(ctx)
}
