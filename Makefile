GO ?= go
BINARY ?= bin/go-microservice
COMPOSE ?= docker compose
NETWORK ?= go-microservice_backend
WRK_IMAGE ?= williamyeh/wrk

.PHONY: build run test test-race vet fmt tidy up down logs ps loadtest benchmark clean

build:
	$(GO) build -trimpath -o $(BINARY) .

run:
	$(GO) run .

test:
	$(GO) test ./...

test-race:
	CGO_ENABLED=1 $(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

tidy:
	$(GO) mod tidy

up:
	$(COMPOSE) up -d --build

down:
	$(COMPOSE) down -v

logs:
	$(COMPOSE) logs -f app

ps:
	$(COMPOSE) ps

loadtest:
	docker run --rm --network $(NETWORK) $(WRK_IMAGE) -t2 -c20 -d10s http://app:8080/api/users

benchmark:
	$(COMPOSE) -f docker-compose.yml -f docker-compose.benchmark.yml up -d --build
	docker run --rm --network $(NETWORK) $(WRK_IMAGE) -t2 -c20 -d30s http://app:8080/api/users

clean:
	rm -rf bin coverage.out
