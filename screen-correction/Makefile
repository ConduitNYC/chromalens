APP_NAME := chromalens-screen
DIST_DIR := dist
GOFLAGS  := -trimpath -buildvcs=false
LDFLAGS  := -s -w

.PHONY: all test build-windows build-windows-arm64 build-linux qa checksums clean

all: test build-windows build-windows-arm64 build-linux checksums

test:
	go test -v -race ./...

build-windows:
	mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME)-windows-amd64.exe ./cmd/chromalens-screen

build-windows-arm64:
	mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME)-windows-arm64.exe ./cmd/chromalens-screen

build-linux:
	mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME)-linux-amd64 ./cmd/chromalens-screen

qa: build-linux
	python3 scripts/verify_accessibility.py --binary $(DIST_DIR)/$(APP_NAME)-linux-amd64

checksums:
	cd $(DIST_DIR) && sha256sum $(APP_NAME)-* > SHA256SUMS.txt

clean:
	rm -rf $(DIST_DIR)
