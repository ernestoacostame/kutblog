BINARY := kutblog

.PHONY: all build test run clean

all: test build

build:
	go build -o $(BINARY) .

test:
	go test -v ./...

run: build
	./$(BINARY)

clean:
	rm -f $(BINARY)
