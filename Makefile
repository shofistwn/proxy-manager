.PHONY: help build start stop restart logs test migrate-up migrate-down

# Load environment variables from .env file if it exists
ifneq (,$(wildcard ./.env))
    include .env
    export
endif

# Default target
.DEFAULT_GOAL := help

# Colors for help message
GREEN  := $(shell tput -Txterm setaf 2 2>/dev/null || echo "")
YELLOW := $(shell tput -Txterm setaf 3 2>/dev/null || echo "")
RESET  := $(shell tput -Txterm sgr0 2>/dev/null || echo "")

help: ## Show this help message
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  $(YELLOW)%-15s$(RESET) $(GREEN)%s$(RESET)\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build or rebuild the Docker containers
	@echo "==> Building services..."
	@docker-compose build

start: ## Start all services in the background
	@echo "==> Starting services..."
	@docker-compose up -d

stop: ## Stop all services
	@echo "==> Stopping services..."
	@docker-compose down

restart: ## Restart all services
	@echo "==> Restarting services..."
	@docker-compose restart

logs: ## Follow the logs of all running services
	@docker-compose logs -f

test: ## Run logic and stress tests using Docker
	@echo "==> Running Logic Tests..."
	@docker run --rm --network host -v $$(pwd):/app -w /app golang:1.26-alpine go run scripts/logictest.go
	@echo "==> Running Stress Tests..."
	@docker run --rm --network host -v $$(pwd):/app -w /app golang:1.26-alpine go run scripts/stresstest.go

