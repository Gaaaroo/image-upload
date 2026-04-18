.PHONY: build run dev test clean docker-build docker-up docker-down

# Variables
BINARY_NAME=image-worker
DOCKER_IMAGE=image-worker

# Build the binary
build:
	@echo "Building..."
	CGO_ENABLED=0 go build -ldflags="-w -s" -o $(BINARY_NAME) .

# Run locally
run: build
	./$(BINARY_NAME)

# Run in development mode
dev:
	go run .

# Download dependencies
deps:
	go mod download
	go mod tidy

# Run tests
test:
	go test -v ./...

# Clean build artifacts
clean:
	rm -f $(BINARY_NAME)
	rm -rf uploads/*

# Docker commands
docker-build:
	docker build -t $(DOCKER_IMAGE) .

docker-up:
	docker-compose up -d

docker-down:
	docker-compose down

docker-logs:
	docker-compose logs -f

# Production deployment
deploy: docker-build docker-up
	@echo "Deployed successfully!"

# Install on VPS (run as root)
install-deps:
	apt update
	apt install -y nginx certbot python3-certbot-nginx

# Setup SSL with Let's Encrypt
ssl:
	certbot --nginx -d your-domain.com

# Benchmark
bench:
	@echo "Running benchmark..."
	hey -n 1000 -c 50 http://localhost:3000/api/health

