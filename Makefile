.PHONY: check integration up down migrate-up migrate-down

check:
	@test -z "$$(gofmt -l cmd internal migrations)" || { gofmt -l cmd internal migrations; exit 1; }
	go mod tidy -diff
	go mod verify
	go vet ./...
	go test -race -cover ./...
	go build ./...

integration:
	go test -race -tags=integration -count=1 ./...

.env:
	umask 077 && cp .env.example .env

up down migrate-up migrate-down: | .env

migrate-up:
	docker compose run --rm --build migrate up

migrate-down:
	docker compose run --rm --build migrate down

up:
	docker compose up -d --build --wait

down:
	docker compose down
