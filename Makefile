.PHONY: test race vet fmt-check build ci

export GOTOOLCHAIN ?= auto

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt-check:
	@out="$$(gofmt -l .)"; \
	if [ -n "$$out" ]; then echo "gofmt needed for:"; echo "$$out"; exit 1; fi

build:
	go build -o bin/redis-go ./app

ci: fmt-check vet build race
