.PHONY: check lint test fuzz

check: lint test

lint:
	gofmt -l $$(git ls-files '*.go') | (! grep .)
	go vet ./...
	golangci-lint run ./...
	go mod tidy -diff

test:
	go test -race ./...

fuzz:
	go test -fuzz FuzzParse -fuzztime 1m ./atqr
