SQLC ?= $(shell command -v sqlc 2>/dev/null || echo $(HOME)/go/bin/sqlc)

.PHONY: sqlc build-web build test run docker clean

sqlc:
	$(SQLC) generate

build-web:
	cd web && (test -d node_modules || npm ci) && npm run build

build: build-web
	CGO_ENABLED=1 go build -o pequod ./cmd/server

test:
	CGO_ENABLED=1 go test -race -v ./...

run: build
	./pequod

docker:
	docker build -t pequod .

clean:
	rm -rf pequod web/dist
