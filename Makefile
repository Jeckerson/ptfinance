.PHONY: check lint test fuzz

check: lint test

lint:
	gofmt -l $$(git ls-files '*.go') | (! grep .)
	go vet ./...
	golangci-lint run ./...
	go mod tidy -diff

test:
	go test -race $(COVER) ./...

fuzz:
	go test -run '^$$' -fuzz FuzzParse -fuzztime 1m ./atqr
	go test -run '^$$' -fuzz FuzzParseStatement -fuzztime 1m -fuzzminimizetime 1x ./novobanco
