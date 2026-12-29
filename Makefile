.PHONY: check integration up down migrate-up migrate-down bootstrap-admin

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
	@if [ -z "$$UHMS_JWT_SECRET" ] && ! grep -Eq '^[[:space:]]*(export[[:space:]]+)?UHMS_JWT_SECRET[[:space:]]*=' .env; then \
		key=$$(openssl rand -hex 32) && printf '\nUHMS_JWT_SECRET=%s\n' "$$key" >> .env; \
	fi
	docker compose up -d --build --wait

down:
	docker compose down

bootstrap-admin:
	@docker compose exec -T api /usr/local/bin/api -bootstrap-admin "$${USER_ID:?Set USER_ID to an existing account ID}"
