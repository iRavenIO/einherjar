.PHONY: bench build check proof test

build:
	go build ./...
	go build -o bin/einherjar ./cmd/einherjar

check:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "not formatted:"; echo "$$out"; exit 1; fi
	go vet ./...
	staticcheck ./...

test:
	go test ./...

proof:
	EINHERJAR_PROOF=1 go test -count=1 -v ./test/proof

bench:
	@mkdir -p bin
	go run ./test/bench > bin/measurements.md
	mv bin/measurements.md docs/measurements.md
