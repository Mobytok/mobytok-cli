.PHONY: build test clean

build:
	go build -o bin/mt ./cmd/mt

test:
	go test -v ./...

clean:
	rm -rf bin dist
