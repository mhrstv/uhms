.PHONY: check up down

check:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }
	go mod tidy -diff
	go mod verify
	go vet ./...
	go test -race -cover ./...
	go build ./...

up:
	docker compose up -d --build --wait

down:
	docker compose down
