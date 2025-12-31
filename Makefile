.PHONY: help build test clean docker-build docker-push local-up local-down

help: ## Show this help message
	@echo 'Usage: make [target]'
	@echo ''
	@echo 'Available targets:'
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  %-15s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build-java: ## Build Java services
	@echo "Building Java services..."
	cd services/auth-service-java && mvn clean package -DskipTests
	cd services/payment-service-java && mvn clean package -DskipTests

build-go: ## Build Go services
	@echo "Building Go services..."
	cd services/passenger-service-go && go build -o passenger-service .
	cd services/driver-service-go && go build -o driver-service .
	cd services/food-service-go && go build -o food-service .
	cd services/market-service-go && go build -o market-service .
	cd services/notification-service-go && go build -o notification-service .

build: build-java build-go ## Build all services

test-java: ## Test Java services
	@echo "Testing Java services..."
	cd services/auth-service-java && mvn test
	cd services/payment-service-java && mvn test

test-go: ## Test Go services
	@echo "Testing Go services..."
	cd services/passenger-service-go && go test ./...
	cd services/driver-service-go && go test ./...
	cd services/food-service-go && go test ./...
	cd services/market-service-go && go test ./...
	cd services/notification-service-go && go test ./...

test: test-java test-go ## Run all tests

docker-build: ## Build Docker images for all services
	@echo "Building Docker images..."
	docker build -t ghcr.io/snapp-superapp/auth-service:latest -f services/auth-service-java/Dockerfile services/auth-service-java
	docker build -t ghcr.io/snapp-superapp/payment-service:latest -f services/payment-service-java/Dockerfile services/payment-service-java
	docker build -t ghcr.io/snapp-superapp/passenger-service:latest -f services/passenger-service-go/Dockerfile services/passenger-service-go
	docker build -t ghcr.io/snapp-superapp/driver-service:latest -f services/driver-service-go/Dockerfile services/driver-service-go
	docker build -t ghcr.io/snapp-superapp/food-service:latest -f services/food-service-go/Dockerfile services/food-service-go
	docker build -t ghcr.io/snapp-superapp/market-service:latest -f services/market-service-go/Dockerfile services/market-service-go
	docker build -t ghcr.io/snapp-superapp/notification-service:latest -f services/notification-service-go/Dockerfile services/notification-service-go

local-up: ## Start local development environment (Postgres + Kafka)
	@echo "Starting local infrastructure..."
	docker-compose up -d
	@echo "Waiting for services to be ready..."
	@sleep 10
	@echo "Services are ready!"

local-down: ## Stop local development environment
	@echo "Stopping local infrastructure..."
	docker-compose down

clean: ## Clean build artifacts
	@echo "Cleaning build artifacts..."
	cd services/auth-service-java && mvn clean
	cd services/payment-service-java && mvn clean
	cd services/passenger-service-go && rm -f passenger-service
	cd services/driver-service-go && rm -f driver-service
	cd services/food-service-go && rm -f food-service
	cd services/market-service-go && rm -f market-service
	cd services/notification-service-go && rm -f notification-service

install-helm: ## Install Helm charts
	@echo "Installing Helm charts..."
	helm install auth-service deploy/helm/auth-service
	helm install payment-service deploy/helm/payment-service
	helm install passenger-service deploy/helm/passenger-service
	helm install driver-service deploy/helm/driver-service
	helm install food-service deploy/helm/food-service
	helm install market-service deploy/helm/market-service
	helm install notification-service deploy/helm/notification-service

